package main

import (
	"testing"
	"time"
)

func TestPercentile_NearestRank(t *testing.T) {
	var d []time.Duration
	for i := 1; i <= 100; i++ {
		d = append(d, time.Duration(i)*time.Millisecond)
	}
	if got := percentile(d, 95); got != 95*time.Millisecond {
		t.Errorf("p95 = %v, want 95ms", got)
	}
	if got := percentile(d, 50); got != 50*time.Millisecond {
		t.Errorf("p50 = %v, want 50ms", got)
	}
	if got := percentile([]time.Duration{7 * time.Millisecond}, 99); got != 7*time.Millisecond {
		t.Errorf("single element p99 = %v, want 7ms", got)
	}
}

func TestPercentile_EmptyIsZero(t *testing.T) {
	if got := percentile(nil, 95); got != 0 {
		t.Errorf("empty p95 = %v, want 0", got)
	}
}

func TestSummarize_SortsAndCountsErrors(t *testing.T) {
	samples := []sample{{d: 3 * time.Millisecond}, {d: 1 * time.Millisecond}, {err: true}, {d: 2 * time.Millisecond}}
	s := summarize(samples)
	if s.N != 3 || s.Errors != 1 || s.P50Ms != 2 || s.P99Ms != 3 {
		t.Errorf("summary = %+v, want N 3, Errors 1, p50 2ms, p99 3ms", s)
	}
}
