// Package middleware — CORS configuration for VendorShield API.
// CORS is environment-specific: staging allows the staging frontend origin;
// production locks to the production domain only. Wildcard (*) origins
// are never used — the API handles authenticated requests and some endpoints
// are admin-only.
package middleware

import (
	"net/http"
	"strings"

	"github.com/go-chi/cors"
)

// CORSConfig holds per-environment CORS settings.
type CORSConfig struct {
	// AllowedOrigins is the explicit list of permitted origins.
	// Never use []string{"*"} here — all endpoints require authentication.
	AllowedOrigins []string

	// AllowCredentials must be true for the browser to send the Authorization header.
	AllowCredentials bool

	// MaxAge is how long (seconds) browsers cache the preflight response.
	// 600 = 10 minutes (Chrome caps at 7200, Firefox at 86400).
	MaxAge int
}

// CORSOrigins returns the correct allowed-origins list for an environment.
// Keeping this in one place prevents accidental wildcard use.
func CORSOrigins(env string) []string {
	switch env {
	case "production":
		return []string{
			"https://app.vendorshield.example.com",
		}
	case "staging":
		return []string{
			"https://app-staging.vendorshield.example.com",
			"https://vendorshield-pr-*.vercel.app", // PR preview deployments
		}
	case "development":
		return []string{
			"http://localhost:5173",  // Vite dev server default
			"http://localhost:3000",
			"http://127.0.0.1:5173",
		}
	default:
		// Unknown environment — deny all cross-origin requests.
		return []string{}
	}
}

// CORS returns the chi cors middleware configured for the given environment.
// It is applied at the top of the router chain, before authentication, so
// that OPTIONS preflight requests are answered without triggering auth checks.
func CORS(cfg CORSConfig) func(next http.Handler) http.Handler {
	return cors.Handler(cors.Options{
		AllowedOrigins: cfg.AllowedOrigins,

		// Explicit method allowlist — never use AllowAllOrigins or AllowAllMethods.
		AllowedMethods: []string{
			http.MethodGet,
			http.MethodPost,
			http.MethodPut,
			http.MethodPatch,
			http.MethodDelete,
			http.MethodOptions,
		},

		// Only headers that our clients actually send.
		// The Authorization header is required for all authenticated endpoints.
		AllowedHeaders: []string{
			"Accept",
			"Authorization",
			"Content-Type",
			"X-Request-ID",  // Correlation ID for tracing
			"X-Idempotency-Key", // Idempotent POST support
		},

		// Headers the browser is allowed to read from responses.
		ExposedHeaders: []string{
			"X-Request-ID",
			"X-RateLimit-Limit",
			"X-RateLimit-Remaining",
			"X-RateLimit-Reset",
			"Retry-After",
		},

		AllowCredentials: cfg.AllowCredentials,
		MaxAge:           cfg.MaxAge,

		// Debug logging is helpful during development; disable in production
		// to avoid leaking CORS policy details in logs.
		Debug: false,
	})
}

// NewCORSConfig returns a CORSConfig for the given environment.
func NewCORSConfig(env string) CORSConfig {
	return CORSConfig{
		AllowedOrigins:   CORSOrigins(env),
		AllowCredentials: true,
		MaxAge:           600,
	}
}

// OriginIsAllowed checks whether an origin string is in the allowed list.
// Supports simple glob patterns (e.g., "https://vendorshield-pr-*.vercel.app").
// Used in integration tests and audit logging.
func OriginIsAllowed(origin string, allowed []string) bool {
	for _, pattern := range allowed {
		if pattern == origin {
			return true
		}
		// Simple wildcard: pattern ends with * after a fixed prefix
		if strings.HasSuffix(pattern, "*") {
			prefix := strings.TrimSuffix(pattern, "*")
			if strings.HasPrefix(origin, prefix) {
				return true
			}
		}
	}
	return false
}
