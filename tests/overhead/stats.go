package main

import (
	"sort"
	"time"
)

// sample is one request's latency, or a failed request.
type sample struct {
	d   time.Duration
	err bool
}

// Summary describes the latencies of one path (direct or through the proxy).
type Summary struct {
	N      int     `json:"n"`
	P50Ms  float64 `json:"p50_ms"`
	P95Ms  float64 `json:"p95_ms"`
	P99Ms  float64 `json:"p99_ms"`
	Errors int     `json:"errors"`
}

// percentile returns the nearest-rank p-th percentile of an ascending slice; 0 when
// the slice is empty.
func percentile(sorted []time.Duration, p float64) time.Duration {
	if len(sorted) == 0 {
		return 0
	}
	rank := int(p/100*float64(len(sorted)) + 0.999999999)
	if rank < 1 {
		rank = 1
	}
	if rank > len(sorted) {
		rank = len(sorted)
	}
	return sorted[rank-1]
}

func summarize(samples []sample) Summary {
	var ok []time.Duration
	s := Summary{}
	for _, x := range samples {
		if x.err {
			s.Errors++
			continue
		}
		ok = append(ok, x.d)
	}
	sort.Slice(ok, func(i, j int) bool { return ok[i] < ok[j] })
	ms := func(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }
	s.N = len(ok)
	s.P50Ms = ms(percentile(ok, 50))
	s.P95Ms = ms(percentile(ok, 95))
	s.P99Ms = ms(percentile(ok, 99))
	return s
}
