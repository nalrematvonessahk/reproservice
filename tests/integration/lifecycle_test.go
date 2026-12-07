//go:build integration

// DEMO-74 live tests: how a run ends on the real stand (FR02/FR09). A run's requests
// reach upstream only while the run is open; the oracle judges only settled runs; a
// request, database write or event of an ended run changes nothing.
// Needs docker + the compose stand (skipped otherwise).
package integration

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func needCompose(t *testing.T) {
	t.Helper()
	if _, err := composePSQL("postgres-testapp", "testapp", "select 1"); err != nil {
		t.Skipf("docker compose exec unavailable: %v", err)
	}
}

func testapp(t *testing.T, q string) string {
	t.Helper()
	out, err := composePSQL("postgres-testapp", "testapp", q)
	if err != nil {
		t.Fatalf("testapp psql: %v (%s)", err, q)
	}
	return out
}

func countFor(t *testing.T, table, runID string) string {
	t.Helper()
	return testapp(t, fmt.Sprintf("select count(*) from %s where order_id='%s'", table, runID))
}

// onlyOwnRows: every row in the three tables belongs to runID.
func onlyOwnRows(t *testing.T, runID string) {
	t.Helper()
	for _, tbl := range []string{"orders", "payments", "inventory_reservations"} {
		if n := testapp(t, fmt.Sprintf("select count(*) from %s where order_id <> '%s'", tbl, runID)); n != "0" {
			stray := testapp(t, fmt.Sprintf("select string_agg(order_id||' at '||created_at, '; ') from %s where order_id <> '%s'", tbl, runID))
			t.Fatalf("%s: %s rows of other executions present during/after run %s: %s", tbl, n, runID, stray)
		}
	}
}

// composeLogs returns the service's log lines since the given time.
func composeLogs(t *testing.T, service string, since time.Time) string {
	t.Helper()
	cmd := exec.Command("docker", "compose", "-f", "../../deploy/docker-compose.yml", "logs", "--no-color",
		"--since", since.UTC().Format(time.RFC3339Nano), service)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("docker compose logs %s: %v: %s", service, err, out)
	}
	return string(out)
}

// inStand runs a busybox wget from inside the stand's network (the proxy is not
// published to the host, NFR01) and returns the HTTP status line wget reports.
func inStand(t *testing.T, args ...string) string {
	t.Helper()
	full := append([]string{"compose", "-f", "../../deploy/docker-compose.yml", "exec", "-T", "orders", "wget", "-S", "-q", "-O", "/dev/null"}, args...)
	out, _ := exec.Command("docker", full...).CombinedOutput()
	for _, l := range strings.Split(string(out), "\n") {
		if l = strings.TrimSpace(l); strings.HasPrefix(l, "HTTP/") {
			return l
		}
	}
	return strings.TrimSpace(string(out))
}

type livIV struct {
	ID        string
	Target    string
	Path      string
	Attempt   int
	Action    map[string]any
	DependsOn []string
}

func lifecycleScenario(id string, budgetSeconds int, ivs ...livIV) []byte {
	var list []map[string]any
	for _, v := range ivs {
		deps := v.DependsOn
		if deps == nil {
			deps = []string{}
		}
		list = append(list, map[string]any{
			"id": v.ID,
			"selector": map[string]any{"logical_operation": id, "source": "orders", "target": v.Target,
				"method": "POST", "normalized_path": v.Path, "attempt": v.Attempt},
			"action": v.Action, "depends_on": deps,
		})
	}
	b, _ := json.Marshal(map[string]any{
		"schema_version": 1, "id": id,
		"environment":   map[string]any{"compose_profile": "orders-demo", "image_digests": map[string]string{}, "seed_id": "seed-001", "seed_hash": "TO_BE_COMPUTED"},
		"invariant_id":  "payment_exactly_once",
		"budget":        map[string]any{"runs": 100, "seconds": budgetSeconds},
		"interventions": list,
	})
	return b
}

func delayCharge(id string, attempt, ms int) livIV {
	return livIV{ID: id, Target: "payments", Path: "/charge", Attempt: attempt, Action: map[string]any{"type": "delay", "delay_ms": ms}}
}

func startRun(t *testing.T, versionID string) string {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"version_id": versionID, "idempotency_key": fmt.Sprintf("lc-%d", time.Now().UnixNano())})
	status, out := postJSON(t, "/api/runs", b)
	if status != 202 {
		t.Fatalf("POST /api/runs: %d %v", status, out)
	}
	return out["run_id"].(string)
}

func waitState(t *testing.T, runID string, within time.Duration, states ...string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(within)
	for time.Now().Before(deadline) {
		_, run := getJSON(t, "/api/runs/"+runID)
		for _, s := range states {
			if run["state"] == s {
				return run
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	_, run := getJSON(t, "/api/runs/"+runID)
	t.Fatalf("run %s did not reach %v within %v: %v", runID, states, within, run)
	return nil
}

func waitTerminal(t *testing.T, runID string, within time.Duration) map[string]any {
	t.Helper()
	return waitState(t, runID, within, "COMPLETED", "INFRA_ERROR", "CANCELLED")
}

func cancelRun(t *testing.T, runID string) {
	t.Helper()
	status, c := postJSON(t, "/api/runs/"+runID+"/cancel", nil)
	if status != 200 || c["status"] != "cancel_requested" {
		t.Fatalf("cancel %s: %d %v", runID, status, c)
	}
}

func cleanPassAfter(t *testing.T, label string) {
	t.Helper()
	r := runAndWait(t, createVersion(t, "../../config/scenario.example.json"), []string{})
	if r["outcome"] != "PASS" {
		t.Fatalf("%s: next run: %v", label, r)
	}
	onlyOwnRows(t, r["run_id"].(string))
}

func fenceState(t *testing.T) string {
	return testapp(t, "select state||','||coalesce(run_id,'-') from repro_fence")
}

// Cancelling a run while its request sits in an injected delay ends the delay without
// forwarding: the proxy reports it, no payment of the run ever lands, and the next run
// starts clean.
func TestLifecycle_CancelDuringInjectedDelay_NotForwarded(t *testing.T) {
	needCompose(t)
	vid := versionOf(t, lifecycleScenario("lc-cancel-delay", 600, delayCharge("d1", 1, 8000)))
	since := time.Now().Add(-time.Second)
	runID := startRun(t, vid)
	waitState(t, runID, 10*time.Second, "RUNNING")
	time.Sleep(700 * time.Millisecond) // the charge is inside its 8 s delay
	cancelRun(t, runID)
	run := waitTerminal(t, runID, 10*time.Second)
	if run["state"] != "CANCELLED" {
		t.Fatalf("want CANCELLED, got %v", run)
	}
	if got := fenceState(t); got != "sealed,"+runID {
		t.Fatalf("fence after cancel = %s, want sealed for %s", got, runID)
	}
	time.Sleep(8500 * time.Millisecond) // past the delay's original end
	if n := countFor(t, "payments", runID); n != "0" {
		t.Fatalf("a payment of the cancelled run landed: %s", n)
	}
	logs := composeLogs(t, "proxy", since)
	if !strings.Contains(logs, "run "+runID+" ended during an injected delay") {
		t.Fatalf("proxy did not report the aborted delayed request of %s:\n%s", runID, logs)
	}
	cleanPassAfter(t, "after cancel during delay")
}

// FR13 + FR09: a request held for its predecessor when the run is cancelled is not
// forwarded (it used to be released unfaulted after the run ended).
func TestLifecycle_CancelDuringFR13Hold_NotForwarded(t *testing.T) {
	needCompose(t)
	// a: the first charge waits 6 s (orders gives up at 3 s and retries attempt 2);
	// b: the reservation depends on a, so it is held while a is still delayed.
	vid := versionOf(t, lifecycleScenario("lc-cancel-hold", 600,
		delayCharge("a", 1, 6000),
		livIV{ID: "b", Target: "inventory", Path: "/reserve", Attempt: 1, Action: map[string]any{"type": "delay", "delay_ms": 1}, DependsOn: []string{"a"}}))
	since := time.Now().Add(-time.Second)
	runID := startRun(t, vid)
	waitState(t, runID, 10*time.Second, "RUNNING")
	deadline := time.Now().Add(8 * time.Second)
	for countFor(t, "payments", runID) != "1" { // attempt 2 has charged; the reservation follows
		if time.Now().After(deadline) {
			t.Fatal("retry charge never landed")
		}
		time.Sleep(50 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond) // the reservation is now held (hold window 2 s)
	cancelRun(t, runID)
	if run := waitTerminal(t, runID, 10*time.Second); run["state"] != "CANCELLED" {
		t.Fatalf("want CANCELLED, got %v", run)
	}
	time.Sleep(6 * time.Second) // past both the delay and the hold window
	if n := countFor(t, "inventory_reservations", runID); n != "0" {
		t.Fatalf("the held reservation of the cancelled run landed: %s", n)
	}
	if n := countFor(t, "payments", runID); n != "1" {
		t.Fatalf("payments of the cancelled run = %s, want 1 (only the retry; the delayed charge must not land)", n)
	}
	logs := composeLogs(t, "proxy", since)
	if !strings.Contains(logs, "run "+runID+" ended during an FR13 hold") {
		t.Fatalf("proxy did not report the aborted held request of %s:\n%s", runID, logs)
	}
	cleanPassAfter(t, "after cancel during FR13 hold")
}

// The former false-PASS risk: a payment delayed past orders' 3 s client timeout is
// retried, and the delayed original still reaches payments later -- a real double
// charge. The controller waits for it to settle, so the oracle sees both payments.
func TestLifecycle_LongDelayWithRetry_SettlesBeforeOracle(t *testing.T) {
	needCompose(t)
	vid := versionOf(t, lifecycleScenario("lc-long-delay", 600, delayCharge("slow-charge", 1, 4500)))
	runID := startRun(t, vid)
	run := waitTerminal(t, runID, 30*time.Second)
	if run["outcome"] != "ORIGINAL_FAILURE" {
		t.Fatalf("delayed original charge + retry must be judged after both landed: want ORIGINAL_FAILURE, got %v", run)
	}
	if n := countFor(t, "payments", runID); n != "2" {
		t.Fatalf("payments = %s, want 2", n)
	}
	if reason, _ := run["stop_reason"].(string); !strings.Contains(reason, "expected 1, actual 2") {
		t.Fatalf("detail: %q", reason)
	}
}

// A run whose request is still in flight a whole checkout window (15 s) after the
// checkout returned cannot be judged: INFRA_ERROR, the request is stopped, nothing of
// it lands, and the stand is usable right after.
func TestLifecycle_SettlementTimeout_IsInfraError(t *testing.T) {
	needCompose(t)
	vid := versionOf(t, lifecycleScenario("lc-settle-timeout", 600, delayCharge("very-slow", 1, 25000)))
	runID := startRun(t, vid)
	start := time.Now()
	run := waitTerminal(t, runID, 40*time.Second)
	t.Logf("run %s ended %v after start: %v", runID, time.Since(start).Round(time.Second), run)
	if run["state"] != "INFRA_ERROR" || run["outcome"] == "PASS" {
		t.Fatalf("want INFRA_ERROR (unsettled), got %v", run)
	}
	if reason, _ := run["stop_reason"].(string); !strings.Contains(reason, "settlement incomplete") {
		t.Fatalf("stop_reason %q should name the settlement failure", reason)
	}
	if n := countFor(t, "payments", runID); n != "1" {
		t.Fatalf("payments = %s, want 1 (the retry only)", n)
	}
	cleanPassAfter(t, "after settlement timeout")
}

// Nothing of an ended run is accepted any more: its proxied request (503, not
// forwarded), its database write (run fence) and its event (409). Traffic of no run
// still passes through the proxy.
func TestLifecycle_StaleRequestWriteAndEventAfterRunEnded(t *testing.T) {
	needCompose(t)
	r := runAndWait(t, createVersion(t, "../../config/scenario.example.json"), []string{})
	runID := r["run_id"].(string)
	if r["outcome"] != "PASS" {
		t.Fatalf("setup run: %v", r)
	}

	status := inStand(t, "--header", "X-Run-Id: "+runID, "--header", "X-Logical-Operation: checkout-001",
		"--header", "X-Source: orders", "--header", "X-Attempt: 3", "--header", "Content-Type: application/json",
		"--post-data", fmt.Sprintf(`{"order_id":"%s","amount_cents":1}`, runID), "http://proxy:9000/payments/charge")
	if !strings.Contains(status, "503") {
		t.Fatalf("stale proxied request: %q, want 503", status)
	}
	if n := countFor(t, "payments", runID); n != "1" {
		t.Fatalf("stale request reached payments: %s payments", n)
	}
	if status := inStand(t, "http://proxy:9000/payments/healthz"); !strings.Contains(status, "200") {
		t.Fatalf("pass-through traffic: %q, want 200", status)
	}

	_, err := composePSQL("postgres-testapp", "testapp",
		fmt.Sprintf("insert into payments (payment_id, order_id, status, amount_cents) values ('stale-%d','%s','succeeded',1)", time.Now().UnixNano(), runID))
	if err == nil || !strings.Contains(err.Error(), "run fence") {
		t.Fatalf("stale database write of an ended run: %v, want a run fence rejection", err)
	}

	ev, _ := json.Marshal(map[string]any{"event_id": fmt.Sprintf("ev-stale-%d", time.Now().UnixNano()), "run_id": runID,
		"logical_operation": "checkout-001", "source": "orders", "target": "payments", "method": "POST",
		"normalized_path": "/charge", "attempt": 3, "monotonic_offset_ms": 1, "phase": "response", "result": "forwarded"})
	resp, err := http.Post(base+"/internal/runs/"+runID+"/events", "application/json", bytes.NewReader(ev))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 409 {
		t.Fatalf("event for a finished run: %d, want 409", resp.StatusCode)
	}
}

// NFR06 + FR09: a reduction stopped by its wall-clock budget in the middle of a
// candidate leaves nothing behind for the next execution.
func TestLifecycle_ReductionBudgetExhaustedMidCandidate_NextRunClean(t *testing.T) {
	needCompose(t)
	vid := versionOf(t, lifecycleScenario("lc-budget", 5,
		livIV{ID: "fault-1", Target: "payments", Path: "/charge", Attempt: 1, Action: map[string]any{"type": "drop_response_after_success"}},
		livIV{ID: "slow", Target: "inventory", Path: "/reserve", Attempt: 1, Action: map[string]any{"type": "delay", "delay_ms": 2500}}))
	parent := runAndWait(t, vid, nil)
	if parent["outcome"] != "ORIGINAL_FAILURE" {
		t.Fatalf("parent: %v", parent)
	}
	red := reduce(t, parent["run_id"].(string), "ddmin")
	t.Logf("reduction: stop_reason=%v runs_used=%v", red["stop_reason"], red["runs_used"])
	if red["stop_reason"] != "BUDGET_EXHAUSTED_SECONDS" {
		t.Fatalf("want BUDGET_EXHAUSTED_SECONDS, got %v", red)
	}
	if got := fenceState(t); !strings.HasPrefix(got, "sealed,") {
		t.Fatalf("fence after the reduction = %s, want sealed", got)
	}
	// The budget ran out in the middle of a candidate (not between two): that
	// candidate run was cancelled, ended and sealed.
	cancelled, err := composePSQL("postgres-meta", "reproservice_meta", fmt.Sprintf(
		"select count(*) from runs where run_id like '%s-%s-c%%' and state='CANCELLED'", parent["run_id"], red["reduction_id"]))
	if err != nil || cancelled != "1" {
		t.Fatalf("cancelled mid-reduction candidate runs = %q (%v), want 1", cancelled, err)
	}
	cleanPassAfter(t, "after budget exhaustion")
}

// Controller restart mid-run (disruptive: set REPRO_DISRUPTIVE=1). The interrupted run
// becomes INFRA_ERROR, its pending request never lands, and the next run recovers the
// stand (ends the proxy scope the old process left behind) and starts clean.
func TestLifecycle_ControllerRestartMidRun_RecoversSafely(t *testing.T) {
	needCompose(t)
	if os.Getenv("REPRO_DISRUPTIVE") != "1" {
		t.Skip("restarts the controller container; set REPRO_DISRUPTIVE=1")
	}
	vid := versionOf(t, lifecycleScenario("lc-restart", 600, delayCharge("d1", 1, 8000)))
	runID := startRun(t, vid)
	waitState(t, runID, 10*time.Second, "RUNNING")
	time.Sleep(500 * time.Millisecond)
	since := time.Now()
	files := []string{"compose", "-f", "../../deploy/docker-compose.yml"}
	if strings.Contains(base, ":7100") {
		files = append(files, "-f", "../../deploy/compose.local-port.yml")
	}
	if out, err := exec.Command("docker", append(files, "restart", "controller")...).CombinedOutput(); err != nil {
		t.Fatalf("restart controller: %v: %s", err, out)
	}
	deadline := time.Now().Add(60 * time.Second)
	for {
		if resp, err := http.Get(base + "/healthz"); err == nil {
			resp.Body.Close()
			if resp.StatusCode == 200 {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("controller did not come back")
		}
		time.Sleep(300 * time.Millisecond)
	}
	_, run := getJSON(t, "/api/runs/"+runID)
	if run["state"] != "INFRA_ERROR" || !strings.Contains(fmt.Sprint(run["stop_reason"]), "controller restarted") {
		t.Fatalf("interrupted run: %v, want INFRA_ERROR (controller restarted)", run)
	}
	if got := fenceState(t); got != "sealed,"+runID {
		t.Fatalf("fence after restart = %s, want sealed for %s", got, runID)
	}
	time.Sleep(8 * time.Second) // past the delay: the old proxy scope is still open
	// The restart dropped the checkout, so orders did not retry; the delayed charge
	// was still forwarded by the old proxy scope at ~8 s and only the fence (sealed at
	// controller start) stops it. Exactly zero payments may exist.
	if n := countFor(t, "payments", runID); n != "0" {
		t.Fatalf("payments of the interrupted run = %s, want 0 (the fence must reject the late charge)", n)
	}
	before := countFor(t, "payments", runID)
	cleanPassAfter(t, "after controller restart")
	logs := composeLogs(t, "controller", since)
	if !strings.Contains(logs, "recovery ended leftover proxy run "+runID) {
		t.Fatalf("the first run after restart did not recover the proxy scope of %s:\n%s", runID, logs)
	}
	t.Logf("interrupted run %s: %s payments before recovery; fence then rotated to the next run", runID, before)
}
