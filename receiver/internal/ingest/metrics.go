package ingest

import "github.com/prometheus/client_golang/prometheus"

// Metric names follow contract 9 (contracts/telemetry.md).
type Metrics struct {
	accepted   *prometheus.CounterVec
	rejected   *prometheus.CounterVec
	sampled    *prometheus.CounterVec
	inflight   prometheus.Gauge
	AckLatency *prometheus.HistogramVec
	Requests   *prometheus.CounterVec
}

func NewMetrics(reg prometheus.Registerer) *Metrics {
	m := &Metrics{
		sampled: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "clew_receiver_spans_sampled_out_total",
			Help: "Spans omitted by the tenant's head sampling policy.",
		}, []string{"tenant_id"}),
		accepted: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "clew_receiver_spans_accepted_total",
			Help: "Spans acked to the client after Redpanda acked them.",
		}, []string{"tenant_id", "protocol"}),
		rejected: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "clew_receiver_spans_rejected_total",
			Help: "Spans turned away, by reason.",
		}, []string{"tenant_id", "reason"}),
		inflight: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "clew_receiver_inflight_bytes",
			Help: "Request bytes waiting on a Redpanda ack.",
		}),
		AckLatency: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "clew_receiver_ack_latency_seconds",
			Help:    "Time from request received to response sent.",
			Buckets: []float64{.001, .0025, .005, .01, .025, .05, .1, .25, .5, 1, 2.5},
		}, []string{"protocol"}),
		Requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "clew_receiver_requests_total",
			Help: "Export requests, by protocol and result code.",
		}, []string{"protocol", "code"}),
	}
	if reg != nil {
		reg.MustRegister(m.accepted, m.rejected, m.sampled, m.inflight, m.AckLatency, m.Requests)
	}
	return m
}

func (m *Metrics) reject(tenant, reason string, spans int) {
	if spans == 0 {
		spans = 1 // still count the event when we don't know the span count
	}
	m.rejected.WithLabelValues(tenant, reason).Add(float64(spans))
}
