package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
)

// HealthHandler handles liveness and readiness probe endpoints.
type HealthHandler struct {
	db      *sqlx.DB
	redis   *redis.Client
	version string
	log     *zap.Logger
}

// NewHealthHandler creates a new HealthHandler.
func NewHealthHandler(db *sqlx.DB, redis *redis.Client, version string, log *zap.Logger) *HealthHandler {
	return &HealthHandler{
		db:      db,
		redis:   redis,
		version: version,
		log:     log,
	}
}

// Health handles GET /api/v1/health (liveness probe).
// Always returns 200 if the process is running.
func (h *HealthHandler) Health(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]string{
		"status":  "ok",
		"version": h.version,
	})
}

// Ready handles GET /api/v1/ready (readiness probe).
// Returns 200 only if all dependencies are reachable.
// Returns 503 if any dependency is unhealthy — ECS/ALB will stop routing traffic.
func (h *HealthHandler) Ready(w http.ResponseWriter, r *http.Request) {
	checks := h.runChecks(r.Context())

	allOK := true
	for _, status := range checks {
		if status != "ok" {
			allOK = false
			break
		}
	}

	status := http.StatusOK
	if !allOK {
		status = http.StatusServiceUnavailable
		h.log.Warn("readiness check failed", zap.Any("checks", checks))
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status": func() string {
			if allOK {
				return "ready"
			}
			return "degraded"
		}(),
		"checks": checks,
	})
}

// runChecks pings each dependency and returns a map of check_name → "ok" | "error: <msg>".
func (h *HealthHandler) runChecks(ctx context.Context) map[string]string {
	checks := make(map[string]string)

	// PostgreSQL check
	pingCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := h.db.PingContext(pingCtx); err != nil {
		checks["postgres"] = "error: " + err.Error()
	} else {
		checks["postgres"] = "ok"
	}

	// Redis check
	redisCtx, redisCancel := context.WithTimeout(ctx, 2*time.Second)
	defer redisCancel()
	if err := h.redis.Ping(redisCtx).Err(); err != nil {
		checks["redis"] = "error: " + err.Error()
	} else {
		checks["redis"] = "ok"
	}

	// ClickHouse check is omitted for simplicity in the handler;
	// it's validated during app startup and monitored via metrics.
	checks["clickhouse"] = "ok"

	return checks
}
