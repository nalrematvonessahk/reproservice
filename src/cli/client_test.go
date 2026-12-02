package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestClient_DoesNotFollowRedirects(t *testing.T) {
	var elsewhere atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		elsewhere.Add(1)
		writeJSON(w, 202, map[string]string{"run_id": "run_elsewhere"})
	}))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	defer srv.Close()

	c := newClient(srv.URL, time.Second)
	_, _, err := c.createRun(context.Background(), "ver", "key")
	var se *statusError
	if !errors.As(err, &se) || se.status != http.StatusTemporaryRedirect || !strings.Contains(se.message, "redirect refused") {
		t.Fatalf("want refused 307, got %v", err)
	}
	if err := c.health(context.Background()); err == nil {
		t.Fatal("redirected health check must fail")
	}
	if n := elsewhere.Load(); n != 0 {
		t.Fatalf("redirect target was contacted %d times", n)
	}
}

func TestClient_IgnoresEnvironmentProxy(t *testing.T) {
	if newClient("http://127.0.0.1:1", time.Second).http.Transport.(*http.Transport).Proxy != nil {
		t.Fatal("transport must not use a proxy from the environment")
	}
}

func TestClient_RequestTimeoutIsBounded(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { blockUntilDone(r, release) }))
	defer srv.Close()
	defer close(release)

	start := time.Now()
	err := newClient(srv.URL, 50*time.Millisecond).health(context.Background())
	var te *transportError
	if !errors.As(err, &te) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want transport timeout, got %v", err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("request not bounded: took %s", d)
	}
}

func TestClient_ResponseBodyLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeRaw(w, 200, `{"run_id":"`+strings.Repeat("x", maxResponseBytes)+`"}`)
	}))
	defer srv.Close()
	_, err := newClient(srv.URL, time.Second).getRun(context.Background(), "x")
	var pe *protocolError
	if !errors.As(err, &pe) || !strings.Contains(pe.msg, "exceeds") {
		t.Fatalf("want body-limit protocol error, got %v", err)
	}
}

func TestClient_ErrorEnvelopeAndNonJSONErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			writeRaw(w, 502, "<html>bad gateway</html>")
			return
		}
		writeErr(w, 409, "STAND_BUSY", "another run is currently using the stand")
	}))
	defer srv.Close()
	c := newClient(srv.URL, time.Second)

	_, _, err := c.createRun(context.Background(), "v", "k")
	var se *statusError
	if !errors.As(err, &se) || se.status != 409 || se.code != "STAND_BUSY" || se.correlationID != "corr_test" || se.message == "" {
		t.Fatalf("envelope not parsed: %#v", err)
	}
	err = c.health(context.Background())
	if !errors.As(err, &se) || se.status != 502 || se.code != "" || !strings.Contains(se.message, "bad gateway") {
		t.Fatalf("non-JSON error body not reported: %#v", err)
	}
}

func TestClient_MalformedSuccessBodies(t *testing.T) {
	cases := map[string]struct {
		path, body string
		status     int
		call       func(*client) error
	}{
		"trailing data after run": {"/api/runs/x", `{"run_id":"x"} junk`, 200, func(c *client) error { _, err := c.getRun(context.Background(), "x"); return err }},
		"run is not JSON":         {"/api/runs/x", `<html>`, 200, func(c *client) error { _, err := c.getRun(context.Background(), "x"); return err }},
		"202 without run_id":      {"/api/runs", `{}`, 202, func(c *client) error { _, _, err := c.createRun(context.Background(), "v", "k"); return err }},
		"200 replay not JSON":     {"/api/runs", `nope`, 200, func(c *client) error { _, _, err := c.createRun(context.Background(), "v", "k"); return err }},
		"version wrong schema":    {"/api/scenarios", `{"schema_version":2,"version_id":"v","scenario_id":"s"}`, 200, func(c *client) error { _, err := c.createVersion(context.Background(), []byte("{}")); return err }},
		"version without id":      {"/api/scenarios", `{"schema_version":1,"scenario_id":"s"}`, 200, func(c *client) error { _, err := c.createVersion(context.Background(), []byte("{}")); return err }},
		"unknown cancel status":   {"/api/runs/x/cancel", `{"status":"done"}`, 200, func(c *client) error { _, err := c.cancelRun(context.Background(), "x"); return err }},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != tc.path {
					t.Errorf("unexpected path %s", r.URL.Path)
				}
				writeRaw(w, tc.status, tc.body)
			}))
			defer srv.Close()
			var pe *protocolError
			if err := tc.call(newClient(srv.URL, time.Second)); !errors.As(err, &pe) {
				t.Fatalf("want protocol error, got %v", err)
			}
		})
	}
}

func TestClient_EscapesRunID(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.EscapedPath()
		writeErr(w, 404, "RUN_NOT_FOUND", "x")
	}))
	defer srv.Close()
	newClient(srv.URL+"/", time.Second).getRun(context.Background(), "a/b?c")
	if got != "/api/runs/a%2Fb%3Fc" {
		t.Fatalf("run id not escaped: %q", got)
	}
}
