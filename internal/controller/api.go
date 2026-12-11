package controller

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"reproservice/internal/controller/store"
	"reproservice/internal/httpx"
	"reproservice/internal/reducer"
	"reproservice/internal/schema"
)

type API struct {
	store      *store.Store
	orch       *Orchestrator
	stand      StandEnvironment
	invariants invariantCatalog
	routes     routeSource
	// metrics, if set, counts requests per route pattern (ops.go).
	metrics *apiMetrics
}

// routeSource is what scenario import needs from the proxy: its targets and their
// protocols (FR15). nil skips the check.
type routeSource interface {
	DescribeRoutes(ctx context.Context) (map[string]schema.Protocol, error)
}

// invariantCatalog is what scenario import needs from the oracle's catalog.
type invariantCatalog interface {
	Known(invariantID string) bool
}

func NewAPI(st *store.Store, orch *Orchestrator, stand StandEnvironment, inv invariantCatalog, routes routeSource) *API {
	return &API{store: st, orch: orch, stand: stand, invariants: inv, routes: routes}
}

// environmentMatches blocks execution (a run or a reduction's candidate runs) of a
// version recorded for another environment (FR07) and answers 409 if it does not match.
func (a *API) environmentMatches(w http.ResponseWriter, sc *schema.Scenario) bool {
	if ms := compareEnvironment(sc.Environment, a.stand); len(ms) > 0 {
		writeEnvMismatch(w, "The stand no longer matches this scenario version. Re-import the scenario with ?repin=true to create a new version.", ms)
		return false
	}
	return true
}

// writeEnvMismatch answers 409 ENVIRONMENT_MISMATCH (FR07) with the standard error
// envelope plus the list of differing fields.
func writeEnvMismatch(w http.ResponseWriter, message string, ms []EnvMismatch) {
	httpx.WriteJSON(w, 409, map[string]any{
		"code":           "ENVIRONMENT_MISMATCH",
		"message":        message + " " + describeMismatches(ms),
		"correlation_id": corrID(),
		"mismatches":     ms,
	})
}

type route struct {
	Pattern string
	Handler func(*API) http.HandlerFunc
}

// apiRoutes is the complete list of endpoints (NFR01: nothing here runs compose, SQL
// or shell commands; routes_test.go pins the list).
var apiRoutes = []route{
	{"POST /api/scenarios", func(a *API) http.HandlerFunc { return a.createScenario }},
	{"POST /api/runs", func(a *API) http.HandlerFunc { return a.createRun }},
	{"GET /api/runs", func(a *API) http.HandlerFunc { return a.listRuns }},
	{"GET /api/versions/{id}", func(a *API) http.HandlerFunc { return a.getVersion }},
	{"GET /api/runs/{id}", func(a *API) http.HandlerFunc { return a.getRun }},
	{"GET /api/runs/{id}/events", func(a *API) http.HandlerFunc { return a.listEvents }},
	{"POST /api/runs/{id}/cancel", func(a *API) http.HandlerFunc { return a.cancelRun }},
	{"POST /api/runs/{id}/reduce", func(a *API) http.HandlerFunc { return a.reduceRun }},
	{"GET /api/reductions/{id}", func(a *API) http.HandlerFunc { return a.getReduction }},
	{"GET /api/runs/{id}/export", func(a *API) http.HandlerFunc { return a.exportRun }},
}

func (a *API) Routes() http.Handler {
	mux := http.NewServeMux()
	for _, r := range apiRoutes {
		mux.Handle(r.Pattern, a.metrics.wrap(r.Pattern, r.Handler(a)))
	}
	return mux
}

func corrID() string { return newID("corr") }

func (a *API) createScenario(w http.ResponseWriter, r *http.Request) {
	b, err := io.ReadAll(r.Body)
	if err != nil {
		httpx.WriteError(w, 400, "INVALID_BODY", err.Error(), corrID())
		return
	}
	sc, err := schema.ParseScenario(b)
	if err != nil {
		httpx.WriteError(w, 422, "INVALID_SCENARIO", err.Error(), corrID())
		return
	}
	// FR06: a scenario whose invariant this stand cannot check is refused now, not
	// discovered as INFRA_ERROR after a reset and a run.
	if !a.invariants.Known(sc.InvariantID) {
		httpx.WriteError(w, 422, "UNKNOWN_INVARIANT", "invariant_id "+strconv.Quote(sc.InvariantID)+" is not registered in this stand's oracle catalog", corrID())
		return
	}
	// FR15: an action that cannot apply to its target's protocol (http_error on a gRPC
	// target, grpc_error on an HTTP one) is refused now, by the same rule the proxy
	// applies when a run starts. If the proxy cannot be asked, the scenario is stored
	// and the response says the check was skipped; the run-start check still holds.
	protocolCheck, field, msg := a.checkProtocols(r.Context(), sc)
	if field != "" {
		httpx.WriteJSON(w, 422, schema.APIError{Code: "PROTOCOL_MISMATCH", Message: msg, Field: field, CorrelationID: corrID()})
		return
	}
	// FR07: the stored version records the environment it will be replayed in.
	// Explicit values that differ from this stand are refused unless the caller
	// explicitly asks for a new version pinned to this stand (?repin=true).
	pinned, mismatches := pinEnvironment(sc.Environment, a.stand)
	if len(mismatches) > 0 {
		if r.URL.Query().Get("repin") != "true" {
			writeEnvMismatch(w, "The scenario was recorded in a different environment. Import it with ?repin=true to create a version for this stand.", mismatches)
			return
		}
		pinned = repinEnvironment(sc.Environment, a.stand)
	}
	sc.Environment = pinned
	versionID := newID("ver")
	if err := a.store.CreateScenarioVersion(r.Context(), versionID, sc); err != nil {
		httpx.WriteError(w, 500, "DB_ERROR", err.Error(), corrID())
		return
	}
	httpx.WriteJSON(w, 200, map[string]any{"schema_version": schema.SchemaVersion, "version_id": versionID, "scenario_id": sc.ID, "environment": sc.Environment, "protocol_check": protocolCheck})
}

type createRunRequest struct {
	VersionID             string   `json:"version_id"`
	IdempotencyKey        string   `json:"idempotency_key"`
	ActiveInterventionIDs []string `json:"active_intervention_ids,omitempty"`
}

func (a *API) createRun(w http.ResponseWriter, r *http.Request) {
	var req createRunRequest
	if err := httpx.DecodeJSON(r, &req); err != nil || req.VersionID == "" || req.IdempotencyKey == "" {
		httpx.WriteError(w, 400, "INVALID_BODY", "version_id and idempotency_key are required", corrID())
		return
	}
	sc, err := a.store.GetScenarioVersion(r.Context(), req.VersionID)
	if err != nil {
		httpx.WriteError(w, 404, "VERSION_NOT_FOUND", err.Error(), corrID())
		return
	}

	// nil (field omitted) means "use every intervention in the version"; an explicit
	// [] means "run with zero active interventions" -- e.g. to execute the baseline/
	// fixed-version comparison in FR11, which needs a way to request no faults at all.
	active := req.ActiveInterventionIDs
	if active == nil {
		for _, iv := range sc.Interventions {
			active = append(active, iv.ID)
		}
	}

	known := make(map[string]bool, len(sc.Interventions))
	for _, iv := range sc.Interventions {
		known[iv.ID] = true
	}
	for _, id := range active {
		if !known[id] {
			httpx.WriteError(w, 422, "UNKNOWN_INTERVENTION", "active_intervention_ids contains an id not defined in this scenario version: "+id, corrID())
			return
		}
	}

	if !a.environmentMatches(w, sc) {
		return
	}

	if !a.orch.TryAcquire() {
		httpx.WriteError(w, 409, "STAND_BUSY", "another run is currently using the stand", corrID())
		return
	}

	run := &schema.Run{
		RunID: newID("run"), ScenarioID: sc.ID, VersionID: req.VersionID,
		IdempotencyKey: req.IdempotencyKey, State: schema.StateValidating, ActiveIDs: active,
	}
	existed, err := a.store.CreateRun(r.Context(), run)
	if err != nil {
		a.orch.Release()
		httpx.WriteError(w, 500, "DB_ERROR", err.Error(), corrID())
		return
	}
	if existed {
		a.orch.Release() // idempotent replay: no new execution will claim the stand
		httpx.WriteJSON(w, 200, run)
		return
	}

	a.orch.StartRun(run, sc) // registers cancel synchronously, then runs in a goroutine
	httpx.WriteJSON(w, 202, map[string]string{"run_id": run.RunID})
}

func (a *API) getRun(w http.ResponseWriter, r *http.Request) {
	run, err := a.store.GetRun(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, 404, "RUN_NOT_FOUND", err.Error(), corrID())
		return
	}
	httpx.WriteJSON(w, 200, run)
}

func (a *API) listEvents(w http.ResponseWriter, r *http.Request) {
	runID := r.PathValue("id")
	after := time.Time{}
	if c := r.URL.Query().Get("cursor"); c != "" {
		if ms, err := strconv.ParseInt(c, 10, 64); err == nil {
			after = time.UnixMilli(ms)
		}
	}
	events, err := a.store.ListEvents(r.Context(), runID, after, 500)
	if err != nil {
		httpx.WriteError(w, 500, "DB_ERROR", err.Error(), corrID())
		return
	}
	nextCursor := ""
	if len(events) > 0 {
		nextCursor = strconv.FormatInt(events[len(events)-1].CreatedAt.UnixMilli(), 10)
	}
	httpx.WriteJSON(w, 200, map[string]any{"events": events, "cursor": nextCursor})
}

func (a *API) cancelRun(w http.ResponseWriter, r *http.Request) {
	runID := r.PathValue("id")
	run, err := a.store.GetRun(r.Context(), runID)
	if err != nil {
		httpx.WriteError(w, 404, "RUN_NOT_FOUND", err.Error(), corrID())
		return
	}
	// FR09: cancellation stops new candidates of the run or of a reduction in flight.
	// A run that already finished cannot be cancelled and is left exactly as it was
	// (its COMPLETED outcome is never rewritten); say so instead of pretending.
	if !a.orch.Cancel(runID) {
		httpx.WriteJSON(w, 200, map[string]string{"status": "not_running", "state": string(run.State)})
		return
	}
	httpx.WriteJSON(w, 200, map[string]string{"status": "cancel_requested"})
}

type reduceRequest struct {
	Algorithm string `json:"algorithm"`
}

func (a *API) reduceRun(w http.ResponseWriter, r *http.Request) {
	runID := r.PathValue("id")
	run, err := a.store.GetRun(r.Context(), runID)
	if err != nil {
		httpx.WriteError(w, 404, "RUN_NOT_FOUND", err.Error(), corrID())
		return
	}
	sc, err := a.store.GetScenarioVersion(r.Context(), run.VersionID)
	if err != nil {
		httpx.WriteError(w, 404, "VERSION_NOT_FOUND", err.Error(), corrID())
		return
	}
	var req reduceRequest
	httpx.DecodeJSON(r, &req)
	algo := reducer.Algorithm(req.Algorithm)
	if algo == "" {
		algo = reducer.AlgoDDMin
	}
	switch algo {
	case reducer.AlgoDDMin, reducer.AlgoSequential, reducer.AlgoDependencyAware:
	default:
		httpx.WriteError(w, 422, "UNKNOWN_ALGORITHM", "algorithm must be ddmin, sequential or dependency_aware", corrID())
		return
	}

	if !a.environmentMatches(w, sc) {
		return
	}

	if !a.orch.TryAcquire() {
		httpx.WriteError(w, 409, "STAND_BUSY", "another run is currently using the stand", corrID())
		return
	}
	defer a.orch.Release()

	rec, err := a.orch.Reduce(r.Context(), run, sc, algo)
	if err != nil {
		httpx.WriteError(w, 500, "REDUCE_FAILED", err.Error(), corrID())
		return
	}
	httpx.WriteJSON(w, 200, rec)
}

func (a *API) getReduction(w http.ResponseWriter, r *http.Request) {
	rec, err := a.store.GetReduction(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, 404, "REDUCTION_NOT_FOUND", err.Error(), corrID())
		return
	}
	httpx.WriteJSON(w, 200, rec)
}

func (a *API) exportRun(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	runID := r.PathValue("id")
	run, err := a.store.GetRun(ctx, runID)
	if err != nil {
		httpx.WriteError(w, 404, "RUN_NOT_FOUND", err.Error(), corrID())
		return
	}
	events, err := a.store.ListEvents(ctx, runID, time.Time{}, 10000)
	if err != nil {
		httpx.WriteError(w, 500, "DB_ERROR", err.Error(), corrID())
		return
	}
	httpx.WriteJSON(w, 200, map[string]any{
		"schema_version": schema.SchemaVersion,
		"run":            run,
		"events":         events, // events carry no HTTP headers by construction, so no secrets (NFR02)
	})
}

// defaultListRuns is the page size of GET /api/runs when ?limit is absent.
const defaultListRuns = 50

// parseRunFilter reads GET /api/runs' query. It returns the field at fault and a
// message when a value is invalid.
func parseRunFilter(q url.Values) (store.RunFilter, string, string) {
	f := store.RunFilter{
		ReductionID: q.Get("reduction_id"),
		ScenarioID:  q.Get("scenario_id"),
		After:       q.Get("after"),
		Limit:       defaultListRuns,
	}
	if s := q.Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > store.MaxListRuns {
			return f, "limit", "limit must be an integer from 1 to " + strconv.Itoa(store.MaxListRuns)
		}
		f.Limit = n
	}
	return f, "", ""
}

// listRuns pages through the runs an engineer started, newest first, or through one
// reduction's candidate runs (?reduction_id=). next_cursor is the value for ?after= on
// the next page; it is empty on the last page.
func (a *API) listRuns(w http.ResponseWriter, r *http.Request) {
	f, field, msg := parseRunFilter(r.URL.Query())
	if field != "" {
		httpx.WriteJSON(w, 400, schema.APIError{Code: "INVALID_QUERY", Message: msg, Field: field, CorrelationID: corrID()})
		return
	}
	runs, err := a.store.ListRuns(r.Context(), f)
	if errors.Is(err, store.ErrNotFound) {
		httpx.WriteJSON(w, 400, schema.APIError{Code: "INVALID_CURSOR", Message: "after names no run: " + strconv.Quote(f.After), Field: "after", CorrelationID: corrID()})
		return
	}
	if err != nil {
		httpx.WriteError(w, 500, "DB_ERROR", err.Error(), corrID())
		return
	}
	next := ""
	if len(runs) == f.Limit {
		next = runs[len(runs)-1].RunID
	}
	httpx.WriteJSON(w, 200, map[string]any{"schema_version": schema.SchemaVersion, "runs": runs, "next_cursor": next})
}

// getVersion returns a stored scenario version exactly as it will be replayed,
// environment included (FR07), so a run can be opened from any client.
func (a *API) getVersion(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sc, err := a.store.GetScenarioVersion(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		httpx.WriteError(w, 404, "VERSION_NOT_FOUND", "no scenario version "+strconv.Quote(id), corrID())
		return
	}
	if err != nil {
		httpx.WriteError(w, 500, "DB_ERROR", err.Error(), corrID())
		return
	}
	httpx.WriteJSON(w, 200, map[string]any{"schema_version": schema.SchemaVersion, "version_id": id, "scenario_id": sc.ID, "scenario": sc})
}

// describeRoutesTimeout bounds the import-time question to the proxy.
const describeRoutesTimeout = 2 * time.Second

// Values of protocol_check in POST /api/scenarios' answer.
const (
	protocolChecked = "checked"
	protocolSkipped = "skipped_proxy_unavailable"
)

// checkProtocols applies schema.Intervention.CheckProtocol to every intervention whose
// target the proxy carries. Targets the proxy does not carry are left alone: their
// selector never matches, which the run reports as INAPPLICABLE (FR03). It returns
// the field and message of the first mismatch, or "" and the check's status.
func (a *API) checkProtocols(ctx context.Context, sc *schema.Scenario) (status, field, msg string) {
	if a.routes == nil {
		return protocolSkipped, "", ""
	}
	ctx, cancel := context.WithTimeout(ctx, describeRoutesTimeout)
	defer cancel()
	routes, err := a.routes.DescribeRoutes(ctx)
	if err != nil {
		return protocolSkipped, "", ""
	}
	for i, iv := range sc.Interventions {
		p, ok := routes[iv.Selector.Target]
		if !ok {
			continue
		}
		if err := iv.CheckProtocol(p); err != nil {
			return protocolChecked, fmt.Sprintf("interventions[%d].action.type", i), err.Error()
		}
	}
	return protocolChecked, "", ""
}
