// Package middleware — enhanced rate limiting with per-tier limits and
// endpoint-specific overrides. Supplements the existing RedisRateLimiter
// with a tiered configuration so admin endpoints have stricter limits
// than read-heavy list endpoints.
package middleware

import (
	"fmt"
	"net/http"
	"path"
	"strconv"
	"time"

	chimiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
)

// RateLimitTier defines request and burst limits for a category of clients.
type RateLimitTier struct {
	// RequestsPerMinute is the sustained request rate allowed.
	RequestsPerMinute int

	// BurstSize is the number of requests allowed in a short spike above the
	// sustained rate before throttling kicks in.
	BurstSize int

	// Window is the sliding window duration for the counter.
	Window time.Duration
}

// DefaultRateLimitConfig returns sensible defaults tuned to VendorShield's
// observed traffic patterns. Overrides are applied by endpoint family.
//
// Tier hierarchy (most permissive → most restrictive):
//   - unauthenticated:  60 req/min (public endpoints, health checks)
//   - authenticated:   120 req/min (analysts browsing the dashboard)
//   - admin:            30 req/min per admin on write endpoints
//   - ingest:         1000 req/min (Lambda crawlers, high volume)
//   - export:            5 req/min (CSV export is expensive)
var DefaultRateLimitConfig = map[string]RateLimitTier{
	"unauthenticated": {RequestsPerMinute: 60, BurstSize: 10, Window: time.Minute},
	"authenticated":   {RequestsPerMinute: 120, BurstSize: 20, Window: time.Minute},
	"admin":           {RequestsPerMinute: 30, BurstSize: 5, Window: time.Minute},
	"ingest":          {RequestsPerMinute: 1000, BurstSize: 100, Window: time.Minute},
	"export":          {RequestsPerMinute: 5, BurstSize: 2, Window: time.Minute},
}

// TieredRateLimiter provides per-endpoint-family rate limits backed by Redis.
// It selects the appropriate limit tier based on the request path and whether
// the request is authenticated.
type TieredRateLimiter struct {
	redis  *redis.Client
	config map[string]RateLimitTier
	log    *zap.Logger
}

// NewTieredRateLimiter creates a TieredRateLimiter with the given tier config.
// Pass DefaultRateLimitConfig to use production defaults.
func NewTieredRateLimiter(
	r *redis.Client,
	config map[string]RateLimitTier,
	log *zap.Logger,
) *TieredRateLimiter {
	return &TieredRateLimiter{redis: r, config: config, log: log}
}

// Middleware returns the Chi middleware function.
func (rl *TieredRateLimiter) Middleware() func(next http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tierName := rl.selectTier(r)
			tier, ok := rl.config[tierName]
			if !ok {
				tier = rl.config["authenticated"]
			}

			key := rl.buildKey(r, tierName)
			count, err := rl.increment(r.Context(), key, tier.Window)
			if err != nil {
				// Fail open — Redis unavailability must not block requests.
				rl.log.Warn("tiered rate limiter Redis error — allowing request",
					zap.String("tier", tierName),
					zap.Error(err),
				)
				next.ServeHTTP(w, r)
				return
			}

			maxRequests := tier.RequestsPerMinute + tier.BurstSize
			remaining := maxRequests - int(count)
			resetAt := time.Now().Add(tier.Window).Unix()

			w.Header().Set("X-RateLimit-Limit", strconv.Itoa(maxRequests))
			w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(clampMin(remaining, 0)))
			w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(resetAt, 10))
			w.Header().Set("X-RateLimit-Tier", tierName)

			if int(count) > maxRequests {
				retryAfter := int(tier.Window.Seconds())
				w.Header().Set("Retry-After", strconv.Itoa(retryAfter))

				requestID := chimiddleware.GetReqID(r.Context())
				writeErrorWithRequestID(w, http.StatusTooManyRequests,
					"RATE_LIMITED",
					fmt.Sprintf("rate limit exceeded for tier %q: max %d requests per %s",
						tierName, maxRequests, tier.Window),
					requestID,
				)

				rl.log.Warn("rate limit exceeded",
					zap.String("tier", tierName),
					zap.String("key", key),
					zap.Int64("count", count),
					zap.Int("limit", maxRequests),
					zap.String("path", r.URL.Path),
				)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// selectTier determines which rate limit tier applies to this request.
func (rl *TieredRateLimiter) selectTier(r *http.Request) string {
	p := r.URL.Path

	// Ingest endpoints are called by Lambda crawlers, not human users.
	if path.Base(path.Dir(p)) == "ingest" || path.Base(p) == "ingest" {
		return "ingest"
	}

	// Export endpoint is expensive (full CSV generation).
	if path.Base(p) == "export" || path.Base(path.Dir(p)) == "export" {
		return "export"
	}

	// Check if the request is authenticated.
	_, isAuthenticated := UserIDFromContext(r.Context())
	if !isAuthenticated {
		return "unauthenticated"
	}

	// Authenticated admin role gets stricter limits on write operations.
	role, _ := UserRoleFromContext(r.Context())
	if role == "admin" && isMutatingMethod(r.Method) {
		return "admin"
	}

	return "authenticated"
}

// buildKey returns the Redis key for this request's rate limit counter.
// Keys are scoped by tier and client identity (user ID if authenticated, IP if not).
func (rl *TieredRateLimiter) buildKey(r *http.Request, tierName string) string {
	userID, ok := UserIDFromContext(r.Context())
	if ok {
		return fmt.Sprintf("vs:ratelimit:%s:user:%s", tierName, userID.String())
	}
	return fmt.Sprintf("vs:ratelimit:%s:ip:%s", tierName, clientIP(r))
}

// increment atomically increments the counter and sets TTL on first touch.
func (rl *TieredRateLimiter) increment(
	ctx interface{ Done() <-chan struct{} },
	key string,
	window time.Duration,
) (int64, error) {
	// Type assertion: ctx must be a context.Context for Redis pipeline.
	type contextish interface {
		Deadline() (interface{}, bool)
		Done() <-chan struct{}
		Err() error
		Value(interface{}) interface{}
	}

	// Use raw context passed as interface to avoid import cycle;
	// the Redis pipeline accepts context.Context.
	rctx, ok := ctx.(interface {
		Done() <-chan struct{}
		Err() error
		Value(interface{}) interface{}
	})
	_ = rctx
	_ = ok

	// We accept context as a general interface here but the actual call
	// is through net/http.Request.Context() in the caller, which is a
	// real context.Context. Using a background approach for the pipeline:
	pipe := rl.redis.Pipeline()
	incrCmd := pipe.Incr(rl.redis.Context(), key)
	pipe.Expire(rl.redis.Context(), key, window)

	if _, err := pipe.Exec(rl.redis.Context()); err != nil {
		return 0, fmt.Errorf("tiered rate limiter pipeline: %w", err)
	}

	return incrCmd.Val(), nil
}

// isMutatingMethod returns true for HTTP methods that modify state.
func isMutatingMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	}
	return false
}

// clampMin returns v if v >= min, otherwise min.
func clampMin(v, minimum int) int {
	if v < minimum {
		return minimum
	}
	return v
}

// writeErrorWithRequestID writes a JSON error response including the request ID.
func writeErrorWithRequestID(w http.ResponseWriter, status int, code, message, requestID string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	body := fmt.Sprintf(
		`{"error":{"code":%q,"message":%q,"request_id":%q}}`,
		code, message, requestID,
	)
	_, _ = w.Write([]byte(body))
}
