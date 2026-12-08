//go:build integration

// DEMO-63, FR06: TIMEOUT on the live stand.
//
// The demo SUT cannot be made slow enough through proxy faults: orders bounds each
// downstream call with a 3 s client timeout (payments at most 2 attempts, inventory 1),
// so every injected delay ends in a 502 from orders after at most ~9 s, well inside
// the controller's 15 s checkout deadline (OTHER_FAILURE / ORIGINAL_FAILURE, or
// INFRA_ERROR when DEMO-74 settlement cannot finish). The one step of the checkout
// that has no bound of its own is orders' database write, which runs under the
// checkout request's context. These tests make that step wait on a row lock -- lock
// contention, a real cause of a hung service -- held by a separate transaction on the
// run's own order row. orders then cannot answer before the controller's real 15 s
// deadline expires; nothing in the controller, the stand configuration or the
// scenario's environment is changed, and the lock writes nothing.
//
// orders gives its write up because the controller dropped the checkout at the
// deadline: Go cancels orders' request context, and pgx then sends PostgreSQL a cancel
// request (a backend waiting on a lock does not notice a closed socket by itself). If
// that chain ever changed, these tests would fail (no GAVEUP), never pass falsely.
//
// What is out of reach on the demo SUT: at the deadline no proxied request of the run
// is in flight (orders' 3 s client bound ends them long before), so the "delayed or
// held request after TIMEOUT" case is covered by the DEMO-74 tests
// (lifecycle_test.go), not here; this test shows that the SUT's own write held across
// the deadline never lands.
//
// Needs docker + the compose stand (skipped otherwise).
package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const lockerApp = "demo63-order-row-lock"

// slowCheckout is a running lock helper: one psql session executing one DO block.
type slowCheckout struct {
	cmd    *exec.Cmd
	out    stampWriter
	done   chan error
	cancel context.CancelFunc
}

// armSlowCheckout starts the helper and returns once its session is running. The
// helper waits for the NEXT run admitted by the run fence (generation > the current
// one) -- i.e. after that run's Reset, so it never conflicts with the TRUNCATE --
// then for orders' first write of that run, locks that order row FOR UPDATE and holds
// the lock until the fence no longer admits the run (Seal at the run's end). It
// writes nothing. Its own statement_timeout bounds it if the run never comes.
func armSlowCheckout(t *testing.T) *slowCheckout {
	t.Helper()
	needCompose(t)
	gen := testapp(t, "select generation from repro_fence where id = 1")
	if _, err := strconv.Atoi(gen); err != nil {
		t.Fatalf("fence generation %q: %v", gen, err)
	}
	if n := testapp(t, "select count(*) from pg_stat_activity where application_name = '"+lockerApp+"'"); n != "0" {
		t.Fatalf("%s lock helper(s) of an earlier test still running", n)
	}
	block := `DO $$
DECLARE
  rid text; st text; cur text; blocked boolean; seen boolean := false; ended timestamptz;
  armed timestamptz := clock_timestamp();
BEGIN
  LOOP
    SELECT run_id INTO rid FROM repro_fence WHERE id = 1 AND state = 'open' AND generation > ` + gen + `;
    EXIT WHEN rid IS NOT NULL;
    IF clock_timestamp() > armed + interval '60 seconds' THEN
      RAISE EXCEPTION 'no run admitted within 60 s';
    END IF;
    PERFORM pg_sleep(0.005);
  END LOOP;
  LOOP
    PERFORM 1 FROM orders WHERE order_id = rid FOR UPDATE;
    EXIT WHEN FOUND;
    -- The run ended before orders wrote its row: hold nothing (a lock on the table
    -- would block the next run's TRUNCATE).
    SELECT state, coalesce(run_id, '') INTO st, cur FROM repro_fence WHERE id = 1;
    IF st <> 'open' OR cur <> rid THEN
      RAISE EXCEPTION 'run % ended before orders wrote its order row (fence %)', rid, st;
    END IF;
    PERFORM pg_sleep(0.005);
  END LOOP;
  RAISE NOTICE 'LOCKED run=% at=%', rid, to_char(clock_timestamp(), 'YYYY-MM-DD"T"HH24:MI:SS.MS');
  LOOP
    SELECT state, coalesce(run_id, '') INTO st, cur FROM repro_fence WHERE id = 1;
    IF ended IS NULL AND (st <> 'open' OR cur <> rid) THEN
      ended := clock_timestamp();
    END IF;
    -- After the run ended, keep the lock (at most 5 s) until orders' waiting write
    -- has gone, so the test sees whether orders gave it up or would have got the lock.
    EXIT WHEN ended IS NOT NULL AND (NOT seen OR clock_timestamp() > ended + interval '5 seconds');
    -- Is a backend (orders' final write) waiting for this lock? pg_locks is read live,
    -- unlike pg_stat_activity, which is snapshotted for the transaction.
    SELECT EXISTS (SELECT 1 FROM pg_locks l WHERE NOT l.granted AND pg_backend_pid() = ANY (pg_blocking_pids(l.pid))) INTO blocked;
    IF blocked AND NOT seen THEN
      seen := true;
      RAISE NOTICE 'WAITING run=% at=%', rid, to_char(clock_timestamp(), 'YYYY-MM-DD"T"HH24:MI:SS.MS');
    ELSIF seen AND NOT blocked THEN
      seen := false;
      RAISE NOTICE 'GAVEUP run=% at=%', rid, to_char(clock_timestamp(), 'YYYY-MM-DD"T"HH24:MI:SS.MS');
    END IF;
    PERFORM pg_sleep(0.01);
  END LOOP;
  RAISE NOTICE 'RELEASED run=% at=% fence=%', rid, to_char(clock_timestamp(), 'YYYY-MM-DD"T"HH24:MI:SS.MS'), st;
END $$`
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
	cmd := exec.CommandContext(ctx, "docker", "compose", "-f", "../../deploy/docker-compose.yml", "exec", "-T",
		"postgres-testapp", "psql", "-v", "ON_ERROR_STOP=1",
		"dbname=testapp user=reproservice application_name="+lockerApp,
		"-c", "SET statement_timeout = '120s'", "-c", block)
	s := &slowCheckout{cmd: cmd, done: make(chan error, 1), cancel: cancel}
	cmd.Stdout, cmd.Stderr = &s.out, &s.out
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatalf("start lock helper: %v", err)
	}
	go func() { s.done <- cmd.Wait() }()
	t.Cleanup(func() {
		// Never leave a lock behind for the next test: end the helper's backend (the
		// local docker client alone would not stop psql inside the container) and make
		// sure it is gone.
		defer cancel()
		if _, err := composePSQL("postgres-testapp", "testapp", "select pg_terminate_backend(pid) from pg_stat_activity where application_name = '"+lockerApp+"'"); err != nil {
			t.Errorf("ending the lock helper: %v", err)
		}
		select {
		case <-s.done:
		case <-time.After(10 * time.Second):
		}
		for i := 0; ; i++ {
			n, err := composePSQL("postgres-testapp", "testapp", "select count(*) from pg_stat_activity where application_name = '"+lockerApp+"'")
			if err == nil && n == "0" {
				return
			}
			if i == 50 {
				t.Errorf("lock helper session still present after cleanup (%q, %v): later runs may be blocked until its statement_timeout", n, err)
				return
			}
			time.Sleep(200 * time.Millisecond)
		}
	})
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if n := testapp(t, "select count(*) from pg_stat_activity where application_name = '"+lockerApp+"' and state = 'active'"); n == "1" {
			return s
		}
		select {
		case err := <-s.done:
			t.Fatalf("lock helper exited before the run: %v\n%s", err, s.out.String())
		case <-time.After(50 * time.Millisecond):
		}
	}
	t.Fatalf("lock helper not running after 20 s:\n%s", s.out.String())
	return nil
}

var lockerNotice = regexp.MustCompile(`(LOCKED|WAITING|GAVEUP|RELEASED) run=(\S+) at=(\S+)`)

// stampWriter collects the helper's output and records, on the host's monotonic
// clock, when each notice line arrived. PostgreSQL sends a notice as it is raised and
// psql prints it at once, so arrival times measure intervals without trusting the
// Docker VM's wall clock (which can be stepped by time synchronisation mid-run).
type stampWriter struct {
	mu      sync.Mutex
	buf     bytes.Buffer
	partial string
	arrived map[string]time.Time // notice kind -> first arrival
}

func (w *stampWriter) Write(p []byte) (int, error) {
	now := time.Now()
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf.Write(p)
	if w.arrived == nil {
		w.arrived = map[string]time.Time{}
	}
	lines := strings.Split(w.partial+string(p), "\n")
	w.partial = lines[len(lines)-1]
	for _, l := range lines[:len(lines)-1] {
		if m := lockerNotice.FindStringSubmatch(l); m != nil {
			if _, seen := w.arrived[m[1]]; !seen {
				w.arrived[m[1]] = now
			}
		}
	}
	return len(p), nil
}

func (w *stampWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

func (w *stampWriter) at(kind string) time.Time {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.arrived[kind]
}

// lockTimes is what the helper observed, on the test-app database clock: when it
// locked the order row, when orders' final write started waiting for that lock, when
// that write stopped waiting without the lock (orders gave up because its caller --
// the controller -- dropped the checkout), and when the helper released the lock.
// The host fields are the same events on the host's monotonic clock (stampWriter);
// only those are used for assertions.
type lockTimes struct {
	locked, waiting, gaveUp, released     time.Time
	hLocked, hWaiting, hGaveUp, hReleased time.Time
}

// finish waits (bounded) for the helper to release its lock and returns its timeline.
func (s *slowCheckout) finish(t *testing.T, runID string) lockTimes {
	t.Helper()
	select {
	case err := <-s.done:
		if err != nil {
			t.Fatalf("lock helper failed: %v\n%s", err, s.out.String())
		}
	case <-time.After(30 * time.Second):
		t.Fatalf("lock helper still holding the lock 30 s after the run ended:\n%s", s.out.String())
	}
	var lt lockTimes
	for _, m := range lockerNotice.FindAllStringSubmatch(s.out.String(), -1) {
		if m[2] != runID {
			t.Fatalf("lock helper locked run %s, want %s:\n%s", m[2], runID, s.out.String())
		}
		at, err := time.Parse("2006-01-02T15:04:05.000", m[3])
		if err != nil {
			t.Fatal(err)
		}
		switch m[1] {
		case "LOCKED":
			lt.locked = at
		case "WAITING":
			if !lt.waiting.IsZero() {
				t.Fatalf("orders' write waited for the lock twice:\n%s", s.out.String())
			}
			lt.waiting = at
		case "GAVEUP":
			lt.gaveUp = at
		case "RELEASED":
			lt.released = at
		}
	}
	lt.hLocked, lt.hWaiting, lt.hGaveUp, lt.hReleased = s.out.at("LOCKED"), s.out.at("WAITING"), s.out.at("GAVEUP"), s.out.at("RELEASED")
	if lt.locked.IsZero() || lt.released.IsZero() {
		t.Fatalf("lock helper output incomplete:\n%s", s.out.String())
	}
	return lt
}

// dbTime reads a timestamp from a stand database in the same format the helper uses.
func dbTime(t *testing.T, service, db, q string) time.Time {
	t.Helper()
	out, err := composePSQL(service, db, q)
	if err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	at, err := time.Parse("2006-01-02T15:04:05.000", out)
	if err != nil {
		t.Fatalf("%s: %q: %v", q, out, err)
	}
	return at
}

const pgTimeFmt = `'YYYY-MM-DD"T"HH24:MI:SS.MS'`

func timeoutScenario(id string) []byte {
	// The payments delay (well inside orders' 3 s client timeout) only keeps the
	// window between orders' first write and its final write wide; it is not what
	// makes the checkout late.
	return lifecycleScenario(id, 600, delayCharge("widen-window", 1, 1500))
}

// FR06/DEMO-63: a checkout that does not complete within the controller's 15 s
// deadline is TIMEOUT -- not CANCELLED, OTHER_FAILURE, INFRA_ERROR or a verdict --
// in the API and in the metadata database; the run is ended and sealed, nothing of it
// lands afterwards, and the next run is clean.
func TestFR06_LiveTimeout(t *testing.T) {
	needCompose(t)
	status, ver := postJSON(t, "/api/scenarios", timeoutScenario("fr06-live-timeout"))
	if status != 200 {
		t.Fatalf("POST /api/scenarios: %d %v", status, ver)
	}
	env, _ := ver["environment"].(map[string]any)
	if env["checkout_timeout_ms"] != 15000.0 {
		t.Fatalf("pinned checkout_timeout_ms = %v, want the stand's 15000 (unchanged)", env["checkout_timeout_ms"])
	}
	versionID := ver["version_id"].(string)

	lock := armSlowCheckout(t)
	start := time.Now()
	runID := startRun(t, versionID)
	run := waitTerminal(t, runID, 60*time.Second)
	wall := time.Since(start)
	lt := lock.finish(t, runID)

	// 2, 3, 6: the API's terminal status and outcome.
	if run["state"] != "COMPLETED" || run["outcome"] != "TIMEOUT" || run["stop_reason"] != "checkout did not complete within the timeout" {
		t.Fatalf("run %s: state=%v outcome=%v stop_reason=%v, want COMPLETED/TIMEOUT", runID, run["state"], run["outcome"], run["stop_reason"])
	}
	// 4: the persisted outcome is the same.
	if row, err := composePSQL("postgres-meta", "reproservice_meta",
		"select state||'|'||outcome||'|'||stop_reason from runs where run_id = '"+runID+"'"); err != nil ||
		row != "COMPLETED|TIMEOUT|checkout did not complete within the timeout" {
		t.Fatalf("persisted run %s: %q %v", runID, row, err)
	}

	// 1: the SUT did not complete before the deadline. Asserted on the host's monotonic
	// clock: from the helper's lock on the order row (1-6 ms after orders' first write,
	// i.e. the checkout start) to orders abandoning its held write. The database
	// timestamps (wall clock of the Docker VM) are only logged.
	checkoutStart := dbTime(t, "postgres-testapp", "testapp", "select to_char(created_at, "+pgTimeFmt+") from orders where order_id = '"+runID+"'")
	sealed := dbTime(t, "postgres-testapp", "testapp", "select to_char(updated_at, "+pgTimeFmt+") from repro_fence where id = 1")
	finalized := dbTime(t, "postgres-meta", "reproservice_meta", "select to_char(updated_at, "+pgTimeFmt+") from runs where run_id = '"+runID+"'")
	toSeal := sealed.Sub(checkoutStart)
	if lt.hWaiting.IsZero() || lt.hGaveUp.IsZero() {
		t.Fatalf("orders' final write was never seen waiting for the lock and giving up (waiting=%v gave up=%v): the SUT was not held by the lock", lt.hWaiting, lt.hGaveUp)
	}
	toDeadline := lt.hGaveUp.Sub(lt.hLocked)
	// Resolution: the helper polls every 10 ms; the fence's updated_at is the seal
	// transaction's start.
	t.Logf("run %s: configured deadline 15000 ms; host monotonic, from the lock on the new order row: orders' final write waits at %v, abandoned at %v (deadline expired), lock released at %v; wall clock POST -> terminal observed %v | DB clock, from checkout start: write waits %v, abandoned %v, fence sealed %v, outcome persisted %v, lock taken %v after checkout start",
		runID, lt.hWaiting.Sub(lt.hLocked), toDeadline, lt.hReleased.Sub(lt.hLocked), wall,
		lt.waiting.Sub(checkoutStart), lt.gaveUp.Sub(checkoutStart), toSeal, finalized.Sub(checkoutStart), lt.locked.Sub(checkoutStart))
	// The write was abandoned when the controller's deadline expired: not earlier
	// (orders would have answered before the deadline) and not much later. The lower
	// bound allows for orders' first write landing some time after the controller
	// started its 15 s timer (HTTP connection, pool acquisition on a loaded VM).
	if toDeadline < 14500*time.Millisecond || toDeadline > 16*time.Second {
		t.Fatalf("orders' write abandoned %v after the checkout started, want the controller's 15 s deadline", toDeadline)
	}
	// The fence is sealed by the abort (bounded at 10 s) right after the deadline; the
	// helper releases its lock within ~10 ms of seeing it sealed.
	if d := lt.hReleased.Sub(lt.hGaveUp); d > 11*time.Second {
		t.Fatalf("run sealed %v after the deadline: abort and seal exceed their 10 s bound", d)
	}
	if wall < 14500*time.Millisecond {
		t.Fatalf("run terminal %v after it was created: before the 15 s deadline", wall)
	}
	if st := testapp(t, "select status from orders where order_id = '"+runID+"'"); st != "pending" {
		t.Fatalf("orders row of the timed-out run has status %q: orders' final write landed", st)
	}

	// 7, 8: the run was ended and its fence sealed before the oracle; the oracle still
	// ran and saw the single charge made before the deadline (no violation), and the
	// outcome is TIMEOUT, not OTHER_FAILURE for the failed checkout. (TIMEOUT over
	// ORIGINAL_FAILURE is covered by the classify unit tests.)
	if got := fenceState(t); got != "sealed,"+runID {
		t.Fatalf("fence after the timed-out run = %s, want sealed,%s", got, runID)
	}
	if a, err := composePSQL("postgres-meta", "reproservice_meta",
		"select invariant_id||'|'||violated from assertions where run_id = '"+runID+"'"); err != nil || a != "payment_exactly_once|false" {
		t.Fatalf("assertion of the timed-out run: %q %v", a, err)
	}

	// 9, 10: nothing of the run lands later. orders gave its held write up at the
	// deadline (GAVEUP above), so no write of the run is even attempted after its end:
	// the fence rejection counter does not move (that the fence rejects a late write
	// is shown by TestLifecycle_StaleRequestWriteAndEventAfterRunEnded). The run's
	// journal is closed and its record does not change.
	rejections := func() string {
		return testapp(t, "select case when is_called then last_value else 0 end from repro_fence_rejections")
	}
	runRecord := func() string {
		r, err := composePSQL("postgres-meta", "reproservice_meta", "select state||'|'||outcome||'|'||stop_reason||'|'||updated_at||'|'||"+
			"(select string_agg(invariant_id||':'||violated, ',') from assertions where run_id = '"+runID+"') from runs where run_id = '"+runID+"'")
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	rejBefore, recBefore := rejections(), runRecord()
	events := func() string {
		n, err := composePSQL("postgres-meta", "reproservice_meta", "select count(*) from events where run_id = '"+runID+"'")
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	evBefore := events()
	time.Sleep(2 * time.Second)
	if st := testapp(t, "select status from orders where order_id = '"+runID+"'"); st != "pending" {
		t.Fatalf("orders row changed to %q after the run ended", st)
	}
	for tbl, want := range map[string]string{"payments": "1", "inventory_reservations": "1"} {
		if n := countFor(t, tbl, runID); n != want {
			t.Fatalf("%s rows of the timed-out run = %s, want %s", tbl, n, want)
		}
	}
	late, _ := json.Marshal(map[string]any{"event_id": fmt.Sprintf("late-%d", time.Now().UnixNano()), "run_id": runID,
		"logical_operation": "fr06-live-timeout", "source": "orders", "target": "payments", "method": "POST",
		"normalized_path": "/charge", "attempt": 1, "monotonic_offset_ms": 1, "phase": "response", "result": "forwarded"})
	resp, err := http.Post(base+"/internal/runs/"+runID+"/events", "application/json", bytes.NewReader(late))
	if err != nil {
		t.Fatal(err)
	}
	var lateBody map[string]any
	json.NewDecoder(resp.Body).Decode(&lateBody)
	resp.Body.Close()
	if resp.StatusCode != 409 || !strings.Contains(fmt.Sprint(lateBody), "RUN_FINALIZED") {
		t.Fatalf("late event for the timed-out run: %d %v, want 409 RUN_FINALIZED", resp.StatusCode, lateBody)
	}
	if evAfter := events(); evAfter != evBefore {
		t.Fatalf("events of the finalized run changed from %s to %s", evBefore, evAfter)
	}

	if r := rejections(); r != rejBefore {
		t.Fatalf("fence rejections %s -> %s after the run ended: a write of the timed-out run was attempted", rejBefore, r)
	}

	// 11, 12: the next normal run passes and only its own rows remain.
	cleanPassAfter(t, "after TIMEOUT")
	if strings.HasPrefix(fenceState(t), "open,") {
		t.Fatalf("fence still open after the next run: %s", fenceState(t))
	}
	if r := runRecord(); r != recBefore {
		t.Fatalf("the finalized TIMEOUT run changed after it ended:\nbefore %s\nafter  %s", recBefore, r)
	}
}
