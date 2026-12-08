package main

import (
	"context"
	"encoding/json"
	"fmt"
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

// fakeController is an in-memory stand-in for the controller API, with switches for the
// failure modes the harness must handle. It is deterministic test scaffolding: none of
// its numbers are measurements.
type fakeController struct {
	mu          sync.Mutex
	n           int
	versions    map[string][]string // version id -> intervention ids
	runs        map[string]*schema.Run
	keys        map[string]bool
	reductions  map[string]schema.Reduction
	reduceCalls int
	runCalls    int

	healthStatus    int  // default 200
	parentInfraNext int  // the next N parent runs end in INFRA_ERROR
	busyNext        int  // the next N POST /api/runs answer 409 STAND_BUSY
	unconfirmed     bool // reductions report confirmed=false, ORIGINAL_NOT_REPRODUCED
	runsUsed        int  // reported runs_used
	replayOutcomes  []string
	replayIdx       int
	reduceHook      func(ctx context.Context) // runs inside /reduce (e.g. block until cancelled)
	reduceStop      string                    // forces this stop_reason (e.g. INFRA_ERROR) on every reduction
	hangScenarios   bool                      // POST /api/scenarios never answers (until the client gives up)
	runsStayRunning bool                      // runs never reach a terminal state on their own
	cancelled       []string                  // run IDs the harness asked to cancel
}

func newFakeController() *fakeController {
	return &fakeController{versions: map[string][]string{}, runs: map[string]*schema.Run{}, keys: map[string]bool{},
		reductions: map[string]schema.Reduction{}, healthStatus: 200, runsUsed: 9}
}

func (f *fakeController) id(prefix string) string { f.n++; return fmt.Sprintf("%s-%d", prefix, f.n) }

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func notFound(w http.ResponseWriter, code string) {
	writeJSON(w, 404, map[string]string{"code": code, "message": "not found", "correlation_id": "corr-test"})
}

func (f *fakeController) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(f.healthStatus) })
	mux.HandleFunc("POST /api/scenarios", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body) // read first: net/http only notices a client disconnect after the body is consumed
		if f.hangScenarios {
			select {
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
			}
			return
		}
		sc, err := schema.ParseScenario(b)
		if err != nil {
			writeJSON(w, 422, map[string]string{"code": "INVALID_SCENARIO"})
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		vid := f.id("ver")
		for _, iv := range sc.Interventions {
			f.versions[vid] = append(f.versions[vid], iv.ID)
		}
		writeJSON(w, 200, map[string]any{"version_id": vid, "scenario_id": sc.ID, "schema_version": 1})
	})
	mux.HandleFunc("POST /api/runs", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			VersionID string    `json:"version_id"`
			Key       string    `json:"idempotency_key"`
			Active    *[]string `json:"active_intervention_ids"`
		}
		json.NewDecoder(r.Body).Decode(&req)
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.busyNext > 0 {
			f.busyNext--
			writeJSON(w, 409, map[string]string{"code": "STAND_BUSY"})
			return
		}
		if f.keys[req.Key] {
			writeJSON(w, 200, map[string]string{"run_id": "existing"})
			return
		}
		f.keys[req.Key] = true
		f.runCalls++
		active := f.versions[req.VersionID]
		parent := req.Active == nil
		if !parent {
			active = *req.Active
		}
		run := &schema.Run{RunID: f.id("run"), VersionID: req.VersionID, ActiveIDs: active, State: schema.StateCompleted,
			CreatedAt: time.Now(), UpdatedAt: time.Now().Add(120 * time.Millisecond)}
		switch {
		case f.runsStayRunning:
			run.State = schema.StateRunning
		case parent && f.parentInfraNext > 0:
			f.parentInfraNext--
			run.State, run.StopReason = schema.StateInfraError, "reset failed"
		case !parent && len(f.replayOutcomes) > 0:
			if o := f.replayOutcomes[f.replayIdx%len(f.replayOutcomes)]; o == "INFRA_ERROR" {
				run.State, run.StopReason = schema.StateInfraError, "reset failed"
			} else {
				run.Outcome = schema.Outcome(o)
			}
			f.replayIdx++
		case strings.Contains(strings.Join(active, ","), "drop"):
			run.Outcome = schema.OutcomeOriginalFailure
		default:
			run.Outcome = schema.OutcomePass
		}
		f.runs[run.RunID] = run
		writeJSON(w, 202, map[string]string{"run_id": run.RunID})
	})
	mux.HandleFunc("GET /api/runs/{id}", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		run, ok := f.runs[r.PathValue("id")]
		if !ok {
			notFound(w, "RUN_NOT_FOUND")
			return
		}
		writeJSON(w, 200, run)
	})
	mux.HandleFunc("GET /api/runs/{id}/export", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"schema_version": 1, "events": []any{}})
	})
	mux.HandleFunc("POST /api/runs/{id}/cancel", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		id := r.PathValue("id")
		f.cancelled = append(f.cancelled, id)
		if run, ok := f.runs[id]; ok && run.State == schema.StateRunning {
			run.State = schema.StateCancelled
			writeJSON(w, 200, map[string]string{"status": "cancel_requested"})
			return
		}
		writeJSON(w, 200, map[string]string{"status": "not_running"})
	})
	mux.HandleFunc("POST /api/runs/{id}/reduce", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Algorithm string `json:"algorithm"`
		}
		json.NewDecoder(r.Body).Decode(&req)
		if f.reduceHook != nil {
			f.reduceHook(r.Context())
			if r.Context().Err() != nil {
				return
			}
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		f.reduceCalls++
		parent := f.runs[r.PathValue("id")]
		rec := schema.Reduction{ReductionID: f.id("red"), RunID: parent.RunID, Algorithm: req.Algorithm, State: "COMPLETED",
			RunsUsed: f.runsUsed, MaxRuns: 100, MaxSeconds: 600, ConfirmationRuns: 6, CacheHits: 1, DurationMs: 900}
		if f.unconfirmed {
			rec.Accepted, rec.StopReason = parent.ActiveIDs, "ORIGINAL_NOT_REPRODUCED"
		} else {
			for _, id := range parent.ActiveIDs {
				if strings.Contains(id, "drop") {
					rec.Accepted = append(rec.Accepted, id)
				}
			}
			rec.Confirmed, rec.OneMinimal, rec.StopReason = true, true, "minimal"
		}
		if f.reduceStop != "" {
			rec.Accepted, rec.Confirmed, rec.OneMinimal, rec.StopReason, rec.Error = parent.ActiveIDs, true, false, f.reduceStop, "injected by test"
		}
		f.reductions[rec.ReductionID] = rec
		writeJSON(w, 200, rec)
	})
	mux.HandleFunc("GET /api/reductions/{id}", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		rec, ok := f.reductions[r.PathValue("id")]
		if !ok {
			notFound(w, "REDUCTION_NOT_FOUND")
			return
		}
		writeJSON(w, 200, rec)
	})
	return mux
}

// fakeEnv is a stand whose Git/Docker/DB answers are set by the test.
type fakeEnv struct {
	mu            sync.Mutex
	commit        string
	dirty         bool
	images        map[string]string
	containerIDs  map[string]string
	revisions     map[string]string // built service -> revision label
	stopped       string            // a service reported as exited
	seedContainer string
	seedLog       string
	fc            *fakeController
	metaRowsDelta int
	declared      map[string]string // controller's STAND_IMAGE_DIGESTS
}

func (e *fakeEnv) ContainerEnv(_, key string) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if key != "STAND_IMAGE_DIGESTS" || e.declared == nil {
		return "", nil
	}
	b, err := json.Marshal(e.declared)
	return string(b), err
}

func newFakeEnv(fc *fakeController, seedHash string) *fakeEnv {
	imgs := map[string]string{}
	for _, s := range requiredServices {
		imgs[s] = "sha256:" + strings.Repeat("a", 8) + s
	}
	commit := "c0ffee0000000000000000000000000000000000"
	ids, revs := map[string]string{}, map[string]string{}
	for _, s := range requiredServices {
		ids[s] = "cid-" + s
	}
	for _, s := range builtServices {
		revs[s] = commit
	}
	return &fakeEnv{commit: commit, images: imgs, containerIDs: ids, revisions: revs,
		seedContainer: seedHash, seedLog: seedHash, fc: fc}
}

func (e *fakeEnv) GitState(string) (string, bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.commit, e.dirty, nil
}

func (e *fakeEnv) StandContainers(string) (map[string]Container, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := map[string]Container{}
	for s, img := range e.images {
		state := "running"
		if s == e.stopped {
			state = "exited"
		}
		out[s] = Container{ID: e.containerIDs[s], Name: "reproservice-" + s + "-1", ImageID: img, State: state, Revision: e.revisions[s]}
	}
	return out, nil
}

func (e *fakeEnv) ContainerFileSHA256(string, string) (string, error) { return e.seedContainer, nil }
func (e *fakeEnv) ContainerLogSeedHash(string) (string, error)        { return e.seedLog, nil }
func (e *fakeEnv) HostSnapshot() map[string]string                    { return map[string]string{"note": "fake"} }
func (e *fakeEnv) DockerInfo() map[string]string                      { return map[string]string{"note": "fake"} }

func (e *fakeEnv) MetaQueryJSON(_ string, sql string) ([]byte, error) {
	e.fc.mu.Lock()
	n := e.fc.runsUsed + e.metaRowsDelta
	e.fc.mu.Unlock()
	rows := make([]CandidateRow, n)
	for i := range rows {
		o := "PASS"
		rows[i] = CandidateRow{RunID: fmt.Sprintf("x-c%d", i+1), State: "COMPLETED", Outcome: &o, WallMs: int64(100 + i)}
	}
	return json.Marshal(rows)
}

// setup is one test campaign: temp seed, debug scenarios, fake controller and env.
type setup struct {
	t       *testing.T
	fc      *fakeController
	srv     *httptest.Server
	env     *fakeEnv
	cfg     *Config
	lockDir string // stand lock directory (shared by every harness of this setup)
}

func newSetup(t *testing.T) *setup {
	t.Helper()
	dir := t.TempDir()
	seed := filepath.Join(dir, "seed.sql")
	os.WriteFile(seed, []byte("-- test seed\n"), 0o644)
	seedHash := sha256Hex([]byte("-- test seed\n"))
	scA := writeScenario(t, dir, "dbg-a", DebugScenarioKind, seedHash, "a-drop", "a-decoy")
	scB := writeScenario(t, dir, "dbg-b", DebugScenarioKind, seedHash, "b-delay")
	fc := newFakeController()
	srv := httptest.NewServer(fc.handler())
	t.Cleanup(srv.Close)
	cfg := &Config{Mode: ModeDebug, Campaign: "unit", BaseURL: srv.URL, Scenarios: []string{scA, scB},
		Algorithms: []string{"ddmin", "dependency_aware"}, Trials: 2, Replay: ReplayPolicy{Policy: ReplayPerTrial, Count: 3},
		ParentNotReproduced: ParentReduce, OutDir: filepath.Join(dir, "out"), SeedFile: seed}
	cfg.applyDefaults()
	lockDir := filepath.Join(dir, "locks")
	os.Mkdir(lockDir, 0o755)
	return &setup{t: t, fc: fc, srv: srv, env: newFakeEnv(fc, seedHash), cfg: cfg, lockDir: lockDir}
}

// writeScenario writes a schema-valid scenario whose interventions are on distinct selectors.
func writeScenario(t *testing.T, dir, id, kind, seedHash string, ivIDs ...string) string {
	t.Helper()
	sc := schema.Scenario{SchemaVersion: 1, ID: id, Kind: kind, InvariantID: "payment_exactly_once",
		Environment: schema.Environment{ComposeProfile: "orders-demo", SeedID: "seed-001", SeedHash: seedHash},
		Budget:      schema.Budget{Runs: 100, Seconds: 600}}
	for i, iv := range ivIDs {
		sc.Interventions = append(sc.Interventions, schema.Intervention{ID: iv,
			Selector: schema.Selector{LogicalOperation: "op-" + id, Source: "orders", Target: "payments", Method: "POST", NormalizedPath: "/charge", Attempt: i + 1},
			Action:   schema.Action{Type: schema.ActionDelay, DelayMs: 5}, DependsOn: []string{}})
	}
	b, _ := json.MarshalIndent(sc, "", "  ")
	p := filepath.Join(dir, id+".json")
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func (s *setup) harness(maxTrials int, retryInfra bool) *Harness {
	c := NewClient(s.cfg.BaseURL)
	c.busyWait = 2 * time.Second
	return &Harness{cfg: s.cfg, env: s.env, client: c, out: io.Discard, maxTrials: maxTrials, retryInfra: retryInfra, standLockDir: s.lockDir}
}

// session runs one harness session (Prepare + Run + Close) and returns its summary.
func (s *setup) session(ctx context.Context, maxTrials int, retryInfra bool) (RunSummary, error) {
	s.t.Helper()
	h := s.harness(maxTrials, retryInfra)
	defer h.Close()
	if err := h.Prepare(ctx); err != nil {
		return RunSummary{}, err
	}
	return h.Run(ctx)
}

func (s *setup) dir() string { return campaignDir(s.cfg) }

func (s *setup) records() []TrialRecord {
	s.t.Helper()
	var out []TrialRecord
	if _, err := readJSONL(filepath.Join(s.dir(), trialsFile), func(b []byte) error {
		var r TrialRecord
		if err := json.Unmarshal(b, &r); err != nil {
			return err
		}
		out = append(out, r)
		return nil
	}); err != nil {
		s.t.Fatal(err)
	}
	return out
}

func (s *setup) mustVerify() VerifyReport {
	s.t.Helper()
	r, err := Verify(s.dir())
	if err != nil {
		s.t.Fatal(err)
	}
	if len(r.Problems) > 0 {
		s.t.Fatalf("verify problems: %v", r.Problems)
	}
	return r
}
