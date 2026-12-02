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
