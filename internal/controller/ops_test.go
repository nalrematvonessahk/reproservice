package controller

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"reproservice/internal/controller/store"
	"reproservice/internal/platform/metrics"
)

func TestReadiness_NamesTheFailingDependency(t *testing.T) {
	ok := func(context.Context) error { return nil }
	down := func(context.Context) error { return errors.New("connection refused") }

	for _, tc := range []struct {
		name       string
		checks     map[string]func(context.Context) error
		wantStatus int
		wantChecks map[string]string
	}{
		{"all up", map[string]func(context.Context) error{"metadata_db": ok, "proxy": ok}, 200,
			map[string]string{"metadata_db": "ok", "proxy": "ok"}},
		{"proxy down", map[string]func(context.Context) error{"metadata_db": ok, "proxy": down}, 503,
			map[string]string{"metadata_db": "ok", "proxy": "connection refused"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			readiness(tc.checks).ServeHTTP(rec, httptest.NewRequest("GET", "/readyz", nil))
			var body struct {
				Status string            `json:"status"`
				Checks map[string]string `json:"checks"`
			}
			json.Unmarshal(rec.Body.Bytes(), &body)
			if rec.Code != tc.wantStatus || len(body.Checks) != len(tc.wantChecks) {
				t.Fatalf("%d %s", rec.Code, rec.Body)
			}
			for k, v := range tc.wantChecks {
				if body.Checks[k] != v {
					t.Fatalf("check %s = %q, want %q", k, body.Checks[k], v)
				}
			}
		})
	}
}

// Requests are counted per route pattern, never per concrete path (run IDs would make
// the number of series unbounded), with the status the handler wrote.
func TestAPIMetrics_CountsByRoutePattern(t *testing.T) {
	reg := metrics.NewRegistry()
	api := NewAPI(nil, nil, StandEnvironment{}, nil, nil)
	api.metrics = newAPIMetrics(reg)
	h := api.Routes()
	for _, path := range []string{"/api/runs?limit=0", "/api/runs?limit=999"} {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", path, nil))
	}
	if v := api.metrics.requests.Value("GET /api/runs", "400"); v != 2 {
		t.Fatalf("GET /api/runs 400 = %v, want 2", v)
	}
	if n := api.metrics.seconds.Count("GET /api/runs"); n != 2 {
		t.Fatalf("observations = %d, want 2", n)
	}
	var b strings.Builder
	reg.Write(context.Background(), &b)
	if strings.Contains(b.String(), "limit=") {
		t.Fatalf("a concrete URL leaked into a label:\n%s", b.String())
	}
}

type fakeCounts struct{}

func (fakeCounts) CountRuns(context.Context) ([]store.StateCount, error) {
	return []store.StateCount{{State: "COMPLETED", Outcome: "PASS", N: 3}, {State: "INFRA_ERROR", N: 1}}, nil
}

func (fakeCounts) CountReductions(context.Context) ([]store.StateCount, error) {
	return []store.StateCount{{State: "COMPLETED", N: 2}}, nil
}

func TestStoreGauges(t *testing.T) {
	reg := metrics.NewRegistry()
	registerStoreGauges(reg, fakeCounts{})
	rec := httptest.NewRecorder()
	reg.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	for _, want := range []string{
		`reproservice_runs{state="COMPLETED",outcome="PASS"} 3`,
		`reproservice_runs{state="INFRA_ERROR",outcome=""} 1`,
		`reproservice_reductions{state="COMPLETED"} 2`,
	} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("missing %q in:\n%s", want, rec.Body)
		}
	}
}
