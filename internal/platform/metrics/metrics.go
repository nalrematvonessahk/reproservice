// Package metrics exposes counters, histograms and scrape-time gauges in the Prometheus
// text format (version 0.0.4), using only the standard library. It is deliberately
// small: the platform needs a handful of series, not a client library.
//
// Label values are escaped as the format requires; label names and metric names are
// fixed by the code that registers them and are validated at registration.
package metrics

import (
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var nameRE = regexp.MustCompile(`^[a-zA-Z_:][a-zA-Z0-9_:]*$`)

// Registry holds metric families and writes them in registration order.
type Registry struct {
	mu       sync.Mutex
	families []family
	names    map[string]bool
}

func NewRegistry() *Registry { return &Registry{names: map[string]bool{}} }

type family interface {
	write(ctx context.Context, w io.Writer) error
}

func (r *Registry) register(name string, labels []string, f family) {
	if !nameRE.MatchString(name) {
		panic("metrics: invalid metric name " + strconv.Quote(name))
	}
	for _, l := range labels {
		if !nameRE.MatchString(l) || strings.HasPrefix(l, "__") || l == "le" {
			panic("metrics: invalid label name " + strconv.Quote(l))
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.names[name] {
		panic("metrics: duplicate metric " + strconv.Quote(name))
	}
	r.names[name] = true
	r.families = append(r.families, f)
}

// Write renders every family. A scrape-time gauge whose collector fails is left out,
// and the first such error is returned after the rest has been written.
func (r *Registry) Write(ctx context.Context, w io.Writer) error {
	r.mu.Lock()
	fs := append([]family(nil), r.families...)
	r.mu.Unlock()
	var first error
	for _, f := range fs {
		if err := f.write(ctx, w); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// Handler serves GET /metrics. A failing collector does not fail the scrape: its
// series are missing and the error is reported in a comment at the end.
func (r *Registry) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		ctx, cancel := context.WithTimeout(req.Context(), 5*time.Second)
		defer cancel()
		if err := r.Write(ctx, w); err != nil {
			fmt.Fprintf(w, "# collector error: %s\n", strings.ReplaceAll(err.Error(), "\n", " "))
		}
	})
}

// series is one labelled time series of a family.
type series struct {
	values []string
	key    string
}

func newSeries(labels, values []string) series {
	if len(values) != len(labels) {
		panic(fmt.Sprintf("metrics: %d label values for %d labels", len(values), len(labels)))
	}
	return series{values: append([]string(nil), values...), key: strings.Join(values, "\xff")}
}

func labelString(labels, values []string, extra ...string) string {
	var parts []string
	for i, l := range labels {
		parts = append(parts, l+`="`+escape(values[i])+`"`)
	}
	for i := 0; i+1 < len(extra); i += 2 {
		parts = append(parts, extra[i]+`="`+escape(extra[i+1])+`"`)
	}
	if len(parts) == 0 {
		return ""
	}
	return "{" + strings.Join(parts, ",") + "}"
}

var escaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)

func escape(s string) string { return escaper.Replace(s) }

func formatFloat(v float64) string {
	switch {
	case math.IsInf(v, 1):
		return "+Inf"
	case math.IsInf(v, -1):
		return "-Inf"
	case math.IsNaN(v):
		return "NaN"
	}
	return strconv.FormatFloat(v, 'g', -1, 64)
}

func header(w io.Writer, name, help, typ string) {
	fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s %s\n", name, strings.ReplaceAll(help, "\n", " "), name, typ)
}

// CounterVec is a monotonically increasing counter per label combination.
type CounterVec struct {
	name, help string
	labels     []string
	mu         sync.Mutex
	vals       map[string]float64
	order      map[string]series
}

// Counter registers a counter with the given label names.
func (r *Registry) Counter(name, help string, labels ...string) *CounterVec {
	c := &CounterVec{name: name, help: help, labels: labels, vals: map[string]float64{}, order: map[string]series{}}
	r.register(name, labels, c)
	return c
}

// Inc adds 1 for the label values, given in registration order.
func (c *CounterVec) Inc(values ...string) { c.Add(1, values...) }

// Add adds v (which must not be negative) for the label values.
func (c *CounterVec) Add(v float64, values ...string) {
	if v < 0 {
		panic("metrics: counter decreased")
	}
	s := newSeries(c.labels, values)
	c.mu.Lock()
	c.vals[s.key] += v
	c.order[s.key] = s
	c.mu.Unlock()
}

// Value returns the current value for the label values (for tests).
func (c *CounterVec) Value(values ...string) float64 {
	s := newSeries(c.labels, values)
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.vals[s.key]
}

func (c *CounterVec) write(_ context.Context, w io.Writer) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	header(w, c.name, c.help, "counter")
	for _, k := range sortedKeys(c.order) {
		fmt.Fprintf(w, "%s%s %s\n", c.name, labelString(c.labels, c.order[k].values), formatFloat(c.vals[k]))
	}
	return nil
}

// HistogramVec counts observations into fixed upper-bound buckets per label combination.
type HistogramVec struct {
	name, help string
	labels     []string
	buckets    []float64
	mu         sync.Mutex
	data       map[string]*histData
	order      map[string]series
}

type histData struct {
	counts []uint64 // per bucket, not cumulative
	count  uint64
	sum    float64
}

// Histogram registers a histogram; buckets are upper bounds in increasing order (the
// +Inf bucket is implied).
func (r *Registry) Histogram(name, help string, buckets []float64, labels ...string) *HistogramVec {
	if !sort.Float64sAreSorted(buckets) || len(buckets) == 0 {
		panic("metrics: histogram buckets must be non-empty and increasing")
	}
	h := &HistogramVec{name: name, help: help, labels: labels, buckets: append([]float64(nil), buckets...),
		data: map[string]*histData{}, order: map[string]series{}}
	r.register(name, labels, h)
	return h
}

// Observe records v for the label values.
func (h *HistogramVec) Observe(v float64, values ...string) {
	s := newSeries(h.labels, values)
	h.mu.Lock()
	defer h.mu.Unlock()
	d := h.data[s.key]
	if d == nil {
		d = &histData{counts: make([]uint64, len(h.buckets))}
		h.data[s.key] = d
		h.order[s.key] = s
	}
	for i, ub := range h.buckets {
		if v <= ub {
			d.counts[i]++
			break
		}
	}
	d.count++
	d.sum += v
}

// Count returns how many observations were recorded for the label values (for tests).
func (h *HistogramVec) Count(values ...string) uint64 {
	s := newSeries(h.labels, values)
	h.mu.Lock()
	defer h.mu.Unlock()
	if d := h.data[s.key]; d != nil {
		return d.count
	}
	return 0
}

func (h *HistogramVec) write(_ context.Context, w io.Writer) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	header(w, h.name, h.help, "histogram")
	for _, k := range sortedKeys(h.order) {
		d, vals := h.data[k], h.order[k].values
		var cum uint64
		for i, ub := range h.buckets {
			cum += d.counts[i]
			fmt.Fprintf(w, "%s_bucket%s %d\n", h.name, labelString(h.labels, vals, "le", formatFloat(ub)), cum)
		}
		fmt.Fprintf(w, "%s_bucket%s %d\n", h.name, labelString(h.labels, vals, "le", "+Inf"), d.count)
		fmt.Fprintf(w, "%s_sum%s %s\n", h.name, labelString(h.labels, vals), formatFloat(d.sum))
		fmt.Fprintf(w, "%s_count%s %d\n", h.name, labelString(h.labels, vals), d.count)
	}
	return nil
}

// Sample is one value of a scrape-time gauge.
type Sample struct {
	Values []string
	Value  float64
}

type gaugeFunc struct {
	name, help string
	labels     []string
	collect    func(context.Context) ([]Sample, error)
}

// GaugeFunc registers a gauge whose samples are computed at every scrape, for values
// that already live elsewhere (for example counts in a database) and would only drift
// if copied into a counter.
func (r *Registry) GaugeFunc(name, help string, labels []string, collect func(context.Context) ([]Sample, error)) {
	r.register(name, labels, &gaugeFunc{name: name, help: help, labels: labels, collect: collect})
}

func (g *gaugeFunc) write(ctx context.Context, w io.Writer) error {
	samples, err := g.collect(ctx)
	if err != nil {
		return fmt.Errorf("%s: %w", g.name, err)
	}
	header(w, g.name, g.help, "gauge")
	sort.Slice(samples, func(i, j int) bool {
		return strings.Join(samples[i].Values, "\xff") < strings.Join(samples[j].Values, "\xff")
	})
	for _, s := range samples {
		if len(s.Values) != len(g.labels) {
			return fmt.Errorf("%s: %d label values for %d labels", g.name, len(s.Values), len(g.labels))
		}
		fmt.Fprintf(w, "%s%s %s\n", g.name, labelString(g.labels, s.Values), formatFloat(s.Value))
	}
	return nil
}

func sortedKeys(m map[string]series) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
