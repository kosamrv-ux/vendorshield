// Package middleware — MiddlewareChain builds the ordered middleware stack
// for the VendorShield API. Centralizing middleware assembly here allows
// the same chain to be used in tests and in the main server.
package middleware

import (
	"net/http"
	"time"

	chimiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
)

// ChainConfig holds all configuration needed to build the middleware stack.
type ChainConfig struct {
	Environment    string
	AllowedOrigins []string
	JWTSecret      string
	RedisClient    *redis.Client
	RateLimitCfg   map[string]RateLimitTier
	TimeoutCfg     TimeoutConfig
	AuditLog       *AuditLogger
	AppLog         *zap.Logger
}

// GlobalMiddleware returns the ordered slice of middleware applied to every
// route before authentication. These are Chi "use" middlewares — not per-route.
func GlobalMiddleware(cfg ChainConfig) []func(http.Handler) http.Handler {
	secHeadersCfg := DefaultSecurityHeadersConfig(cfg.Environment, cfg.AllowedOrigins)
	corsCfg := NewCORSConfig(cfg.Environment)
	rateLimiter := NewTieredRateLimiter(cfg.RedisClient, cfg.RateLimitCfg, cfg.AppLog)

	return []func(http.Handler) http.Handler{
		// 1. Request ID — must be first
		RequestID(),

		// 2. Response sanitization (production only)
		SanitizeErrorResponse(cfg.Environment, cfg.AppLog),

		// 3. Security headers
		SecurityHeaders(secHeadersCfg),

		// 4. CORS — must precede auth for OPTIONS preflight
		CORS(corsCfg),

		// 5. Timeout
		Timeout(cfg.TimeoutCfg),

		// 6. Request logger (chi built-in with request ID)
		chimiddleware.RequestLogger(&chimiddleware.DefaultLogFormatter{
			Logger:  nil, // replaced by zap in production
			NoColor: true,
		}),

		// 7. Unauthenticated rate limit (IP-based, before auth)
		rateLimiter.Middleware(),

		// 8. Recoverer — panic recovery after rate limit to avoid 500 leaking
		chimiddleware.Recoverer,
	}
}

// AuthenticatedMiddleware returns middleware applied to routes requiring auth.
// Applied as a sub-router group after the global middleware.
func AuthenticatedMiddleware(cfg ChainConfig) []func(http.Handler) http.Handler {
	rateLimiter := NewTieredRateLimiter(cfg.RedisClient, cfg.RateLimitCfg, cfg.AppLog)

	return []func(http.Handler) http.Handler{
		// 9. JWT authentication
		Auth(cfg.JWTSecret, cfg.AppLog),

		// 10. Re-check rate limit with user identity (authenticated tier)
		rateLimiter.Middleware(),

		// 11. Audit logging for mutating operations
		AuditHTTP(cfg.AuditLog),
	}
}

// AdminMiddleware returns middleware applied to admin-only routes.
// Must be applied after AuthenticatedMiddleware.
func AdminMiddleware() []func(http.Handler) http.Handler {
	return []func(http.Handler) http.Handler{
		RequireRole("admin"),
	}
}

// AnalystMiddleware returns middleware applied to routes requiring analyst role.
func AnalystMiddleware() []func(http.Handler) http.Handler {
	return []func(http.Handler) http.Handler{
		RequireRole("analyst"),
	}
}

// HealthCheckMiddleware returns minimal middleware for /health and /ready.
// These endpoints bypass auth and audit logging — they need to respond
// even when the auth subsystem is degraded.
func HealthCheckMiddleware(log *zap.Logger) []func(http.Handler) http.Handler {
	return []func(http.Handler) http.Handler{
		Timeout(TimeoutConfig{
			Default: 2 * time.Second,
		}),
	}
}
