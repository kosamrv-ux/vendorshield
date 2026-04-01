// Package middleware — per-endpoint timeout enforcement.
// Without explicit timeouts, slow ClickHouse or PostgreSQL queries can hold
// goroutines indefinitely, eventually exhausting the ECS task's file descriptor
// limit under load. This middleware enforces a configurable timeout per request.
package middleware

import (
	"context"
	"fmt"
	"net/http"
	"time"

	chimiddleware "github.com/go-chi/chi/v5/middleware"
)

// TimeoutConfig maps endpoint path prefixes to timeout durations.
// More specific prefixes take precedence over shorter ones.
// The wildcard key "" applies to all unmatched paths.
type TimeoutConfig struct {
	// PathTimeouts maps path prefixes to timeouts.
	// Keys are matched longest-prefix-first.
	PathTimeouts map[string]time.Duration

	// Default is the timeout applied if no path prefix matches.
	Default time.Duration
}

// DefaultTimeoutConfig returns per-endpoint timeouts tuned to VendorShield's
// observed query latencies with a generous safety margin.
func DefaultTimeoutConfig() TimeoutConfig {
	return TimeoutConfig{
		PathTimeouts: map[string]time.Duration{
			// Score history queries scan ClickHouse time-series — allow longer.
			"/api/v1/vendors/{id}/history": 15 * time.Second,

			// Export endpoint generates a full CSV — needs extra time.
			"/api/v1/export": 60 * time.Second,

			// Ingest endpoint processes crawler payloads and enqueues jobs.
			"/api/v1/ingest": 10 * time.Second,

			// Standard CRUD endpoints are fast with indexes and cache.
			"/api/v1/vendors": 5 * time.Second,
			"/api/v1/alerts":  5 * time.Second,

			// Auth endpoints must be fast.
			"/api/v1/auth": 3 * time.Second,

			// Health and readiness must respond very quickly.
			"/health": 1 * time.Second,
			"/ready":  2 * time.Second,
		},
		Default: 10 * time.Second,
	}
}

// Timeout returns middleware that cancels the request context after the
// configured duration for the matched path prefix.
//
// On timeout, the request context is cancelled and a 503 Service Unavailable
// is written with a Retry-After header of 1 second (suggesting the client retry).
func Timeout(cfg TimeoutConfig) func(next http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			timeout := cfg.matchTimeout(r.URL.Path)

			ctx, cancel := context.WithTimeout(r.Context(), timeout)
			defer cancel()

			done := make(chan struct{})
			ww := chimiddleware.NewWrapResponseWriter(w, r.ProtoMajor)

			go func() {
				next.ServeHTTP(ww, r.WithContext(ctx))
				close(done)
			}()

			select {
			case <-done:
				// Request completed normally.
			case <-ctx.Done():
				if ctx.Err() == context.DeadlineExceeded {
					// If the handler already started writing, we cannot change status.
					if ww.Status() == 0 {
						w.Header().Set("Retry-After", "1")
						w.Header().Set("Content-Type", "application/json")
						w.WriteHeader(http.StatusServiceUnavailable)
						_, _ = fmt.Fprintf(w, `{"error":{"code":"TIMEOUT","message":"request timeout after %s"}}`, timeout)
					}
				}
			}
		})
	}
}

// matchTimeout finds the longest matching prefix in PathTimeouts.
func (cfg TimeoutConfig) matchTimeout(path string) time.Duration {
	best := ""
	for prefix := range cfg.PathTimeouts {
		if len(prefix) > len(best) && len(path) >= len(prefix) && path[:len(prefix)] == prefix {
			best = prefix
		}
	}
	if best != "" {
		return cfg.PathTimeouts[best]
	}
	return cfg.Default
}
