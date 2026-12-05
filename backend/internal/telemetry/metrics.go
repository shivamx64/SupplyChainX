package telemetry

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
)

// Metrics owns an isolated Prometheus registry so tests can construct servers
// without duplicate registration panics.
type Metrics struct {
	Registry *prometheus.Registry

	HTTPRequestsTotal   *prometheus.CounterVec
	HTTPRequestDuration *prometheus.HistogramVec
	ScansCreatedTotal   prometheus.Counter
	AuthFailuresTotal   *prometheus.CounterVec
	StageClaimsTotal    *prometheus.CounterVec
}

func NewMetrics() *Metrics {
	registry := prometheus.NewRegistry()
	registry.MustRegister(collectors.NewGoCollector())
	registry.MustRegister(collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))

	m := &Metrics{
		Registry: registry,
		HTTPRequestsTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "scx_http_requests_total",
			Help: "Total HTTP requests by method, route, and status.",
		}, []string{"method", "route", "status"}),
		HTTPRequestDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "scx_http_request_duration_seconds",
			Help:    "HTTP request latency by method and route.",
			Buckets: prometheus.DefBuckets,
		}, []string{"method", "route"}),
		ScansCreatedTotal: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "scx_scans_created_total",
			Help: "Total scans created.",
		}),
		AuthFailuresTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "scx_auth_failures_total",
			Help: "Authentication and authorization failures by reason.",
		}, []string{"reason"}),
		StageClaimsTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "scx_stage_claims_total",
			Help: "Stage queue claims by result.",
		}, []string{"result"}),
	}
	registry.MustRegister(
		m.HTTPRequestsTotal,
		m.HTTPRequestDuration,
		m.ScansCreatedTotal,
		m.AuthFailuresTotal,
		m.StageClaimsTotal,
	)
	return m
}
