package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"reproservice/internal/schema"
)

// TC-FR14: each terminal run maps to its own exit code; PASS only for COMPLETED+PASS.
func TestRun_TerminalRunsMapToExitCodes(t *testing.T) {
	cases := []struct {
		final step
		want  int
		res   Result
	}{
		{completed(schema.OutcomePass), 0, ResultPass},
		{completed(schema.OutcomeOriginalFailure), 10, ResultViolation},
		{completed(schema.OutcomeOtherFailure), 11, ResultOtherFailure},
		{completed(schema.OutcomeTimeout), 12, ResultTimeout},
		{completed(schema.OutcomeInapplicable), 13, ResultInapplicable},
		{step{state: schema.StateCancelled}, 14, ResultCancelled},
		{step{state: schema.StateInfraError, stop: "runner: health check failed"}, 20, ResultInfraError},
	}
	for _, tc := range cases {
		t.Run(string(tc.res), func(t *testing.T) {
			fc := newFake(t, progress(tc.final))
			r := invokeDefault(t, args(t, fc.URL()))
			if r.code != tc.want || r.out.Result != tc.res {
				t.Fatalf("got %d %s, want %d %s\nstderr:\n%s", r.code, r.out.Result, tc.want, tc.res, r.stderr)
			}
			o := r.out
			if o.RunID != fakeRunID || o.VersionID != fakeVersionID || o.ScenarioID != "cli-test" ||
				o.State != string(tc.final.state) || o.Outcome != string(tc.final.outcome) || o.StopReason != tc.final.stop {
				t.Fatalf("result does not describe the run: %+v", o)
			}
			if o.Error != nil || o.Cancel != nil || o.DeadlineExceeded || len(o.Warnings) != 0 {
				t.Fatalf("unexpected error/cancel/warnings: %+v", o)
			}
			if !strings.HasPrefix(o.IdempotencyKey, "reprocli-") {
				t.Fatalf("idempotency key not reported: %q", o.IdempotencyKey)
			}
			if fc.count("cancel") != 0 {
				t.Fatal("a finished run must not be cancelled")
			}
			if !strings.Contains(r.stderr, "run run_test: RUNNING") {
				t.Fatalf("progress missing from stderr:\n%s", r.stderr)
			}
		})
	}
}

func TestRun_UsageErrorsMakeNoRequests(t *testing.T) {
	fc := newFake(t, progress(completed(schema.OutcomePass)))
	scen := writeFile(t, "s.json", validScenario)
	cases := map[string][]string{
		"no arguments":         {},
		"unknown command":      {"start", "-scenario", scen},
		"help command":         {"help"},
		"run -h":               {"run", "-h"},
		"missing scenario":     {"run", "-base-url", fc.URL()},
		"unknown flag":         {"run", "-scenario", scen, "-verbose"},
		"positional argument":  {"run", "-scenario", scen, "extra"},
		"zero timeout":         {"run", "-scenario", scen, "-timeout", "0s"},
		"negative timeout":     {"run", "-scenario", scen, "-timeout", "-1s"},
		"unitless timeout":     {"run", "-scenario", scen, "-timeout", "120"},
		"zero poll interval":   {"run", "-scenario", scen, "-poll-interval", "0s"},
		"zero request timeout": {"run", "-scenario", scen, "-request-timeout", "0s"},
		"negative busy wait":   {"run", "-scenario", scen, "-busy-wait", "-1s"},
		"ftp base url":         {"run", "-scenario", scen, "-base-url", "ftp://127.0.0.1:7000"},
		"base url no host":     {"run", "-scenario", scen, "-base-url", "http://"},
		"base url not a url":   {"run", "-scenario", scen, "-base-url", "127.0.0.1:7000"},
		"base url query":       {"run", "-scenario", scen, "-base-url", fc.URL() + "?x=1"},
		"base url credentials": {"run", "-scenario", scen, "-base-url", "http://u:p@127.0.0.1:7000"},
		"base url fragment":    {"run", "-scenario", scen, "-base-url", fc.URL() + "#f"},
	}
	for name, argv := range cases {
		t.Run(name, func(t *testing.T) {
			r := invokeDefault(t, argv)
			if r.code != exitUsageError || r.out.Error == nil || r.out.Error.Kind != "usage" {
				t.Fatalf("got %d %+v", r.code, r.out.Error)
			}
		})
	}
	if n := fc.total(); n != 0 {
		t.Fatalf("usage errors made %d HTTP requests", n)
	}
}

func TestRun_InvalidScenarioRejectedLocally(t *testing.T) {
	fc := newFake(t, progress(completed(schema.OutcomePass)))
	cases := map[string]string{
		"not json":            `{"schema_version": 1,`,
		"unknown action":      strings.Replace(validScenario, "drop_response_after_success", "rm_rf", 1),
		"wrong schema":        strings.Replace(validScenario, `"schema_version": 1`, `"schema_version": 2`, 1),
		"missing selector":    strings.Replace(validScenario, `"source": "orders", `, "", 1),
		"self dependency":     strings.Replace(validScenario, `"depends_on": []`, `"depends_on": ["fault-1"]`, 1),
		"no interventions":    strings.Replace(validScenario, `"interventions": [{`, `"interventions": [], "x": [{`, 1),
		"non-positive budget": strings.Replace(validScenario, `"runs": 10`, `"runs": 0`, 1),
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			r := invokeDefault(t, []string{"run", "-scenario", writeFile(t, "s.json", body), "-base-url", fc.URL()})
			if r.code != exitInvalidScenario || r.out.Error == nil || r.out.Error.Kind != "scenario" {
				t.Fatalf("got %d %+v\n%s", r.code, r.out.Error, r.stderr)
			}
		})
	}
	t.Run("missing file", func(t *testing.T) {
		r := invokeDefault(t, []string{"run", "-scenario", t.TempDir() + "/absent.json", "-base-url", fc.URL()})
		if r.code != exitInvalidScenario {
			t.Fatalf("got %d", r.code)
		}
	})
	if n := fc.total(); n != 0 {
		t.Fatalf("invalid scenarios made %d HTTP requests", n)
	}
}

func TestRun_ControllerScenarioRejection(t *testing.T) {
	t.Run("422 INVALID_SCENARIO is an invalid scenario", func(t *testing.T) {
		fc := newFake(t, nil)
		fc.on("version", func(w http.ResponseWriter, r *http.Request, n int) bool {
			writeErr(w, 422, "INVALID_SCENARIO", "newer server rule")
			return true
		})
		r := invokeDefault(t, args(t, fc.URL()))
		if r.code != exitInvalidScenario || r.out.Error.Code != "INVALID_SCENARIO" || r.out.Error.CorrelationID != "corr_test" || r.out.Error.HTTPStatus != 422 {
			t.Fatalf("got %d %+v", r.code, r.out.Error)
		}
		if fc.count("create") != 0 {
			t.Fatal("no run may be created for a rejected scenario")
		}
	})
	t.Run("other 422 is a controller error", func(t *testing.T) {
		fc := newFake(t, nil)
		fc.on("version", func(w http.ResponseWriter, r *http.Request, n int) bool {
			writeErr(w, 422, "SOMETHING_ELSE", "x")
			return true
		})
		if r := invokeDefault(t, args(t, fc.URL())); r.code != exitControllerError {
			t.Fatalf("got %d", r.code)
		}
	})
}

func TestRun_ControllerUnavailable(t *testing.T) {
	dead := httptest.NewServer(http.NotFoundHandler())
	url := dead.URL
	dead.Close()
	r := invokeDefault(t, args(t, url))
	if r.code != exitControllerError || r.out.Error.Kind != "transport" || r.out.Error.Op != "GET /healthz" {
		t.Fatalf("got %d %+v", r.code, r.out.Error)
	}
	if r.out.RunID != "" || r.out.Cancel != nil {
		t.Fatalf("no run should be reported: %+v", r.out)
	}
}

func TestRun_NotTheController(t *testing.T) {
	fc := newFake(t, nil)
	fc.on("health", func(w http.ResponseWriter, r *http.Request, n int) bool {
		writeRaw(w, 403, "AirPlay")
		return true
	})
	r := invokeDefault(t, args(t, fc.URL()))
	if r.code != exitControllerError || r.out.Error.HTTPStatus != 403 {
		t.Fatalf("got %d %+v", r.code, r.out.Error)
	}
	if fc.count("version") != 0 {
		t.Fatal("nothing may be uploaded to a process that is not the controller")
	}
}

func TestRun_VersionResponseProblems(t *testing.T) {
	cases := map[string]struct {
		status int
		body   string
		kind   string
	}{
		"scenario id mismatch": {200, `{"schema_version":1,"version_id":"ver_test","scenario_id":"other"}`, "identity"},
		"missing version id":   {200, `{"schema_version":1,"scenario_id":"cli-test"}`, "protocol"},
		"schema version 2":     {200, `{"schema_version":2,"version_id":"v","scenario_id":"cli-test"}`, "protocol"},
		"html body":            {200, `<html></html>`, "protocol"},
		"db error":             {500, `{"code":"DB_ERROR","message":"x","correlation_id":"c"}`, "http"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			fc := newFake(t, nil)
			fc.on("version", func(w http.ResponseWriter, r *http.Request, n int) bool {
				writeRaw(w, tc.status, tc.body)
				return true
			})
			r := invokeDefault(t, args(t, fc.URL()))
			if r.code != exitControllerError || r.out.Error.Kind != tc.kind {
				t.Fatalf("got %d %+v", r.code, r.out.Error)
			}
			if fc.count("create") != 0 {
				t.Fatal("no run may be created after a bad version response")
			}
		})
	}
}

func TestRun_RedirectOnRunCreationIsRefused(t *testing.T) {
	other := newFake(t, progress(completed(schema.OutcomePass)))
	fc := newFake(t, nil)
	fc.on("create", func(w http.ResponseWriter, r *http.Request, n int) bool {
		http.Redirect(w, r, other.URL()+"/api/runs", http.StatusTemporaryRedirect)
		return true
	})
	r := invokeDefault(t, args(t, fc.URL()))
	if r.code != exitControllerError || r.out.Error.HTTPStatus != 307 {
		t.Fatalf("got %d %+v", r.code, r.out.Error)
	}
	if other.total() != 0 {
		t.Fatal("the redirect target must never be contacted")
	}
	if fc.count("create") != 1 {
		t.Fatalf("a refused redirect must not be retried, got %d attempts", fc.count("create"))
	}
}

func TestRun_StandBusy(t *testing.T) {
	t.Run("busy then free", func(t *testing.T) {
		fc := newFake(t, progress(completed(schema.OutcomePass)))
		fc.on("create", func(w http.ResponseWriter, r *http.Request, n int) bool {
			if n > 2 {
				return false
			}
			writeErr(w, 409, "STAND_BUSY", "another run is currently using the stand")
			return true
		})
		r := invokeDefault(t, args(t, fc.URL()))
		if r.code != exitPass || fc.count("create") != 3 {
			t.Fatalf("got %d after %d attempts\n%s", r.code, fc.count("create"), r.stderr)
		}
	})
	busyForever := func(fc *fakeController) {
		fc.on("create", func(w http.ResponseWriter, r *http.Request, n int) bool {
			writeErr(w, 409, "STAND_BUSY", "another run is currently using the stand")
			return true
		})
	}
	t.Run("busy past busy-wait", func(t *testing.T) {
		fc := newFake(t, nil)
		busyForever(fc)
		r := invokeDefault(t, args(t, fc.URL(), "-busy-wait", "50ms"))
		if r.code != exitControllerError || r.out.Error.Code != "STAND_BUSY" || !strings.Contains(r.out.Error.Message, "still busy") {
			t.Fatalf("got %d %+v", r.code, r.out.Error)
		}
		if len(r.out.Warnings) != 0 {
			t.Fatalf("a clean 409 means no run was created; no warning expected: %v", r.out.Warnings)
		}
	})
	t.Run("busy-wait 0 does not retry", func(t *testing.T) {
		fc := newFake(t, nil)
		busyForever(fc)
		r := invokeDefault(t, args(t, fc.URL(), "-busy-wait", "0s"))
		if r.code != exitControllerError || fc.count("create") != 1 {
			t.Fatalf("got %d after %d attempts", r.code, fc.count("create"))
		}
	})
	t.Run("deadline during busy wait", func(t *testing.T) {
		fc := newFake(t, nil)
		busyForever(fc)
		r := invokeDefault(t, args(t, fc.URL(), "-busy-wait", "1m", "-timeout", "100ms"))
		if r.code != exitWaitTimeout || !r.out.DeadlineExceeded || r.out.RunID != "" || r.out.Cancel != nil {
			t.Fatalf("got %d %+v", r.code, r.out)
		}
	})
	t.Run("other 409 is not retried", func(t *testing.T) {
		fc := newFake(t, nil)
		fc.on("create", func(w http.ResponseWriter, r *http.Request, n int) bool {
			writeErr(w, 409, "CONFLICT", "x")
			return true
		})
		r := invokeDefault(t, args(t, fc.URL()))
		if r.code != exitControllerError || fc.count("create") != 1 {
			t.Fatalf("got %d after %d attempts", r.code, fc.count("create"))
		}
	})
}

// Regression: a run whose 202 is lost must be recovered through the idempotency key,
// never started a second time with a fresh key.
func TestRun_AmbiguousCreationRetriesWithSameKey(t *testing.T) {
	t.Run("lost 202 is recovered as a replay", func(t *testing.T) {
		fc := newFake(t, progress(completed(schema.OutcomeOriginalFailure)))
		fc.on("create", func(w http.ResponseWriter, r *http.Request, n int) bool {
			if n != 1 {
				return false
			}
			fc.handleCreate(nil, r) // the controller created the run...
			hijackClose(w)          // ...but the response never arrived
			return true
		})
		r := invokeDefault(t, args(t, fc.URL()))
		if r.code != exitViolation || r.out.RunID != fakeRunID {
			t.Fatalf("got %d %+v\n%s", r.code, r.out, r.stderr)
		}
		keys := fc.receivedKeys()
		if len(keys) != 2 || keys[0] != keys[1] || keys[0] != r.out.IdempotencyKey {
			t.Fatalf("retry must reuse the original key: %v", keys)
		}
		if fc.created() != 1 {
			t.Fatalf("%d runs created, want 1", fc.created())
		}
	})
	t.Run("lost 202 while our own run holds the stand", func(t *testing.T) {
		// The controller answers 409 to the replay until our run finishes (TryAcquire
		// runs before the idempotency lookup); the CLI keeps waiting, then adopts it.
		fc := newFake(t, []step{completed(schema.OutcomePass)})
		fc.on("create", func(w http.ResponseWriter, r *http.Request, n int) bool {
			switch n {
			case 1:
				fc.handleCreate(nil, r)
				hijackClose(w)
			case 2, 3:
				fc.handleCreate(nil, r)
				writeErr(w, 409, "STAND_BUSY", "another run is currently using the stand")
			default:
				return false
			}
			return true
		})
		r := invokeDefault(t, args(t, fc.URL()))
		if r.code != exitPass || fc.created() != 1 {
			t.Fatalf("got %d, %d runs\n%s", r.code, fc.created(), r.stderr)
		}
		for _, k := range fc.receivedKeys() {
			if k != r.out.IdempotencyKey {
				t.Fatalf("key changed between attempts: %v", fc.receivedKeys())
			}
		}
	})
	t.Run("persistent transport failure", func(t *testing.T) {
		fc := newFake(t, nil)
		fc.on("create", func(w http.ResponseWriter, r *http.Request, n int) bool {
			fc.handleCreate(nil, r)
			hijackClose(w)
			return true
		})
		r := invokeDefault(t, args(t, fc.URL()))
		if r.code != exitControllerError || r.out.Error.Kind != "transport" {
			t.Fatalf("got %d %+v", r.code, r.out.Error)
		}
		if n := len(fc.receivedKeys()); n != fastTunables.createAttempts {
			t.Fatalf("%d attempts, want %d", n, fastTunables.createAttempts)
		}
		if len(r.out.Warnings) == 0 || !strings.Contains(r.out.Warnings[0], r.out.IdempotencyKey) {
			t.Fatalf("must warn that a run may exist, naming the key: %v", r.out.Warnings)
		}
	})
	// Regression (cross-review M2): a 202 whose body is unusable means the run was
	// created but its ID is unknown. It must be recovered through the same key, not
	// abandoned while it occupies the stand.
	t.Run("202 without run id is recovered as a replay", func(t *testing.T) {
		fc := newFake(t, progress(completed(schema.OutcomeInapplicable)))
		fc.on("create", func(w http.ResponseWriter, r *http.Request, n int) bool {
			if n != 1 {
				return false
			}
			fc.handleCreate(nil, r)
			writeRaw(w, 202, `{}`)
			return true
		})
		r := invokeDefault(t, args(t, fc.URL()))
		if r.code != exitInapplicable || r.out.RunID != fakeRunID || fc.created() != 1 {
			t.Fatalf("got %d %+v, %d runs\n%s", r.code, r.out, fc.created(), r.stderr)
		}
		keys := fc.receivedKeys()
		if len(keys) != 2 || keys[0] != keys[1] {
			t.Fatalf("retry must reuse the original key: %v", keys)
		}
	})
	t.Run("persistently malformed creation response", func(t *testing.T) {
		fc := newFake(t, nil)
		fc.on("create", func(w http.ResponseWriter, r *http.Request, n int) bool {
			fc.handleCreate(nil, r)
			writeRaw(w, 202, `{}`)
			return true
		})
		r := invokeDefault(t, args(t, fc.URL()))
		if r.code != exitControllerError || r.out.Error.Kind != "protocol" || fc.created() != 1 {
			t.Fatalf("got %d %+v, %d runs", r.code, r.out.Error, fc.created())
		}
		if n := fc.count("create"); n != fastTunables.createAttempts {
			t.Fatalf("%d attempts, want %d", n, fastTunables.createAttempts)
		}
		if len(r.out.Warnings) == 0 || !strings.Contains(r.out.Warnings[0], r.out.IdempotencyKey) {
			t.Fatalf("must warn that a run may exist, naming the key: %v", r.out.Warnings)
		}
	})
}

// Regression (cross-review M1): a signal that arrives while a poll response is in
// flight must yield INTERRUPTED, as it does in the grace window, even when that
// response already carries a verdict. Driven directly so the ordering is exact.
func TestPoll_InterruptWinsOverInFlightVerdict(t *testing.T) {
	fc := newFake(t, []step{completed(schema.OutcomeOriginalFailure)})
	var se strings.Builder
	out := &output{ScenarioID: "cli-test", VersionID: fakeVersionID, RunID: fakeRunID}
	in := &invocation{stderr: &se, t: fastTunables, out: out, key: "k",
		cl: newClient(fc.URL(), time.Second), opts: options{pollInterval: 5 * time.Millisecond, timeout: time.Minute}}
	fc.handleCreate(nil, httptest.NewRequest("POST", "/api/runs", strings.NewReader(`{"version_id":"ver_test","idempotency_key":"k"}`)))
	fc.mu.Lock()
	fc.run.ScenarioID = "cli-test"
	fc.mu.Unlock()
	verdict := fc.currentRun() // COMPLETED / ORIGINAL_FAILURE, already received

	parent, interrupt := context.WithCancel(context.Background())
	interrupt()
	in.poll(parent, context.Background(), &verdict)

	if out.Result != ResultInterrupted || out.Outcome != "ORIGINAL_FAILURE" {
		t.Fatalf("got %s with outcome %q, want INTERRUPTED with the verdict recorded\n%s", out.Result, out.Outcome, se.String())
	}
	if c := mustCancel(t, *out); c.Reason != "interrupt" || c.Status != "not_running" || !c.TerminalStateObserved {
		t.Fatalf("cancel: %+v", c)
	}
}

// Regression (cross-review M3): a long -poll-interval must not make the CLI miss the
// terminal state during the grace window after a cancel request.
func TestRun_GraceWindowPollingIsCappedWithLongPollInterval(t *testing.T) {
	fc := newFake(t, stuckRunning)
	fc.on("cancel", func(w http.ResponseWriter, r *http.Request, n int) bool {
		time.AfterFunc(100*time.Millisecond, func() { fc.setScript(step{state: schema.StateCancelled}) })
		writeJSON(w, 200, map[string]string{"status": "cancel_requested"})
		return true
	})
	tun := fastTunables
	tun.graceWait = 2 * time.Second
	r := invoke(t, context.Background(), tun, args(t, fc.URL(), "-poll-interval", "10s", "-timeout", stuckDeadline))
	if r.code != exitWaitTimeout || !mustCancel(t, r.out).TerminalStateObserved || r.out.State != "CANCELLED" {
		t.Fatalf("got %d %+v %+v\n%s", r.code, r.out, r.out.Cancel, r.stderr)
	}
}

func TestRun_IdentityMismatch(t *testing.T) {
	mutations := map[string]func(*schema.Run){
		"run id":          func(r *schema.Run) { r.RunID = "run_other" },
		"version id":      func(r *schema.Run) { r.VersionID = "ver_other" },
		"scenario id":     func(r *schema.Run) { r.ScenarioID = "other-scenario" },
		"idempotency key": func(r *schema.Run) { r.IdempotencyKey = "someone-else" },
	}
	for name, mutate := range mutations {
		t.Run("replay "+name, func(t *testing.T) {
			fc := newFake(t, []step{completed(schema.OutcomePass)})
			fc.on("create", func(w http.ResponseWriter, r *http.Request, n int) bool {
				fc.handleCreate(nil, r)
				run := fc.currentRun()
				mutate(&run)
				if name == "run id" {
					run.RunID = "" // a replay names its own run; an empty one is the mismatch
				}
				writeJSON(w, 200, run)
				return true
			})
			r := invokeDefault(t, args(t, fc.URL()))
			if r.code != exitControllerError || r.out.Error.Kind != "identity" || fc.count("get") != 0 {
				t.Fatalf("got %d %+v", r.code, r.out.Error)
			}
		})
		t.Run("poll "+name, func(t *testing.T) {
			fc := newFake(t, []step{completed(schema.OutcomePass)})
			fc.on("get", func(w http.ResponseWriter, r *http.Request, n int) bool {
				run := fc.currentRun()
				mutate(&run)
				writeJSON(w, 200, run)
				return true
			})
			r := invokeDefault(t, args(t, fc.URL()))
			if r.code != exitControllerError || r.out.Error.Kind != "identity" {
				t.Fatalf("got %d %+v", r.code, r.out.Error)
			}
		})
	}
}

func TestRun_MalformedOrInconsistentRunRecordsFailClosed(t *testing.T) {
	type rec = map[string]any
	cases := map[string]func(base schema.Run) any{
		"not json":                   func(schema.Run) any { return nil },
		"unknown state":              func(b schema.Run) any { b.State = "EXPLODED"; return b },
		"empty state":                func(b schema.Run) any { b.State = ""; return b },
		"completed without outcome":  func(b schema.Run) any { b.State, b.Outcome = schema.StateCompleted, ""; return b },
		"completed unknown outcome":  func(b schema.Run) any { b.State, b.Outcome = schema.StateCompleted, "MAYBE"; return b },
		"lowercase pass":             func(b schema.Run) any { b.State, b.Outcome = schema.StateCompleted, "pass"; return b },
		"cancelled with outcome":     func(b schema.Run) any { b.State, b.Outcome = schema.StateCancelled, schema.OutcomePass; return b },
		"infra error with outcome":   func(b schema.Run) any { b.State, b.Outcome = schema.StateInfraError, schema.OutcomePass; return b },
		"running with outcome":       func(b schema.Run) any { b.State, b.Outcome = schema.StateRunning, schema.OutcomePass; return b },
		"state is a number":          func(b schema.Run) any { return rec{"run_id": b.RunID, "state": 3} },
		"json null":                  func(schema.Run) any { return "null" },
		"outcome PASS on wrong type": func(b schema.Run) any { return rec{"run_id": b.RunID, "outcome": []string{"PASS"}} },
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			fc := newFake(t, []step{completed(schema.OutcomePass)})
			fc.on("get", func(w http.ResponseWriter, r *http.Request, n int) bool {
				v := body(fc.currentRun())
				switch v := v.(type) {
				case nil:
					writeRaw(w, 200, `{"run_id": "run_test", "state": "COMPL`)
				case string:
					writeRaw(w, 200, v)
				default:
					writeJSON(w, 200, v)
				}
				return true
			})
			r := invokeDefault(t, args(t, fc.URL()))
			if r.code != exitControllerError {
				t.Fatalf("got %d %s, want CONTROLLER_ERROR\n%s", r.code, r.out.Result, r.stderr)
			}
		})
	}
}

func TestRun_TransientPollingFailures(t *testing.T) {
	// Deterministic failures only: a dropped connection on an idempotent GET can be
	// retried transparently by net/http, which would make the count unreliable.
	flaky := func(fc *fakeController, failures int) {
		fc.on("get", func(w http.ResponseWriter, r *http.Request, n int) bool {
			if n > failures {
				return false
			}
			switch n % 3 {
			case 1:
				writeErr(w, 503, "UNAVAILABLE", "x")
			case 2:
				writeErr(w, 404, "RUN_NOT_FOUND", "metadata db hiccup")
			default:
				writeRaw(w, 502, "bad gateway")
			}
			return true
		})
	}
	t.Run("dropped connections are tolerated", func(t *testing.T) {
		fc := newFake(t, progress(completed(schema.OutcomePass)))
		fc.on("get", func(w http.ResponseWriter, r *http.Request, n int) bool {
			if n <= 2 {
				hijackClose(w)
				return true
			}
			return false
		})
		if r := invokeDefault(t, args(t, fc.URL())); r.code != exitPass {
			t.Fatalf("got %d\n%s", r.code, r.stderr)
		}
	})
	t.Run("tolerated up to the limit", func(t *testing.T) {
		fc := newFake(t, progress(completed(schema.OutcomePass)))
		flaky(fc, fastTunables.maxPollErrors)
		if r := invokeDefault(t, args(t, fc.URL())); r.code != exitPass {
			t.Fatalf("got %d\n%s", r.code, r.stderr)
		}
	})
	t.Run("one more fails closed", func(t *testing.T) {
		fc := newFake(t, progress(completed(schema.OutcomePass)))
		flaky(fc, fastTunables.maxPollErrors+1)
		r := invokeDefault(t, args(t, fc.URL()))
		if r.code != exitControllerError || r.out.RunID != fakeRunID {
			t.Fatalf("got %d %+v", r.code, r.out)
		}
	})
	t.Run("4xx other than 404 is not transient", func(t *testing.T) {
		fc := newFake(t, progress(completed(schema.OutcomePass)))
		fc.on("get", func(w http.ResponseWriter, r *http.Request, n int) bool {
			writeErr(w, 400, "BAD", "x")
			return true
		})
		r := invokeDefault(t, args(t, fc.URL()))
		if r.code != exitControllerError || fc.count("get") != 1 {
			t.Fatalf("got %d after %d polls", r.code, fc.count("get"))
		}
	})
}

func TestRun_DeadlineCancelsRun(t *testing.T) {
	fc := newFake(t, stuckRunning)
	r := invokeDefault(t, args(t, fc.URL(), "-timeout", stuckDeadline))
	o := r.out
	if r.code != exitWaitTimeout || !o.DeadlineExceeded || o.State != "CANCELLED" || o.Outcome != "" {
		t.Fatalf("got %d %+v", r.code, o)
	}
	if o.Cancel == nil || o.Cancel.Reason != "deadline" || o.Cancel.Status != "cancel_requested" || !o.Cancel.TerminalStateObserved || o.Cancel.Error != "" {
		t.Fatalf("cancel not reported: %+v", o.Cancel)
	}
	if fc.count("cancel") != 1 {
		t.Fatalf("cancel called %d times", fc.count("cancel"))
	}
	if strings.Contains(strings.ToLower(r.stdout+r.stderr), "released") {
		t.Fatal("the CLI must not claim the stand was released")
	}
}

func TestRun_DeadlineCancellationFailures(t *testing.T) {
	bound := 400*time.Millisecond + fastTunables.cancelTimeout + fastTunables.graceWait + 1500*time.Millisecond
	t.Run("cancel rejected", func(t *testing.T) {
		fc := newFake(t, stuckRunning)
		fc.on("cancel", func(w http.ResponseWriter, r *http.Request, n int) bool {
			writeErr(w, 500, "DB_ERROR", "x")
			return true
		})
		start := time.Now()
		r := invokeDefault(t, args(t, fc.URL(), "-timeout", stuckDeadline))
		if r.code != exitWaitTimeout || mustCancel(t, r.out).Error == "" || mustCancel(t, r.out).TerminalStateObserved || r.out.State != "RUNNING" {
			t.Fatalf("got %d %+v %+v", r.code, r.out, r.out.Cancel)
		}
		if !strings.Contains(strings.Join(r.out.Warnings, "\n"), "may still be running") {
			t.Fatalf("must warn the run may still occupy the stand: %v", r.out.Warnings)
		}
		if d := time.Since(start); d > bound {
			t.Fatalf("cleanup not bounded: %s", d)
		}
	})
	t.Run("cancel hangs", func(t *testing.T) {
		release := make(chan struct{})
		fc := newFake(t, stuckRunning)
		t.Cleanup(func() { close(release) })
		fc.on("cancel", func(w http.ResponseWriter, r *http.Request, n int) bool {
			blockUntilDone(r, release)
			return true
		})
		start := time.Now()
		r := invokeDefault(t, args(t, fc.URL(), "-timeout", stuckDeadline))
		if r.code != exitWaitTimeout || mustCancel(t, r.out).Error == "" || mustCancel(t, r.out).TerminalStateObserved {
			t.Fatalf("got %d %+v", r.code, r.out.Cancel)
		}
		if d := time.Since(start); d > bound {
			t.Fatalf("cleanup not bounded: %s", d)
		}
	})
	t.Run("controller gone after the deadline", func(t *testing.T) {
		fc := newFake(t, stuckRunning)
		var dead atomic.Bool
		fc.on("cancel", func(w http.ResponseWriter, r *http.Request, n int) bool {
			dead.Store(true)
			hijackClose(w)
			return true
		})
		fc.on("get", func(w http.ResponseWriter, r *http.Request, n int) bool {
			if dead.Load() {
				hijackClose(w)
				return true
			}
			return false
		})
		r := invokeDefault(t, args(t, fc.URL(), "-timeout", stuckDeadline))
		if r.code != exitWaitTimeout || mustCancel(t, r.out).TerminalStateObserved || mustCancel(t, r.out).Error == "" {
			t.Fatalf("got %d %+v", r.code, r.out.Cancel)
		}
	})
}

// D4: a valid COMPLETED verdict that lands in the grace window is reported, with the
// exceeded deadline recorded; anything else after the deadline is WAIT_TIMEOUT.
func TestRun_DeadlineGraceWindow(t *testing.T) {
	t.Run("run finished before cancel arrived", func(t *testing.T) {
		fc := newFake(t, stuckRunning)
		fc.on("cancel", func(w http.ResponseWriter, r *http.Request, n int) bool {
			fc.setScript(completed(schema.OutcomeOriginalFailure))
			return false // default: the run is terminal, so "not_running"
		})
		r := invokeDefault(t, args(t, fc.URL(), "-timeout", stuckDeadline))
		if r.code != exitViolation || !r.out.DeadlineExceeded || mustCancel(t, r.out).Status != "not_running" || !mustCancel(t, r.out).TerminalStateObserved {
			t.Fatalf("got %d %+v %+v", r.code, r.out, r.out.Cancel)
		}
		if !strings.Contains(strings.Join(r.out.Warnings, "\n"), "deadline") {
			t.Fatalf("the exceeded deadline must be recorded: %v", r.out.Warnings)
		}
	})
	t.Run("run completed PASS despite the cancel request", func(t *testing.T) {
		fc := newFake(t, stuckRunning)
		fc.setCancelTo(completed(schema.OutcomePass))
		r := invokeDefault(t, args(t, fc.URL(), "-timeout", stuckDeadline))
		if r.code != exitPass || !r.out.DeadlineExceeded || mustCancel(t, r.out).Status != "cancel_requested" {
			t.Fatalf("got %d %+v", r.code, r.out)
		}
	})
	t.Run("infra error in the grace window is still WAIT_TIMEOUT", func(t *testing.T) {
		fc := newFake(t, stuckRunning)
		fc.setCancelTo(step{state: schema.StateInfraError, stop: "x"})
		r := invokeDefault(t, args(t, fc.URL(), "-timeout", stuckDeadline))
		if r.code != exitWaitTimeout || r.out.State != "INFRA_ERROR" || !mustCancel(t, r.out).TerminalStateObserved {
			t.Fatalf("got %d %+v", r.code, r.out)
		}
	})
	t.Run("inconsistent record in the grace window is not a verdict", func(t *testing.T) {
		fc := newFake(t, stuckRunning)
		fc.setCancelTo(step{state: schema.StateCompleted}) // no outcome
		r := invokeDefault(t, args(t, fc.URL(), "-timeout", stuckDeadline))
		if r.code != exitWaitTimeout || mustCancel(t, r.out).TerminalStateObserved {
			t.Fatalf("got %d %+v", r.code, r.out.Cancel)
		}
	})
	t.Run("deadline fires while a poll is in flight and the run completes", func(t *testing.T) {
		fc := newFake(t, stuckRunning)
		fc.on("get", func(w http.ResponseWriter, r *http.Request, n int) bool {
			if n != 2 {
				return false
			}
			fc.setScript(completed(schema.OutcomeOtherFailure))
			blockUntilDone(r, nil) // the CLI's deadline cancels this request
			return true
		})
		r := invokeDefault(t, args(t, fc.URL(), "-timeout", stuckDeadline))
		if r.code != exitOtherFailure || !r.out.DeadlineExceeded || mustCancel(t, r.out).Status != "not_running" {
			t.Fatalf("got %d %+v %+v", r.code, r.out, r.out.Cancel)
		}
	})
}

func TestRun_Interrupt(t *testing.T) {
	interruptOnPoll := func(fc *fakeController, cancel context.CancelFunc) {
		fc.on("get", func(w http.ResponseWriter, r *http.Request, n int) bool {
			if n == 2 {
				cancel()
			}
			return false
		})
	}
	t.Run("running run is cancelled", func(t *testing.T) {
		fc := newFake(t, stuckRunning)
		ctx, cancel := context.WithCancel(context.Background())
		interruptOnPoll(fc, cancel)
		r := invoke(t, ctx, fastTunables, args(t, fc.URL()))
		o := r.out
		if r.code != exitInterrupted || o.DeadlineExceeded || o.State != "CANCELLED" {
			t.Fatalf("got %d %+v", r.code, o)
		}
		if mustCancel(t, o).Reason != "interrupt" || o.Cancel.Status != "cancel_requested" || !o.Cancel.TerminalStateObserved {
			t.Fatalf("cancel not reported: %+v", o.Cancel)
		}
	})
	t.Run("verdict in the grace window stays INTERRUPTED", func(t *testing.T) {
		fc := newFake(t, stuckRunning)
		fc.setCancelTo(completed(schema.OutcomeOriginalFailure))
		ctx, cancel := context.WithCancel(context.Background())
		interruptOnPoll(fc, cancel)
		r := invoke(t, ctx, fastTunables, args(t, fc.URL()))
		if r.code != exitInterrupted || r.out.Outcome != "ORIGINAL_FAILURE" || r.out.State != "COMPLETED" {
			t.Fatalf("got %d %+v", r.code, r.out)
		}
	})
	t.Run("before the run exists", func(t *testing.T) {
		fc := newFake(t, nil)
		ctx, cancel := context.WithCancel(context.Background())
		fc.on("version", func(w http.ResponseWriter, r *http.Request, n int) bool {
			cancel()
			blockUntilDone(r, nil)
			return true
		})
		r := invoke(t, ctx, fastTunables, args(t, fc.URL()))
		if r.code != exitInterrupted || r.out.Cancel != nil || r.out.RunID != "" || fc.count("create") != 0 || fc.count("cancel") != 0 {
			t.Fatalf("got %d %+v", r.code, r.out)
		}
	})
	t.Run("during busy wait", func(t *testing.T) {
		fc := newFake(t, nil)
		ctx, cancel := context.WithCancel(context.Background())
		fc.on("create", func(w http.ResponseWriter, r *http.Request, n int) bool {
			if n == 2 {
				cancel()
			}
			writeErr(w, 409, "STAND_BUSY", "busy")
			return true
		})
		r := invoke(t, ctx, fastTunables, args(t, fc.URL(), "-busy-wait", "1m"))
		if r.code != exitInterrupted || r.out.Cancel != nil || fc.count("cancel") != 0 {
			t.Fatalf("got %d %+v", r.code, r.out)
		}
	})
	t.Run("already interrupted makes no requests", func(t *testing.T) {
		fc := newFake(t, nil)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		r := invoke(t, ctx, fastTunables, args(t, fc.URL()))
		if r.code != exitInterrupted || fc.total() != 0 {
			t.Fatalf("got %d with %d requests", r.code, fc.total())
		}
	})
}

func TestRun_BaseURLFromEnvironment(t *testing.T) {
	fc := newFake(t, progress(completed(schema.OutcomePass)))
	t.Setenv(envBaseURL, fc.URL())
	argv := []string{"run", "-scenario", writeFile(t, "s.json", validScenario), "-poll-interval", "5ms"}
	r := invokeDefault(t, argv)
	if r.code != exitPass || r.out.Controller != fc.URL() {
		t.Fatalf("got %d controller %q", r.code, r.out.Controller)
	}
	t.Setenv(envBaseURL, "")
	o, err := parseArgs([]string{"run", "-scenario", "x"}, &strings.Builder{})
	if err != nil || o.baseURL != defaultBaseURL || o.timeout != 120*time.Second || o.busyWait != time.Minute {
		t.Fatalf("defaults: %+v %v", o, err)
	}
}

// The result document's field names are part of the CI contract.
func TestRun_ResultJSONFieldNames(t *testing.T) {
	fc := newFake(t, stuckRunning)
	r := invokeDefault(t, args(t, fc.URL(), "-timeout", stuckDeadline))
	var m map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"schema_version", "tool", "result", "exit_code", "controller", "scenario_file",
		"scenario_id", "version_id", "run_id", "idempotency_key", "state", "deadline_exceeded", "cancel", "error", "elapsed_ms"} {
		if _, ok := m[k]; !ok {
			t.Errorf("missing field %q in %s", k, r.stdout)
		}
	}
	cancel, _ := m["cancel"].(map[string]any)
	for _, k := range []string{"reason", "status", "terminal_state_observed"} {
		if _, ok := cancel[k]; !ok {
			t.Errorf("missing cancel.%s", k)
		}
	}
}
