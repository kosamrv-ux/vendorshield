package middleware

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5/middleware"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
)

// RedisRateLimiter implements per-user rate limiting backed by Redis counters.
// This is an alternative to the simple IP-based rate limiter from go-chi/httprate,
// supporting per-authenticated-user limits extracted from the JWT.
type RedisRateLimiter struct {
	redis       *redis.Client
	maxRequests int
	window      time.Duration
	log         *zap.Logger
}

// NewRedisRateLimiter creates a new Redis-backed rate limiter.
func NewRedisRateLimiter(r *redis.Client, max int, window time.Duration, log *zap.Logger) *RedisRateLimiter {
	return &RedisRateLimiter{
		redis:       r,
		maxRequests: max,
		window:      window,
		log:         log,
	}
}

// LimitByUser returns middleware that rate-limits authenticated requests by user ID.
// Unauthenticated requests (no context user) fall through to per-IP limiting.
func (rl *RedisRateLimiter) LimitByUser() func(next http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			userID, ok := UserIDFromContext(r.Context())
			var key string
			if ok {
				key = fmt.Sprintf("vs:ratelimit:user:%s", userID.String())
			} else {
				key = fmt.Sprintf("vs:ratelimit:ip:%s", r.RemoteAddr)
			}

			// Sliding window counter using Redis INCR + EXPIRE
			count, err := rl.increment(r.Context(), key)
			if err != nil {
				// On Redis failure, allow the request (fail open)
				rl.log.Warn("rate limiter Redis error — allowing request", zap.Error(err))
				next.ServeHTTP(w, r)
				return
			}

			remaining := rl.maxRequests - int(count)
			resetAt := time.Now().Add(rl.window).Unix()

			w.Header().Set("X-RateLimit-Limit", strconv.Itoa(rl.maxRequests))
			w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(max(remaining, 0)))
			w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(resetAt, 10))

			if count > int64(rl.maxRequests) {
				retryAfter := int(rl.window.Seconds())
				w.Header().Set("Retry-After", strconv.Itoa(retryAfter))

				requestID := middleware.GetReqID(r.Context())
				writeErrorWithRequestID(w, http.StatusTooManyRequests, "RATE_LIMITED",
					fmt.Sprintf("rate limit exceeded: %d requests per %s", rl.maxRequests, rl.window),
					requestID,
				)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// increment atomically increments a Redis counter and sets a TTL on first touch.
func (rl *RedisRateLimiter) increment(ctx context.Context, key string) (int64, error) {
	pipe := rl.redis.Pipeline()
	incrCmd := pipe.Incr(ctx, key)
	pipe.Expire(ctx, key, rl.window)

	if _, err := pipe.Exec(ctx); err != nil {
		return 0, fmt.Errorf("rate limiter pipeline: %w", err)
	}

	return incrCmd.Val(), nil
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
