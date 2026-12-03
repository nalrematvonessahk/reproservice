package main

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"reproservice/internal/schema"
)

// harness runs the real proxy handler between a test client, a fake upstream
// ("payments") and a fake controller that collects the emitted events.
type harness struct {
	s     *server
	srv   *httptest.Server
	logs  *bytes.Buffer
	mu    sync.Mutex
	evs   []schema.Event
	runID string
}

func newHarness(t *testing.T, upstream http.Handler) *harness {
	t.Helper()
	h := &harness{logs: &bytes.Buffer{}, runID: "run-test"}

	up := httptest.NewServer(upstream)
	t.Cleanup(up.Close)
	ctrl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var ev schema.Event
		if err := json.NewDecoder(r.Body).Decode(&ev); err == nil {
			h.mu.Lock()
			h.evs = append(h.evs, ev)
			h.mu.Unlock()
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	t.Cleanup(ctrl.Close)

	upURL, _ := url.Parse(up.URL)
	h.s = &server{
		routes:    map[string]*url.URL{"payments": upURL},
		run:       &activeRun{},
		sink:      &eventSink{controllerURL: ctrl.URL, client: &http.Client{Timeout: 2 * time.Second}},
		startedAt: time.Now(),
	}
	h.srv = httptest.NewServer(http.HandlerFunc(h.s.handleProxy))
	t.Cleanup(h.srv.Close)

	log.SetOutput(io.MultiWriter(h.logs, os.Stderr))
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	return h
}

func (h *harness) events() []schema.Event {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]schema.Event(nil), h.evs...)
}

// waitEvents waits until at least n events arrived: the proxy may emit after it has
// already written the response the client is reading.
func (h *harness) waitEvents(t *testing.T, n int) []schema.Event {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		evs := h.events()
		if len(evs) >= n || time.Now().After(deadline) {
			return evs
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (h *harness) activate(t *testing.T, ivs ...schema.Intervention) {
	t.Helper()
	if err := h.s.run.activate(h.runID, ivs); err != nil {
		t.Fatalf("activate: %v", err)
	}
}

// do sends one request through the proxy as service "orders" in logical
// operation "checkout-001", attempt 1, plus any extra headers.
func (h *harness) do(t *testing.T, method, path string, extra http.Header) (*http.Response, error) {
	t.Helper()
	req, _ := http.NewRequest(method, h.srv.URL+path, strings.NewReader(`{"order_id":"o-1"}`))
	req.Header.Set("X-Run-Id", h.runID)
	req.Header.Set("X-Logical-Operation", "checkout-001")
	req.Header.Set("X-Source", "orders")
	req.Header.Set("X-Attempt", "1")
	for k, vs := range extra {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	return (&http.Client{Timeout: 5 * time.Second}).Do(req)
}

func chargeSelector() schema.Selector {
	return schema.Selector{LogicalOperation: "checkout-001", Source: "orders", Target: "payments", Method: "POST", NormalizedPath: "/charge", Attempt: 1}
}

func TestProxy_SecretsForwardedIntactButNeverRecorded(t *testing.T) {
	var got http.Header
	h := newHarness(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		w.Header().Set("Set-Cookie", "sid=CANARY-SET-7f3a")
		w.WriteHeader(200)
	}))
	extra := http.Header{}
	extra.Set("Authorization", "Bearer CANARY-AUTH-7f3a")
	extra.Set("Cookie", "s=CANARY-COOKIE-7f3a")

	resp, err := h.do(t, "POST", "/payments/charge", extra)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	resp.Body.Close()

	if got.Get("Authorization") != "Bearer CANARY-AUTH-7f3a" {
		t.Errorf("upstream must receive the real Authorization header, got %q", got.Get("Authorization"))
	}
	if got.Get("Cookie") != "s=CANARY-COOKIE-7f3a" {
		t.Errorf("upstream must receive the real Cookie header, got %q", got.Get("Cookie"))
	}
	if resp.Header.Get("Set-Cookie") != "sid=CANARY-SET-7f3a" {
		t.Errorf("caller must receive upstream Set-Cookie, got %q", resp.Header.Get("Set-Cookie"))
	}

	evs := h.waitEvents(t, 1)
	if len(evs) == 0 {
		t.Fatal("expected at least one event")
	}
	b, _ := json.Marshal(evs)
	for _, canary := range []string{"CANARY-AUTH", "CANARY-COOKIE", "CANARY-SET"} {
		if strings.Contains(string(b), canary) {
			t.Errorf("events contain secret %s: %s", canary, b)
		}
		if strings.Contains(h.logs.String(), canary) {
			t.Errorf("proxy logs contain secret %s", canary)
		}
	}
}

// countingUpstream replies with status/body and counts how often it was reached.
func countingUpstream(status int, body string, hits *int32) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(hits, 1)
		w.WriteHeader(status)
		io.WriteString(w, body)
	})
}

func TestProxy_HTTPErrorSynthesizedWithoutCallingUpstream(t *testing.T) {
	var hits int32
	h := newHarness(t, countingUpstream(200, "ok", &hits))
	iv := schema.Intervention{ID: "err-503", Selector: chargeSelector(), Action: schema.Action{Type: schema.ActionHTTPError, StatusCode: 503}}
	h.activate(t, iv)

	resp, err := h.do(t, "POST", "/payments/charge", nil)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	resp.Body.Close()

	if resp.StatusCode != 503 {
		t.Errorf("status = %d, want 503", resp.StatusCode)
	}
	if hits := atomic.LoadInt32(&hits); hits != 0 {
		t.Errorf("upstream was called %d times; the error must be synthesized before upstream (FR04)", hits)
	}
	evs := h.waitEvents(t, 1)
	if len(evs) != 1 {
		t.Fatalf("events = %d, want 1: %+v", len(evs), evs)
	}
	ev := evs[0]
	if ev.Phase != schema.PhaseFault || ev.Result != schema.ResultFaulted || ev.StatusCode != 503 || ev.ActionID != "err-503" {
		t.Errorf("event = %+v, want fault/faulted 503 with action err-503", ev)
	}
}

func TestProxy_DelayAppliedAndRecorded(t *testing.T) {
	var hits int32
	h := newHarness(t, countingUpstream(200, "ok", &hits))
	iv := schema.Intervention{ID: "slow-120", Selector: chargeSelector(), Action: schema.Action{Type: schema.ActionDelay, DelayMs: 120}}
	h.activate(t, iv)

	start := time.Now()
	resp, err := h.do(t, "POST", "/payments/charge", nil)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	resp.Body.Close()
	if el := time.Since(start); el < 120*time.Millisecond {
		t.Errorf("elapsed %v, want >= 120ms", el)
	}
	if hits := atomic.LoadInt32(&hits); hits != 1 {
		t.Errorf("upstream hits = %d, want 1", hits)
	}
	evs := h.waitEvents(t, 1)
	found := false
	for _, ev := range evs {
		if ev.ActionID == "slow-120" && ev.Result == schema.ResultFaulted && ev.StatusCode == 200 {
			found = true
		}
	}
	if !found {
		t.Errorf("no event records the injected delay (action_id slow-120, result faulted, status 200): %+v", evs)
	}
}

func TestProxy_DropResponseAfterSuccess(t *testing.T) {
	var hits int32
	h := newHarness(t, countingUpstream(200, `{"payment_id":"p-1"}`, &hits))
	iv := schema.Intervention{ID: "drop-1", Selector: chargeSelector(), Action: schema.Action{Type: schema.ActionDropResponseAfterSuccess}}
	h.activate(t, iv)

	resp, err := h.do(t, "POST", "/payments/charge", nil)
	if err == nil {
		resp.Body.Close()
		t.Fatalf("caller got a response (status %d); the connection must be closed without one", resp.StatusCode)
	}
	if hits := atomic.LoadInt32(&hits); hits != 1 {
		t.Errorf("upstream hits = %d, want 1 (operation completes upstream, FR05)", hits)
	}
	evs := h.waitEvents(t, 2)
	if len(evs) != 2 {
		t.Fatalf("events = %d, want 2: %+v", len(evs), evs)
	}
	first, drop := evs[0], evs[1]
	if first.Phase != schema.PhaseResponse || first.Result != schema.ResultForwarded || first.StatusCode != 200 {
		t.Errorf("first event = %+v, want response/forwarded 200", first)
	}
	if drop.Phase != schema.PhaseFault || drop.Result != schema.ResultDropped || drop.ParentEventID != first.EventID || drop.ActionID != "drop-1" {
		t.Errorf("drop event = %+v, want fault/dropped, parent %s, action drop-1", drop, first.EventID)
	}
}

func TestProxy_DropAction_Non2xxRelayedUntouched(t *testing.T) {
	var hits int32
	h := newHarness(t, countingUpstream(500, "boom", &hits))
	iv := schema.Intervention{ID: "drop-1", Selector: chargeSelector(), Action: schema.Action{Type: schema.ActionDropResponseAfterSuccess}}
	h.activate(t, iv)

	resp, err := h.do(t, "POST", "/payments/charge", nil)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 500 || string(body) != "boom" {
		t.Errorf("got %d %q, want 500 \"boom\" relayed untouched", resp.StatusCode, body)
	}
	for _, ev := range h.waitEvents(t, 1) {
		if ev.Result == schema.ResultDropped {
			t.Errorf("unexpected dropped event for a non-2xx upstream reply: %+v", ev)
		}
	}
}
