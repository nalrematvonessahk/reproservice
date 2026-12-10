package proxy

import (
	"net/http"
	"reflect"
	"sync"
	"testing"
	"time"

	"reproservice/internal/schema"
)

func inventorySelector() schema.Selector {
	return schema.Selector{LogicalOperation: "checkout-001", Source: "orders", Target: "inventory", Method: "POST", NormalizedPath: "/reserve", Attempt: 1}
}

// newDAGHarness routes both payments and inventory to one upstream that records the
// order in which requests reached it.
func newDAGHarness(t *testing.T, hold time.Duration) (*harness, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var order []string
	h := newHarness(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		order = append(order, r.URL.Path)
		mu.Unlock()
		w.WriteHeader(200)
	}))
	h.s.routes["inventory"] = h.s.routes["payments"]
	h.s.holdTimeout = hold
	return h, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), order...)
	}
}

// FR13: a request matched by an intervention that depends on another is held until
// the predecessor has been executed, then released with its own fault applied.
func TestProxy_DependentRequestHeldUntilPredecessorExecuted(t *testing.T) {
	h, upstreamOrder := newDAGHarness(t, 3*time.Second)
	ivA := schema.Intervention{ID: "a", Selector: chargeSelector(), Action: schema.Action{Type: schema.ActionDelay, DelayMs: 50}}
	ivB := schema.Intervention{ID: "b", Selector: inventorySelector(), Action: schema.Action{Type: schema.ActionDelay, DelayMs: 1}, DependsOn: []string{"a"}}
	h.activate(t, ivA, ivB)

	bDone := make(chan time.Time, 1)
	go func() {
		resp, err := h.do(t, "POST", "/inventory/reserve", nil)
		if err == nil {
			resp.Body.Close()
		}
		bDone <- time.Now()
	}()

	select {
	case <-bDone:
		t.Fatal("dependent request must be held while its predecessor has not executed")
	case <-time.After(300 * time.Millisecond):
	}
	if got := upstreamOrder(); len(got) != 0 {
		t.Fatalf("held request must not reach upstream yet, got %v", got)
	}

	resp, err := h.do(t, "POST", "/payments/charge", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	aDone := time.Now()

	select {
	case bAt := <-bDone:
		if bAt.Before(aDone.Add(-20 * time.Millisecond)) {
			t.Fatal("dependent request finished before its predecessor")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("dependent request was not released after its predecessor executed")
	}
	if got, want := upstreamOrder(), []string{"/charge", "/reserve"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("upstream order %v, want %v", got, want)
	}

	fired, blocked, err := h.s.run.finish(h.runID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(fired, map[string]int{"a": 1, "b": 1}) || len(blocked) != 0 {
		t.Fatalf("fired=%v blocked=%v", fired, blocked)
	}
	for _, ev := range h.waitEvents(t, 2) {
		if ev.ActionID == "b" && ev.Result != schema.ResultFaulted {
			t.Fatalf("released request must carry its own fault, got %+v", ev)
		}
	}
}

// FR13: if the predecessor never executes within the hold window, the dependent
// request is released WITHOUT its fault, and the run reports it as blocked so the
// controller does not count the scenario as executed as defined.
func TestProxy_DependentReleasedUnfaultedWhenPredecessorNeverRuns(t *testing.T) {
	h, upstreamOrder := newDAGHarness(t, 200*time.Millisecond)
	ivA := schema.Intervention{ID: "a", Selector: chargeSelector(), Action: schema.Action{Type: schema.ActionHTTPError, StatusCode: 503}}
	ivB := schema.Intervention{ID: "b", Selector: inventorySelector(), Action: schema.Action{Type: schema.ActionHTTPError, StatusCode: 500}, DependsOn: []string{"a"}}
	h.activate(t, ivA, ivB)

	start := time.Now()
	resp, err := h.do(t, "POST", "/inventory/reserve", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if took := time.Since(start); took < 150*time.Millisecond {
		t.Fatalf("request must be held for the hold window first, released after %s", took)
	}
	if resp.StatusCode != 200 {
		t.Fatalf("blocked intervention must not inject its fault, got status %d", resp.StatusCode)
	}
	if got := upstreamOrder(); !reflect.DeepEqual(got, []string{"/reserve"}) {
		t.Fatalf("released request must reach upstream, got %v", got)
	}

	evs := h.waitEvents(t, 1)
	var held *schema.Event
	for i := range evs {
		if evs[i].ActionID == "b" {
			held = &evs[i]
		}
	}
	if held == nil || held.Result != schema.ResultHeld {
		t.Fatalf("expected an event with action_id b and result held, got %+v", evs)
	}

	fired, blocked, err := h.s.run.finish(h.runID)
	if err != nil {
		t.Fatal(err)
	}
	if fired["b"] != 1 || blocked["b"] != 1 || fired["a"] != 0 {
		t.Fatalf("fired=%v blocked=%v", fired, blocked)
	}
}

// A predecessor that is not active in this run can never execute: the dependent
// request is released at once (no pointless wait) and reported as blocked.
func TestProxy_DependencyOnInactiveInterventionReleasesImmediately(t *testing.T) {
	h, _ := newDAGHarness(t, 5*time.Second)
	ivB := schema.Intervention{ID: "b", Selector: inventorySelector(), Action: schema.Action{Type: schema.ActionHTTPError, StatusCode: 500}, DependsOn: []string{"a"}}
	h.activate(t, ivB)

	start := time.Now()
	resp, err := h.do(t, "POST", "/inventory/reserve", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if took := time.Since(start); took > time.Second {
		t.Fatalf("must not wait for an inactive predecessor, took %s", took)
	}
	if resp.StatusCode != 200 {
		t.Fatalf("blocked intervention must not inject its fault, got %d", resp.StatusCode)
	}
	_, blocked, _ := h.s.run.finish(h.runID)
	if blocked["b"] != 1 {
		t.Fatalf("blocked=%v", blocked)
	}
}

// Finishing the run wakes a held request instead of leaving it parked until the hold
// window expires -- and the woken request is NOT forwarded.
//
// DEMO-74: this test used to require the woken request to "pass through unfaulted"
// (200 from upstream). That expectation was the defect itself: a request released after
// its run ended reached upstream during the next run and wrote a row there (the
// cancelled reduction candidate's inventory reservation that survived the next reset).
// A request of an ended run must never reach upstream; it is answered 503 RUN_ENDED.
func TestProxy_FinishReleasesHeldRequest(t *testing.T) {
	h, reached := newDAGHarness(t, 10*time.Second)
	ivA := schema.Intervention{ID: "a", Selector: chargeSelector(), Action: schema.Action{Type: schema.ActionDelay, DelayMs: 1}}
	ivB := schema.Intervention{ID: "b", Selector: inventorySelector(), Action: schema.Action{Type: schema.ActionHTTPError, StatusCode: 500}, DependsOn: []string{"a"}}
	h.activate(t, ivA, ivB)

	done := make(chan int, 1)
	go func() {
		resp, err := h.do(t, "POST", "/inventory/reserve", nil)
		if err != nil {
			done <- -1
			return
		}
		resp.Body.Close()
		done <- resp.StatusCode
	}()
	waitInflight(t, h.s.run, 1)
	start := time.Now()
	if _, _, err := h.s.run.finish(h.runID); err != nil {
		t.Fatal(err)
	}
	select {
	case code := <-done:
		if code != 503 {
			t.Fatalf("a held request of an ended run must be answered 503, got %d", code)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("finish must release a held request")
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("finish took %v to wake the held request", d)
	}
	if got := reached(); len(got) != 0 {
		t.Fatalf("a held request of an ended run reached upstream: %v", got)
	}
}

// waitInflight waits until n admitted run requests are in flight in the proxy.
func waitInflight(t *testing.T, a *activeRun, n int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		a.mu.Lock()
		got := a.inflightAll
		a.mu.Unlock()
		if got >= n {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("expected %d run requests in flight", n)
}
