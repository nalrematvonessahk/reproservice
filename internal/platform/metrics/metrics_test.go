package metrics

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func render(t *testing.T, r *Registry) (string, error) {
	t.Helper()
	var b strings.Builder
	err := r.Write(context.Background(), &b)
	return b.String(), err
}

func TestRegistry_TextFormat(t *testing.T) {
	r := NewRegistry()
	c := r.Counter("demo_requests_total", "Requests.", "route", "code")
	c.Inc("/a", "200")
	c.Inc("/a", "200")
	c.Add(3, `/b"x\`, "500")
	h := r.Histogram("demo_seconds", "Latency.", []float64{0.1, 1}, "route")
	h.Observe(0.05, "/a")
	h.Observe(0.5, "/a")
	h.Observe(7, "/a")
	r.GaugeFunc("demo_runs", "Runs.", []string{"state"}, func(context.Context) ([]Sample, error) {
		return []Sample{{Values: []string{"RUNNING"}, Value: 1}, {Values: []string{"COMPLETED"}, Value: 4}}, nil
	})

	got, err := render(t, r)
	if err != nil {
		t.Fatal(err)
	}
	want := `# HELP demo_requests_total Requests.
# TYPE demo_requests_total counter
demo_requests_total{route="/a",code="200"} 2
demo_requests_total{route="/b\"x\\",code="500"} 3
# HELP demo_seconds Latency.
# TYPE demo_seconds histogram
demo_seconds_bucket{route="/a",le="0.1"} 1
demo_seconds_bucket{route="/a",le="1"} 2
demo_seconds_bucket{route="/a",le="+Inf"} 3
demo_seconds_sum{route="/a"} 7.55
demo_seconds_count{route="/a"} 3
# HELP demo_runs Runs.
# TYPE demo_runs gauge
demo_runs{state="COMPLETED"} 4
demo_runs{state="RUNNING"} 1
`
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestRegistry_FailingCollectorLeavesTheRest(t *testing.T) {
	r := NewRegistry()
	r.GaugeFunc("demo_broken", "Broken.", nil, func(context.Context) ([]Sample, error) { return nil, errors.New("db down") })
	r.Counter("demo_total", "Total.").Inc()
	got, err := render(t, r)
	if err == nil || !strings.Contains(err.Error(), "db down") {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(got, "demo_broken") || !strings.Contains(got, "demo_total 1") {
		t.Fatalf("output:\n%s", got)
	}

	rec := httptest.NewRecorder()
	r.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "# collector error: demo_broken: db down") {
		t.Fatalf("handler: %d\n%s", rec.Code, rec.Body)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain; version=0.0.4") {
		t.Fatalf("content type %q", ct)
	}
}

func TestRegistry_RejectsBadRegistrations(t *testing.T) {
	for name, f := range map[string]func(r *Registry){
		"bad metric name": func(r *Registry) { r.Counter("1bad", "") },
		"bad label":       func(r *Registry) { r.Counter("ok", "", "le") },
		"duplicate":       func(r *Registry) { r.Counter("dup", ""); r.Counter("dup", "") },
		"wrong arity":     func(r *Registry) { r.Counter("arity", "", "a").Inc("x", "y") },
		"buckets":         func(r *Registry) { r.Histogram("h", "", []float64{1, 0.5}) },
		"negative add":    func(r *Registry) { r.Counter("neg", "").Add(-1) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("no panic")
				}
			}()
			f(NewRegistry())
		})
	}
}

func TestCounter_ConcurrentIncrements(t *testing.T) {
	c := NewRegistry().Counter("demo_total", "", "k")
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				c.Inc("x")
			}
		}()
	}
	wg.Wait()
	if v := c.Value("x"); v != 5000 {
		t.Fatalf("value = %v, want 5000", v)
	}
}
