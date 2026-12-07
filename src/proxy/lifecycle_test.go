package main

// DEMO-74: run-scoped request lifecycle. A request of a run reaches upstream only while
// the run is open; the caller giving up does not cancel it, the run ending does; the
// controller can wait (bounded) until none is in flight.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"reproservice/internal/schema"
)

// runUpstream counts requests that reached it and can be made to block until the
// request's own context ends (to observe cancellation of a forwarded call).
type runUpstream struct {
	reached   atomic.Int64
	block     atomic.Bool
	cancelled atomic.Int64
}

func (u *runUpstream) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	io.ReadAll(r.Body) // a Go server notices a client disconnect only after the body is read
	u.reached.Add(1)
	if u.block.Load() {
		<-r.Context().Done()
		u.cancelled.Add(1)
		return
	}
	w.WriteHeader(200)
	w.Write([]byte(`{"payment_id":"p"}`))
}

func delayIV(ms int) schema.Intervention {
	return schema.Intervention{ID: "d", Selector: chargeSelector(), Action: schema.Action{Type: schema.ActionDelay, DelayMs: ms}}
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for: %s", what)
}

func asyncDo(t *testing.T, h *harness, path string) <-chan int {
	ch := make(chan int, 1)
	go func() {
		resp, err := h.do(t, "POST", path, nil)
		if err != nil {
			ch <- -1
			return
		}
		resp.Body.Close()
		ch <- resp.StatusCode
	}()
	return ch
}

func TestLifecycle_FinishDuringDelayDoesNotForward(t *testing.T) {
	up := &runUpstream{}
	h := newHarness(t, up)
	h.activate(t, delayIV(5000))
	res := asyncDo(t, h, "/payments/charge")
	waitInflight(t, h.s.run, 1)

	start := time.Now()
	_, _, rep, err := h.s.run.terminate(h.runID, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if code := <-res; code != 503 {
		t.Fatalf("delayed request of an ended run: status %d, want 503", code)
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("the delay was not interrupted by the run's end (%v)", d)
	}
	if !rep.Settled || rep.Pending != 0 || rep.Aborted != 1 {
		t.Fatalf("report %+v, want settled, 0 pending, 1 aborted", rep)
	}
	time.Sleep(200 * time.Millisecond)
	if n := up.reached.Load(); n != 0 {
		t.Fatalf("aborted delayed request reached upstream %d times", n)
	}
}

// The caller giving up (orders' client timeout) is not the run ending: the delayed
// request still reaches upstream, as on a real network, and settle waits for it.
func TestLifecycle_CallerTimeoutDoesNotCancelDelayedRequest_SettleWaitsForIt(t *testing.T) {
	up := &runUpstream{}
	h := newHarness(t, up)
	h.activate(t, delayIV(800))

	req, _ := http.NewRequest("POST", h.srv.URL+"/payments/charge", nil)
	req.Header.Set("X-Run-Id", h.runID)
	req.Header.Set("X-Logical-Operation", "checkout-001")
	req.Header.Set("X-Source", "orders")
	req.Header.Set("X-Attempt", "1")
	if _, err := (&http.Client{Timeout: 300 * time.Millisecond}).Do(req); err == nil {
		t.Fatal("the caller should have timed out during the delay")
	}
	rep, err := h.s.run.settle(h.runID, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Settled || rep.Pending != 0 {
		t.Fatalf("settle report %+v, want settled", rep)
	}
	if n := up.reached.Load(); n != 1 {
		t.Fatalf("delayed request reached upstream %d times, want 1 (before settle returned)", n)
	}
	evs := h.waitEvents(t, 1)
	if len(evs) != 1 || evs[0].Result != schema.ResultFaulted || evs[0].ActionID != "d" {
		t.Fatalf("journal must still record the injected delay, got %+v", evs)
	}
}

func TestLifecycle_SettleClosesAdmission_LateRequestRejectedAndCounted(t *testing.T) {
	up := &runUpstream{}
	h := newHarness(t, up)
	h.activate(t)
	if rep, err := h.s.run.settle(h.runID, time.Second); err != nil || !rep.Settled {
		t.Fatalf("settle idle run: %+v %v", rep, err)
	}
	if code := <-asyncDo(t, h, "/payments/charge"); code != 503 {
		t.Fatalf("request after settle: %d, want 503", code)
	}
	if up.reached.Load() != 0 {
		t.Fatal("a request arriving after settle reached upstream")
	}
	_, _, rep, err := h.s.run.terminate(h.runID, time.Second)
	if err != nil || rep.LateRejected != 1 {
		t.Fatalf("finish report %+v %v, want late_rejected=1", rep, err)
	}
}

func TestLifecycle_SettleTimesOutWithPending_ThenFinishAborts(t *testing.T) {
	up := &runUpstream{}
	h := newHarness(t, up)
	h.activate(t, delayIV(3000))
	res := asyncDo(t, h, "/payments/charge")
	waitInflight(t, h.s.run, 1)

	start := time.Now()
	rep, err := h.s.run.settle(h.runID, 200*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Settled || rep.Pending != 1 {
		t.Fatalf("settle report %+v, want not settled with 1 pending", rep)
	}
	if d := time.Since(start); d < 200*time.Millisecond || d > time.Second {
		t.Fatalf("settle waited %v, want ~200ms", d)
	}
	_, _, frep, err := h.s.run.terminate(h.runID, time.Second)
	if err != nil || !frep.Settled || frep.Aborted != 1 {
		t.Fatalf("finish report %+v %v", frep, err)
	}
	if code := <-res; code != 503 {
		t.Fatalf("status %d, want 503", code)
	}
	if up.reached.Load() != 0 {
		t.Fatal("the unsettled delayed request reached upstream after the run ended")
	}
}

func TestLifecycle_StaleRequestOfEndedRunRejected_OtherTrafficPassesThrough(t *testing.T) {
	up := &runUpstream{}
	h := newHarness(t, up)
	h.activate(t)
	if _, _, err := h.s.run.finish(h.runID); err != nil {
		t.Fatal(err)
	}
	if code := <-asyncDo(t, h, "/payments/charge"); code != 503 {
		t.Fatalf("stale request: %d, want 503", code)
	}
	if up.reached.Load() != 0 {
		t.Fatal("stale request reached upstream")
	}
	// Traffic of no run / an unknown run (health probes, the overhead tool) is unchanged.
	for _, id := range []string{"", "overhead-probe"} {
		h.runID = id
		if code := <-asyncDo(t, h, "/payments/healthz"); code != 200 {
			t.Fatalf("pass-through for run id %q: %d", id, code)
		}
	}
	if up.reached.Load() != 2 {
		t.Fatalf("pass-through requests reached upstream %d times, want 2", up.reached.Load())
	}
	if err := h.s.run.activate("run-test", nil); err == nil {
		t.Fatal("an ended run must not be activated again")
	}
}

// An upstream call already in progress when the run ends completes (cutting it off
// would not un-send it); finish waits for it, so afterwards nothing of the run is
// still on its way to, or being processed by, the service.
func TestLifecycle_FinishLetsForwardInProgressComplete(t *testing.T) {
	release := make(chan struct{})
	atUpstream := make(chan struct{}, 1)
	var done atomic.Int64
	h := newHarness(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.ReadAll(r.Body)
		atUpstream <- struct{}{}
		<-release
		done.Add(1)
		w.WriteHeader(200)
	}))
	h.activate(t)
	res := asyncDo(t, h, "/payments/charge")
	<-atUpstream // the call is now being processed by the upstream
	go func() { time.Sleep(150 * time.Millisecond); close(release) }()
	_, _, rep, err := h.s.run.terminate(h.runID, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if done.Load() != 1 || !rep.Settled || rep.Pending != 0 || rep.Ambiguous != 0 || rep.Aborted != 0 {
		t.Fatalf("finish returned before the in-progress call completed: done=%d report %+v", done.Load(), rep)
	}
	if code := <-res; code != 200 {
		t.Fatalf("completed call: status %d, want 200", code)
	}
}

// A stuck upstream call is not waited for beyond the finish bound (Pending reports it,
// the controller then treats the stand as unsafe) and ends at the upstream timeout as
// ambiguous.
func TestLifecycle_StuckUpstreamCallBoundedAndReported(t *testing.T) {
	up := &runUpstream{}
	up.block.Store(true)
	h := newHarness(t, up)
	h.s.upstreamTimeout = 600 * time.Millisecond
	h.activate(t)
	res := asyncDo(t, h, "/payments/charge")
	eventually(t, "request reaches upstream", func() bool { return up.reached.Load() == 1 })
	_, _, rep, err := h.s.run.terminate(h.runID, 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Settled || rep.Pending != 1 {
		t.Fatalf("report %+v, want 1 pending", rep)
	}
	if code := <-res; code != 502 {
		t.Fatalf("status %d, want 502 at the upstream timeout", code)
	}
	if _, pending := h.s.run.abortActive(time.Second); pending != 0 {
		t.Fatalf("%d run requests still in flight after the upstream timeout", pending)
	}
}

func TestLifecycle_DropResponseForwardBoundedByUpstreamTimeout(t *testing.T) {
	up := &runUpstream{}
	up.block.Store(true)
	h := newHarness(t, up)
	h.s.upstreamTimeout = 150 * time.Millisecond
	h.activate(t, schema.Intervention{ID: "f", Selector: chargeSelector(), Action: schema.Action{Type: schema.ActionDropResponseAfterSuccess}})
	start := time.Now()
	if code := <-asyncDo(t, h, "/payments/charge"); code != 502 {
		t.Fatalf("status %d, want 502", code)
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("upstream call not bounded: %v", d)
	}
	rep, err := h.s.run.settle(h.runID, time.Second)
	if err != nil || !rep.Settled || rep.Ambiguous != 1 {
		t.Fatalf("settle report %+v %v, want settled with 1 ambiguous", rep, err)
	}
}

func TestLifecycle_AbortActiveEndsRunAndWaitsForAllHandlers(t *testing.T) {
	up := &runUpstream{}
	h := newHarness(t, up)
	if id, pending := h.s.run.abortActive(time.Second); id != "" || pending != 0 {
		t.Fatalf("idle proxy: %q %d", id, pending)
	}
	h.activate(t, delayIV(5000))
	res := asyncDo(t, h, "/payments/charge")
	waitInflight(t, h.s.run, 1)
	id, pending := h.s.run.abortActive(2 * time.Second)
	if id != h.runID || pending != 0 {
		t.Fatalf("abortActive = %q, %d pending", id, pending)
	}
	if code := <-res; code != 503 {
		t.Fatalf("status %d, want 503", code)
	}
	if up.reached.Load() != 0 {
		t.Fatal("request of the aborted run reached upstream")
	}
	if err := h.s.run.activate("run-next", nil); err != nil {
		t.Fatalf("stand not reusable after abortActive: %v", err)
	}
}

// Requests racing with finish: whatever was admitted before finish has ended (or been
// aborted) when finish returns, and nothing of the run reaches upstream afterwards.
func TestLifecycle_ConcurrentArrivalsVersusFinish(t *testing.T) {
	for round := 0; round < 20; round++ {
		up := &runUpstream{}
		h := newHarness(t, up)
		h.runID = fmt.Sprintf("run-race-%d", round)
		h.activate(t, schema.Intervention{ID: "d", Selector: schema.Selector{LogicalOperation: "checkout-001", Source: "orders",
			Target: "payments", Method: "POST", NormalizedPath: "/slow", Attempt: 1}, Action: schema.Action{Type: schema.ActionDelay, DelayMs: 20}})
		var wg sync.WaitGroup
		for i := 0; i < 30; i++ {
			wg.Add(1)
			path := "/payments/charge"
			if i%3 == 0 {
				path = "/payments/slow"
			}
			go func() {
				defer wg.Done()
				if resp, err := h.do(t, "POST", path, nil); err == nil {
					resp.Body.Close()
				}
			}()
		}
		time.Sleep(time.Duration(round%5) * time.Millisecond)
		_, _, rep, err := h.s.run.terminate(h.runID, 2*time.Second)
		if err != nil || rep.Pending != 0 {
			t.Fatalf("round %d: finish %+v %v", round, rep, err)
		}
		after := up.reached.Load()
		wg.Wait()
		time.Sleep(50 * time.Millisecond)
		if got := up.reached.Load(); got != after {
			t.Fatalf("round %d: %d requests reached upstream after finish returned", round, got-after)
		}
	}
}

func TestLifecycle_TerminatedRunsBounded(t *testing.T) {
	a := &activeRun{}
	for i := 0; i < 3*terminatedCap; i++ {
		a.rememberTerminatedLocked(fmt.Sprintf("r%d", i))
	}
	if len(a.terminated) != terminatedCap {
		t.Fatalf("terminated set grew to %d", len(a.terminated))
	}
	if !a.terminated[fmt.Sprintf("r%d", 3*terminatedCap-1)] || a.terminated["r0"] {
		t.Fatal("ring must keep the most recent ids")
	}
}

func TestLifecycle_AdminSettleAndFinishReportOverHTTP(t *testing.T) {
	up := &runUpstream{}
	h := newHarness(t, up)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /admin/runs/{run_id}/settle", h.s.handleAdminSettle)
	mux.HandleFunc("DELETE /admin/runs/{run_id}/activate", h.s.handleAdminDeactivate)
	srv := newTestServer(t, mux)
	h.activate(t)

	resp, err := http.Post(srv+"/admin/runs/"+h.runID+"/settle?timeout_ms=100", "application/json", nil)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("settle: %v %v", resp, err)
	}
	resp.Body.Close()
	resp, _ = http.Post(srv+"/admin/runs/"+h.runID+"/settle?timeout_ms=999999", "application/json", nil)
	if resp.StatusCode != 400 {
		t.Fatalf("unbounded settle wait accepted: %d", resp.StatusCode)
	}
	resp.Body.Close()
	req, _ := http.NewRequestWithContext(context.Background(), "DELETE", srv+"/admin/runs/"+h.runID+"/activate?wait_ms=100", nil)
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("finish: %v %v", resp, err)
	}
	resp.Body.Close()
}

func newTestServer(t *testing.T, h http.Handler) string {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv.URL
}

// A plain forward cut off by the upstream timeout is ambiguous (its write may or may
// not have happened), which is what makes the controller refuse a verdict.
func TestLifecycle_PlainForwardTimeoutIsAmbiguous(t *testing.T) {
	up := &runUpstream{}
	up.block.Store(true)
	h := newHarness(t, up)
	h.s.upstreamTimeout = 150 * time.Millisecond
	h.activate(t)
	if code := <-asyncDo(t, h, "/payments/charge"); code != 502 {
		t.Fatalf("status %d, want 502", code)
	}
	rep, err := h.s.run.settle(h.runID, time.Second)
	if err != nil || !rep.Settled || rep.Ambiguous != 1 {
		t.Fatalf("settle report %+v %v, want settled with 1 ambiguous", rep, err)
	}
}

func TestLifecycle_AdminJSONContract(t *testing.T) {
	up := &runUpstream{}
	h := newHarness(t, up)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /admin/runs/{run_id}/settle", h.s.handleAdminSettle)
	mux.HandleFunc("DELETE /admin/runs/{run_id}/activate", h.s.handleAdminDeactivate)
	mux.HandleFunc("POST /admin/abort-active", h.s.handleAdminAbortActive)
	srv := newTestServer(t, mux)
	decode := func(resp *http.Response, err error) map[string]any {
		t.Helper()
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("%v %v", resp, err)
		}
		defer resp.Body.Close()
		var m map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	h.activate(t, delayIV(5))
	if m := decode(http.Post(srv+"/admin/runs/"+h.runID+"/settle?timeout_ms=100", "application/json", nil)); m["settled"] != true || m["pending"] != 0.0 {
		t.Fatalf("settle body %v", m)
	}
	req, _ := http.NewRequest("DELETE", srv+"/admin/runs/"+h.runID+"/activate?wait_ms=100", nil)
	m := decode(http.DefaultClient.Do(req))
	if m["status"] != "deactivated" || m["pending"] != 0.0 || m["fired"] == nil {
		t.Fatalf("finish body %v", m)
	}
	h.runID = "run-2"
	h.activate(t)
	if m := decode(http.Post(srv+"/admin/abort-active?wait_ms=100", "application/json", nil)); m["aborted_run"] != "run-2" || m["pending"] != 0.0 {
		t.Fatalf("abort-active body %v", m)
	}
	if m := decode(http.Post(srv+"/admin/abort-active?wait_ms=100", "application/json", nil)); m["aborted_run"] != "" {
		t.Fatalf("abort-active with nothing active: %v", m)
	}
}

// Re-activating the active run keeps its in-flight tracking: a later settle still
// waits for requests admitted before the re-activation.
func TestLifecycle_ReactivationKeepsInflightTracking(t *testing.T) {
	up := &runUpstream{}
	h := newHarness(t, up)
	h.activate(t, delayIV(3000))
	res := asyncDo(t, h, "/payments/charge")
	waitInflight(t, h.s.run, 1)
	h.activate(t)
	rep, err := h.s.run.settle(h.runID, 100*time.Millisecond)
	if err != nil || rep.Settled || rep.Pending != 1 {
		t.Fatalf("settle after re-activation: %+v %v, want 1 pending", rep, err)
	}
	if _, _, frep, _ := h.s.run.terminate(h.runID, time.Second); frep.Pending != 0 || frep.Aborted != 1 {
		t.Fatalf("finish %+v", frep)
	}
	<-res
	if up.reached.Load() != 0 {
		t.Fatal("request reached upstream after the run ended")
	}
}

// The admin settle stops waiting when the controller gives up on the call.
func TestLifecycle_SettleStopsWhenCallerGivesUp(t *testing.T) {
	h := newHarness(t, &runUpstream{})
	h.activate(t, delayIV(3000))
	res := asyncDo(t, h, "/payments/charge")
	waitInflight(t, h.s.run, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	rep, err := h.s.run.settleCtx(ctx, h.runID, 10*time.Second)
	if err != nil || rep.Settled || time.Since(start) > time.Second {
		t.Fatalf("settle %+v %v after %v", rep, err, time.Since(start))
	}
	h.s.run.terminate(h.runID, time.Second)
	<-res
}
