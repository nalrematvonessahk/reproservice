package proxy

import (
	"time"

	"reproservice/internal/platform/metrics"
	"reproservice/internal/schema"
)

// proxyMetrics are the proxy's series on GET /metrics (data listener, inside the stand
// network only). Labels are bounded: targets come from the route table, phases and
// results from the schema, refusal codes from this package.
type proxyMetrics struct {
	events  *metrics.CounterVec
	refused *metrics.CounterVec
	seconds *metrics.HistogramVec
}

func newProxyMetrics(reg *metrics.Registry) *proxyMetrics {
	return &proxyMetrics{
		events: reg.Counter("reproservice_proxy_events_total",
			"Journal events emitted, by target, phase and result (forwarded, faulted, dropped, held).", "target", "phase", "result"),
		refused: reg.Counter("reproservice_proxy_refused_total",
			"Requests the proxy answered itself without forwarding, by reason code.", "code"),
		seconds: reg.Histogram("reproservice_proxy_request_seconds",
			"Time from receiving a request to answering it, by target and protocol; includes the upstream call and any injected delay.",
			[]float64{0.001, 0.005, 0.025, 0.1, 0.5, 2.5, 10}, "target", "protocol"),
	}
}

func (m *proxyMetrics) event(ev schema.Event) {
	if m != nil {
		m.events.Inc(ev.Target, string(ev.Phase), string(ev.Result))
	}
}

func (m *proxyMetrics) refuse(code string) {
	if m != nil {
		m.refused.Inc(code)
	}
}

func (m *proxyMetrics) observe(target string, isGRPC bool, start time.Time) {
	if m == nil {
		return
	}
	p := schema.ProtocolHTTP
	if isGRPC {
		p = schema.ProtocolGRPC
	}
	m.seconds.Observe(time.Since(start).Seconds(), target, string(p))
}
