package controller

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"time"

	"reproservice/internal/controller/store"
	"reproservice/internal/httpx"
	"reproservice/internal/platform/metrics"
)

// Operational endpoints, outside the versioned REST API (docs/07-architecture.md,
// "Operations"):
//
//	GET /healthz  liveness: the process serves HTTP. Never touches a dependency, so a
//	              slow database cannot make an orchestrator restart a working process.
//	GET /readyz   readiness: the metadata database, the test-app database and the
//	              proxy's control API all answer. 503 names what does not.
//	GET /metrics  Prometheus text format.

// readinessTimeout bounds each dependency check of /readyz.
const readinessTimeout = 2 * time.Second

// readiness answers 200 when every check passes, 503 otherwise, with each check's
// result so the failing dependency is named.
func readiness(checks map[string]func(context.Context) error) http.Handler {
	names := make([]string, 0, len(checks))
	for n := range checks {
		names = append(names, n)
	}
	sort.Strings(names)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		results := make(map[string]string, len(names))
		ready := true
		for _, n := range names {
			ctx, cancel := context.WithTimeout(r.Context(), readinessTimeout)
			err := checks[n](ctx)
			cancel()
			if err != nil {
				results[n] = err.Error()
				ready = false
			} else {
				results[n] = "ok"
			}
		}
		status, word := 200, "ready"
		if !ready {
			status, word = 503, "not_ready"
		}
		httpx.WriteJSON(w, status, map[string]any{"status": word, "checks": results})
	})
}

// apiMetrics instruments the REST API per route pattern (not per path: run IDs would
// make the series unbounded).
type apiMetrics struct {
	requests *metrics.CounterVec
	seconds  *metrics.HistogramVec
}

func newAPIMetrics(reg *metrics.Registry) *apiMetrics {
	return &apiMetrics{
		requests: reg.Counter("reproservice_api_requests_total", "REST API requests by route pattern and status code.", "route", "code"),
		seconds: reg.Histogram("reproservice_api_request_seconds", "REST API request duration by route pattern.",
			[]float64{0.005, 0.025, 0.1, 0.5, 2.5, 10, 60}, "route"),
	}
}

func (m *apiMetrics) wrap(pattern string, h http.Handler) http.Handler {
	if m == nil {
		return h
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: 200}
		h.ServeHTTP(sw, r)
		m.requests.Inc(pattern, strconv.Itoa(sw.status))
		m.seconds.Observe(time.Since(start).Seconds(), pattern)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
	wrote  bool
}

func (s *statusWriter) WriteHeader(code int) {
	if !s.wrote {
		s.status, s.wrote = code, true
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusWriter) Write(b []byte) (int, error) {
	s.wrote = true
	return s.ResponseWriter.Write(b)
}

// stateCounter is what the store gives the run and reduction gauges.
type stateCounter interface {
	CountRuns(ctx context.Context) ([]store.StateCount, error)
	CountReductions(ctx context.Context) ([]store.StateCount, error)
}

// registerStoreGauges exposes the stored runs and reductions as gauges computed at
// scrape time: the database is the record, so the numbers survive restarts and cannot
// drift from it.
func registerStoreGauges(reg *metrics.Registry, st stateCounter) {
	reg.GaugeFunc("reproservice_runs", "Runs an engineer started, by state and outcome (candidate runs of reductions excluded).",
		[]string{"state", "outcome"}, func(ctx context.Context) ([]metrics.Sample, error) {
			cs, err := st.CountRuns(ctx)
			if err != nil {
				return nil, err
			}
			out := make([]metrics.Sample, 0, len(cs))
			for _, c := range cs {
				out = append(out, metrics.Sample{Values: []string{c.State, c.Outcome}, Value: float64(c.N)})
			}
			return out, nil
		})
	reg.GaugeFunc("reproservice_reductions", "Reductions by state.",
		[]string{"state"}, func(ctx context.Context) ([]metrics.Sample, error) {
			cs, err := st.CountReductions(ctx)
			if err != nil {
				return nil, err
			}
			out := make([]metrics.Sample, 0, len(cs))
			for _, c := range cs {
				out = append(out, metrics.Sample{Values: []string{c.State}, Value: float64(c.N)})
			}
			return out, nil
		})
}
