// Package middleware — request ID and correlation middleware for VendorShield.
// Every request gets a unique ID injected into the context and response headers.
// If the client sends an X-Request-ID header, that value is validated and used;
// otherwise a new UUID v4 is generated. This enables end-to-end correlation
// across the API logs, audit log, Sentry errors, and client-side tracing.
package middleware

import (
	"net/http"

	chimiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
)

const (
	// RequestIDHeader is the standard header for request correlation IDs.
	RequestIDHeader = "X-Request-ID"

	// maxRequestIDLength is the maximum accepted length for client-supplied IDs.
	// UUIDs are 36 characters; allow slightly more for custom formats.
	maxRequestIDLength = 64
)

// RequestID returns middleware that attaches a unique request ID to every request.
// If the incoming request contains an X-Request-ID header with a valid value,
// that value is used and echoed back. Otherwise a new UUID v4 is generated.
//
// The ID is stored in context via chi's middleware.RequestIDKey so all
// downstream middleware (logging, audit, rate limiting) can read it via
// middleware.GetReqID(ctx).
//
// Design notes:
//   - Client-supplied IDs are validated for length to prevent log injection.
//   - We do NOT validate the UUID format of client IDs — some clients send
//     trace IDs in other formats (Datadog, OpenTelemetry).
//   - The response header is always set so clients can correlate API errors
//     with their own request logs.
func RequestID() func(next http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			reqID := r.Header.Get(RequestIDHeader)

			// Validate client-supplied ID to prevent log injection.
			if reqID != "" && (len(reqID) > maxRequestIDLength || !isPrintableASCII(reqID)) {
				reqID = ""
			}

			// Generate a new ID if none was provided or the client's was rejected.
			if reqID == "" {
				reqID = uuid.New().String()
			}

			// Use chi's built-in request ID infrastructure so GetReqID(ctx) works.
			r = r.WithContext(chimiddleware.WithLogEntry(r.Context(), nil))

			// Set on both the response header and the context.
			w.Header().Set(RequestIDHeader, reqID)

			// Store in chi context (compatible with middleware.GetReqID).
			ctx := chimiddleware.WithValue(r.Context(), chimiddleware.RequestIDKey, reqID)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// isPrintableASCII returns true if s contains only printable ASCII characters
// (space through tilde, 0x20–0x7E). Used to validate client-supplied IDs
// before injecting them into log lines.
func isPrintableASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 0x20 || c > 0x7E {
			return false
		}
	}
	return true
}
