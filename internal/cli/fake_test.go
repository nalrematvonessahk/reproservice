package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"reproservice/internal/schema"
)

// fakeController is an in-process stand-in for the controller API with the same
// routes, status codes and bodies as internal/controller/api.go. Each route can be
// overridden per test with a hook; a hook returning false falls through to the
// default behaviour.
type fakeController struct {
	srv *httptest.Server

	mu          sync.Mutex
	script      []step // state returned by successive GETs of the run; the last one repeats
	cancelTo    step   // state after a successful cancel request
	hooks       map[string]hookFn
	hits        map[string]int
	keys        []string // idempotency keys received by POST /api/runs
	scenarioID  string
	run         *schema.Run
	gets        int
	cancelled   bool
	runsCreated int
}

type step struct {
	state   schema.RunState
	outcome schema.Outcome
	stop    string
}

type hookFn func(w http.ResponseWriter, r *http.Request, n int) bool

const (
	fakeVersionID = "ver_test"
	fakeRunID     = "run_test"
)

func progress(final step) []step {
	return []step{
		{state: schema.StateValidating}, {state: schema.StateResetting}, {state: schema.StateReady},
		{state: schema.StateRunning}, {state: schema.StateAsserting}, final,
	}
}

func completed(o schema.Outcome) step {
	return step{state: schema.StateCompleted, outcome: o, stop: "detail for " + string(o)}
}

var stuckRunning = []step{{state: schema.StateRunning}}

// stuckDeadline is the -timeout for tests whose run never finishes. It leaves ample
// time to create the run first even on a loaded machine (with -race), so the deadline
// always fires while polling, never during setup.
const stuckDeadline = "400ms"

// mustCancel fails the test cleanly, instead of panicking, when no cancellation was
// recorded.
func mustCancel(t testing.TB, out output) *cancelInfo {
	t.Helper()
	if out.Cancel == nil {
		t.Fatalf("no cancellation recorded: %+v", out)
	}
	return out.Cancel
}

func newFake(t testing.TB, script []step) *fakeController {
	fc := &fakeController{script: script, cancelTo: step{state: schema.StateCancelled},
		hooks: map[string]hookFn{}, hits: map[string]int{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", fc.route("health", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	mux.HandleFunc("POST /api/scenarios", fc.route("version", fc.version))
	mux.HandleFunc("POST /api/runs", fc.route("create", func(w http.ResponseWriter, r *http.Request) { fc.handleCreate(w, r) }))
	mux.HandleFunc("GET /api/runs/{id}", fc.route("get", fc.get))
	mux.HandleFunc("POST /api/runs/{id}/cancel", fc.route("cancel", fc.cancel))
	fc.srv = httptest.NewServer(mux)
	t.Cleanup(fc.srv.Close)
	return fc
}

func (fc *fakeController) URL() string { return fc.srv.URL }

func (fc *fakeController) on(route string, h hookFn) {
	fc.mu.Lock()
	defer fc.mu.Unlock()
	fc.hooks[route] = h
}

func (fc *fakeController) route(name string, def http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		fc.mu.Lock()
		fc.hits[name]++
		n, h := fc.hits[name], fc.hooks[name]
		fc.mu.Unlock()
		if h != nil && h(w, r, n) {
			return
		}
		def(w, r)
	}
}

func (fc *fakeController) count(name string) int {
	fc.mu.Lock()
	defer fc.mu.Unlock()
	return fc.hits[name]
}

func (fc *fakeController) total() int {
	fc.mu.Lock()
	defer fc.mu.Unlock()
	n := 0
	for _, v := range fc.hits {
		n += v
	}
	return n
}

func (fc *fakeController) receivedKeys() []string {
	fc.mu.Lock()
	defer fc.mu.Unlock()
	return append([]string(nil), fc.keys...)
}

func (fc *fakeController) setCancelTo(s step) {
	fc.mu.Lock()
	defer fc.mu.Unlock()
	fc.cancelTo = s
}

func (fc *fakeController) created() int {
	fc.mu.Lock()
	defer fc.mu.Unlock()
	return fc.runsCreated
}

func (fc *fakeController) setScript(s ...step) {
	fc.mu.Lock()
	defer fc.mu.Unlock()
	fc.script = s
}

// currentRun returns the run as the next GET would show it (without advancing).
func (fc *fakeController) currentRun() schema.Run {
	fc.mu.Lock()
	defer fc.mu.Unlock()
	return fc.viewLocked()
}

func (fc *fakeController) viewLocked() schema.Run {
	r := *fc.run
	s := step{state: schema.StateValidating}
	if fc.cancelled {
		s = fc.cancelTo
	} else if len(fc.script) > 0 {
		i := min(max(fc.gets-1, 0), len(fc.script)-1)
		s = fc.script[i]
	}
	r.State, r.Outcome, r.StopReason = s.state, s.outcome, s.stop
	return r
}

func (fc *fakeController) version(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	sc, err := schema.ParseScenario(b)
	if err != nil {
		writeErr(w, 422, "INVALID_SCENARIO", err.Error())
		return
	}
	fc.mu.Lock()
	fc.scenarioID = sc.ID
	fc.mu.Unlock()
	writeJSON(w, 200, map[string]any{"schema_version": 1, "version_id": fakeVersionID, "scenario_id": sc.ID})
}

// handleCreate mirrors api.go createRun for a single-run stand. With w == nil it only
// applies the state change (hooks use this to "create the run, then lose the response").
func (fc *fakeController) handleCreate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		VersionID string `json:"version_id"`
		Key       string `json:"idempotency_key"`
	}
	json.NewDecoder(r.Body).Decode(&req)
	fc.mu.Lock()
	defer fc.mu.Unlock()
	fc.keys = append(fc.keys, req.Key)
	switch {
	case fc.run != nil && fc.run.IdempotencyKey == req.Key:
		if w != nil {
			writeJSON(w, 200, fc.viewLocked())
		}
	case fc.run != nil:
		if w != nil {
			writeErr(w, 409, "STAND_BUSY", "another run is currently using the stand")
		}
	default:
		fc.runsCreated++
		fc.run = &schema.Run{RunID: fakeRunID, ScenarioID: fc.scenarioID, VersionID: req.VersionID,
			IdempotencyKey: req.Key, State: schema.StateValidating, ActiveIDs: []string{"fault-1"}}
		if w != nil {
			writeJSON(w, 202, map[string]string{"run_id": fc.run.RunID})
		}
	}
}

func (fc *fakeController) get(w http.ResponseWriter, r *http.Request) {
	fc.mu.Lock()
	defer fc.mu.Unlock()
	if fc.run == nil || r.PathValue("id") != fc.run.RunID {
		writeErr(w, 404, "RUN_NOT_FOUND", "no rows in result set")
		return
	}
	fc.gets++
	writeJSON(w, 200, fc.viewLocked())
}

func (fc *fakeController) cancel(w http.ResponseWriter, r *http.Request) {
	fc.mu.Lock()
	defer fc.mu.Unlock()
	if fc.run == nil || r.PathValue("id") != fc.run.RunID {
		writeErr(w, 404, "RUN_NOT_FOUND", "no rows in result set")
		return
	}
	v := fc.viewLocked()
	if v.State == schema.StateCompleted || v.State == schema.StateCancelled || v.State == schema.StateInfraError {
		writeJSON(w, 200, map[string]string{"status": "not_running", "state": string(v.State)})
		return
	}
	fc.cancelled = true
	writeJSON(w, 200, map[string]string{"status": "cancel_requested"})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]string{"code": code, "message": msg, "correlation_id": "corr_test"})
}

func writeRaw(w http.ResponseWriter, status int, body string) {
	w.WriteHeader(status)
	io.WriteString(w, body)
}

// hijackClose drops the connection without any HTTP response.
func hijackClose(w http.ResponseWriter) {
	conn, _, err := w.(http.Hijacker).Hijack()
	if err == nil {
		conn.Close()
	}
}

// blockUntilDone holds a request open until the client gives up or release closes.
// The body is drained first: an HTTP/1 server only notices the client going away (and
// cancels r.Context) once the request body has been read. The 10 s cap only keeps a
// broken test from hanging the suite.
func blockUntilDone(r *http.Request, release <-chan struct{}) {
	io.Copy(io.Discard, r.Body)
	select {
	case <-r.Context().Done():
	case <-release:
	case <-time.After(10 * time.Second):
	}
}

const validScenario = `{
  "schema_version": 1,
  "id": "cli-test",
  "environment": {"compose_profile": "orders-demo", "image_digests": {}, "seed_id": "seed-001", "seed_hash": "TO_BE_COMPUTED"},
  "invariant_id": "payment_exactly_once",
  "budget": {"runs": 10, "seconds": 60},
  "interventions": [{
    "id": "fault-1",
    "selector": {"logical_operation": "checkout-001", "source": "orders", "target": "payments", "method": "POST", "normalized_path": "/charge", "attempt": 1},
    "action": {"type": "drop_response_after_success"},
    "depends_on": []
  }]
}`

func writeFile(t testing.TB, name, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

var fastTunables = tunables{cancelTimeout: 300 * time.Millisecond, graceWait: 300 * time.Millisecond, maxPollErrors: 3, createAttempts: 3}

// args builds a fast "run" invocation; later flags in extra override earlier ones.
func args(t testing.TB, baseURL string, extra ...string) []string {
	t.Helper()
	a := []string{"run", "-scenario", writeFile(t, "scenario.json", validScenario), "-base-url", baseURL,
		"-poll-interval", "5ms", "-request-timeout", "1s", "-busy-wait", "200ms", "-timeout", "5s"}
	return append(a, extra...)
}

type cliResult struct {
	code   int
	out    output
	stdout string
	stderr string
}

func invoke(t testing.TB, ctx context.Context, tun tunables, argv []string) cliResult {
	t.Helper()
	var so, se bytes.Buffer
	code := runWith(ctx, argv, &so, &se, tun)
	res := cliResult{code: code, stdout: so.String(), stderr: se.String()}
	res.out = decodeSingleJSON(t, res.stdout)
	checkResultConsistency(t, code, res.out, res.stderr)
	return res
}

func invokeDefault(t testing.TB, argv []string) cliResult {
	t.Helper()
	return invoke(t, context.Background(), fastTunables, argv)
}

// decodeSingleJSON asserts stdout is exactly one JSON object followed by a newline and
// that it matches the documented field set (unknown fields are rejected).
func decodeSingleJSON(t testing.TB, s string) output {
	t.Helper()
	if !strings.HasSuffix(s, "\n") || strings.Count(s, "\n") != 1 {
		t.Fatalf("stdout must be exactly one JSON line, got %q", s)
	}
	dec := json.NewDecoder(strings.NewReader(s))
	dec.DisallowUnknownFields()
	var out output
	if err := dec.Decode(&out); err != nil {
		t.Fatalf("stdout is not the result JSON: %v\n%s", err, s)
	}
	if _, err := dec.Token(); err != io.EOF {
		t.Fatalf("stdout has data after the JSON document: %q", s)
	}
	return out
}

func checkResultConsistency(t testing.TB, code int, out output, stderr string) {
	t.Helper()
	if out.SchemaVersion != 1 || out.Tool != "reprocli" {
		t.Fatalf("bad header: %+v", out)
	}
	if out.ExitCode != code {
		t.Fatalf("JSON exit_code %d != process code %d", out.ExitCode, code)
	}
	if want, ok := exitCodes[out.Result]; !ok || want != code {
		t.Fatalf("result %q does not map to exit code %d", out.Result, code)
	}
	if strings.Contains(stderr, `"schema_version"`) {
		t.Fatalf("result JSON leaked to stderr: %s", stderr)
	}
}
