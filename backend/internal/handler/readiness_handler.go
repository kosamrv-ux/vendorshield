package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"runtime"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"github.com/jmoiron/sqlx"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
)

// ReadinessHandler provides fine-grained dependency health reporting.
// Replaces the simple HealthHandler.Ready with per-dependency latency data.
type ReadinessHandler struct {
	db        *sqlx.DB
	redis     *redis.Client
	clickhouse driver.Conn
	version   string
	startTime time.Time
	log       *zap.Logger
}

// NewReadinessHandler creates a new ReadinessHandler.
func NewReadinessHandler(
	db *sqlx.DB,
	redisClient *redis.Client,
	ch driver.Conn,
	version string,
	log *zap.Logger,
) *ReadinessHandler {
	return &ReadinessHandler{
		db:         db,
		redis:      redisClient,
		clickhouse: ch,
		version:    version,
		startTime:  time.Now().UTC(),
		log:        log,
	}
}

// DependencyStatus holds the result of a single dependency check.
type DependencyStatus struct {
	Status    string  `json:"status"`           // "ok" | "degraded" | "down"
	LatencyMs float64 `json:"latency_ms"`
	Error     *string `json:"error,omitempty"`
}

// DetailedReadinessResponse is the response body for GET /api/v1/ready.
type DetailedReadinessResponse struct {
	Status       string                      `json:"status"`
	Version      string                      `json:"version"`
	UptimeSeconds float64                   `json:"uptime_seconds"`
	GoVersion    string                      `json:"go_version"`
	NumGoroutine int                         `json:"goroutines"`
	Checks       map[string]DependencyStatus `json:"checks"`
}

// DetailedReady handles GET /api/v1/ready with per-dependency latency.
func (h *ReadinessHandler) DetailedReady(w http.ResponseWriter, r *http.Request) {
	checks := map[string]DependencyStatus{
		"postgres":   h.checkPostgres(r.Context()),
		"redis":      h.checkRedis(r.Context()),
		"clickhouse": h.checkClickHouse(r.Context()),
	}

	overallOK := true
	for _, c := range checks {
		if c.Status != "ok" {
			overallOK = false
			break
		}
	}

	status := "ready"
	httpStatus := http.StatusOK
	if !overallOK {
		status = "degraded"
		httpStatus = http.StatusServiceUnavailable
		h.log.Warn("readiness check degraded", zap.Any("checks", checks))
	}

	resp := DetailedReadinessResponse{
		Status:        status,
		Version:       h.version,
		UptimeSeconds: time.Since(h.startTime).Seconds(),
		GoVersion:     runtime.Version(),
		NumGoroutine:  runtime.NumGoroutine(),
		Checks:        checks,
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(httpStatus)
	_ = json.NewEncoder(w).Encode(resp)
}

func (h *ReadinessHandler) checkPostgres(ctx context.Context) DependencyStatus {
	start := time.Now()
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	if err := h.db.PingContext(ctx); err != nil {
		errStr := err.Error()
		return DependencyStatus{Status: "down", LatencyMs: ms(start), Error: &errStr}
	}
	return DependencyStatus{Status: "ok", LatencyMs: ms(start)}
}

func (h *ReadinessHandler) checkRedis(ctx context.Context) DependencyStatus {
	start := time.Now()
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	if err := h.redis.Ping(ctx).Err(); err != nil {
		errStr := err.Error()
		return DependencyStatus{Status: "down", LatencyMs: ms(start), Error: &errStr}
	}
	return DependencyStatus{Status: "ok", LatencyMs: ms(start)}
}

func (h *ReadinessHandler) checkClickHouse(ctx context.Context) DependencyStatus {
	if h.clickhouse == nil {
		// ClickHouse is optional in some environments
		return DependencyStatus{Status: "ok", LatencyMs: 0}
	}
	start := time.Now()
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	if err := h.clickhouse.Ping(ctx); err != nil {
		errStr := err.Error()
		return DependencyStatus{Status: "degraded", LatencyMs: ms(start), Error: &errStr}
	}
	return DependencyStatus{Status: "ok", LatencyMs: ms(start)}
}

func ms(start time.Time) float64 {
	return float64(time.Since(start).Microseconds()) / 1000.0
}
