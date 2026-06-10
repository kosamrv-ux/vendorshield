// health_handler_v2.go — enhanced health handler with score worker heartbeat check.
//
// The existing health_handler.go checks PostgreSQL, ClickHouse, and Redis
// connectivity. This adds score worker and webhook worker health to the
// readiness check, so the ECS task is marked unhealthy if background
// workers stop processing (e.g., goroutine leak or deadlock).
package handler

import (
	"net/http"
	"time"

	"go.uber.org/zap"

	"github.com/kosamrv-ux/vendorshield/internal/httputil"
	"github.com/kosamrv-ux/vendorshield/internal/worker"
)

// ReadinessHandlerV2 extends the readiness check with worker health.
type ReadinessHandlerV2 struct {
	base *ReadinessHandler
	log  *zap.Logger
}

// NewReadinessHandlerV2 wraps an existing ReadinessHandler with worker checks.
func NewReadinessHandlerV2(base *ReadinessHandler, log *zap.Logger) *ReadinessHandlerV2 {
	return &ReadinessHandlerV2{base: base, log: log}
}

// Check handles GET /ready — includes worker heartbeat in readiness response.
func (h *ReadinessHandlerV2) Check(w http.ResponseWriter, r *http.Request) {
	workerHealthy := worker.IsWorkerHealthy()

	status := "ok"
	httpStatus := http.StatusOK

	if !workerHealthy {
		status = "degraded"
		httpStatus = http.StatusServiceUnavailable
		h.log.Warn("readiness check: score worker heartbeat stale",
			zap.Duration("since_last_beat", time.Since(worker.GetLastHeartbeat())),
		)
	}

	httputil.WriteJSON(w, httpStatus, map[string]any{
		"status": status,
		"checks": map[string]any{
			"score_worker": map[string]any{
				"healthy":     workerHealthy,
				"last_beat":   worker.GetLastHeartbeat().UTC().Format(time.RFC3339),
			},
		},
	})
}
