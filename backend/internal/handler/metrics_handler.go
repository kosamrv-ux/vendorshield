package handler

import (
	"net/http"

	"github.com/kosamrv-ux/vendorshield/internal/middleware"
)

// MetricsHandler exposes the /metrics endpoint in Prometheus text format.
type MetricsHandler struct{}

// NewMetricsHandler creates a new MetricsHandler.
func NewMetricsHandler() *MetricsHandler {
	return &MetricsHandler{}
}

// ServeMetrics handles GET /metrics
// Returns metrics in Prometheus text exposition format.
// In production, this endpoint is typically protected by network policy
// (not exposed to the public internet) rather than by authentication.
func (h *MetricsHandler) ServeMetrics(w http.ResponseWriter, r *http.Request) {
	text := middleware.GlobalMetrics().PrometheusText()
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(text))
}
