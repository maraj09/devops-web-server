package main

import (
	"net/http"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// TelemetryVault holds an isolated Prometheus registry and HTTP collectors.
type TelemetryVault struct {
	registry    *prometheus.Registry
	reqTotal    *prometheus.CounterVec
	errTotal    *prometheus.CounterVec
	latencyHist *prometheus.HistogramVec
}

func setupTelemetry() *TelemetryVault {
	isolatedReg := prometheus.NewRegistry()

	reqTotal := prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "http_requests_total",
			Help: "Total number of HTTP requests",
		},
		[]string{"path", "method", "status"},
	)

	errTotal := prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "http_errors_total",
			Help: "Total number of HTTP error responses",
		},
		[]string{"path", "status"},
	)

	latencyHist := prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "http_request_duration_seconds",
			Help:    "HTTP request latency in seconds",
			Buckets: prometheus.DefBuckets,
		},
		[]string{"path", "method"},
	)

	isolatedReg.MustRegister(reqTotal, errTotal, latencyHist)

	return &TelemetryVault{
		registry:    isolatedReg,
		reqTotal:    reqTotal,
		errTotal:    errTotal,
		latencyHist: latencyHist,
	}
}

func (v *TelemetryVault) handler() http.Handler {
	return promhttp.HandlerFor(v.registry, promhttp.HandlerOpts{})
}
