// Package middleware — response sanitization to prevent sensitive data leakage.
// This middleware scrubs internal error details from API responses in production.
// In development, full error messages are preserved for debuggability.
package middleware

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	chimiddleware "github.com/go-chi/chi/v5/middleware"
	"go.uber.org/zap"
)

// SensitivePatterns is the list of substrings that must never appear in an
// API error response body sent to clients. If any pattern is found, the
// error detail is replaced with a generic message.
//
// These patterns would leak:
//   - Database connection strings / hostnames
//   - Internal service names and IP addresses
//   - Stack traces with file paths
//   - SQL query text
var SensitivePatterns = []string{
	"postgres://",
	"clickhouse://",
	"redis://",
	"127.0.0.1",
	"10.0.",
	"172.16.",
	"192.168.",
	".internal",
	".local",
	"rds.amazonaws.com",
	"cache.amazonaws.com",
	"compute.internal",
	"pg:",
	"pq:",
	"sql:",
	"SQLSTATE",
	"goroutine ",
	"/Users/",
	"/home/",
	"/go/src/",
	"runtime/debug",
}

// SanitizeErrorResponse returns middleware that in production scrubs any
// response with status >= 500 for sensitive internal details.
//
// In development (env != "production") it passes responses through unchanged
// so developers can see the real error messages.
//
// The sanitization is conservative: if ANY sensitive pattern is found in the
// response body, the entire error field is replaced with a generic message
// and the original is logged at ERROR level for debugging.
func SanitizeErrorResponse(env string, log *zap.Logger) func(next http.Handler) http.Handler {
	isProd := env == "production"

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !isProd {
				next.ServeHTTP(w, r)
				return
			}

			// Buffer the response to inspect it before sending.
			buf := &responseBuffer{
				ResponseWriter: w,
				body:           &bytes.Buffer{},
				headerWritten:  false,
			}

			next.ServeHTTP(buf, r)

			// Only sanitize error responses (4xx/5xx).
			if buf.status < 400 {
				buf.flush()
				return
			}

			body := buf.body.Bytes()

			// Check for sensitive patterns.
			bodyStr := string(body)
			for _, pattern := range SensitivePatterns {
				if strings.Contains(strings.ToLower(bodyStr), strings.ToLower(pattern)) {
					requestID := chimiddleware.GetReqID(r.Context())
					log.Error("sanitizing sensitive error response",
						zap.String("pattern", pattern),
						zap.Int("status", buf.status),
						zap.String("path", r.URL.Path),
						zap.String("request_id", requestID),
						zap.String("original_body", bodyStr[:minInt(len(bodyStr), 500)]),
					)

					// Replace with generic error.
					sanitized, _ := json.Marshal(map[string]interface{}{
						"error": map[string]string{
							"code":       "INTERNAL_ERROR",
							"message":    "an internal error occurred",
							"request_id": requestID,
						},
					})
					buf.body.Reset()
					buf.body.Write(sanitized)
					break
				}
			}

			buf.flush()
		})
	}
}

// responseBuffer captures the response so it can be inspected and modified.
type responseBuffer struct {
	http.ResponseWriter
	body          *bytes.Buffer
	status        int
	headerWritten bool
}

func (rb *responseBuffer) WriteHeader(status int) {
	rb.status = status
}

func (rb *responseBuffer) Write(b []byte) (int, error) {
	return rb.body.Write(b)
}

func (rb *responseBuffer) flush() {
	if rb.status != 0 {
		rb.ResponseWriter.WriteHeader(rb.status)
	}
	_, _ = rb.ResponseWriter.Write(rb.body.Bytes())
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// RedactLogFields redacts a set of known-sensitive field names from a log entry
// before writing to structured logs. Used by the zap logging middleware to
// prevent JWT tokens and passwords from appearing in access logs.
func RedactLogFields(fields map[string]string, sensitiveKeys []string) map[string]string {
	if len(sensitiveKeys) == 0 {
		return fields
	}

	redacted := make(map[string]string, len(fields))
	for k, v := range fields {
		redacted[k] = v
	}

	for _, key := range sensitiveKeys {
		if _, exists := redacted[key]; exists {
			redacted[key] = "[REDACTED]"
		}
	}

	return redacted
}

// DefaultSensitiveLogKeys is the list of HTTP header and query parameter names
// that should never appear in access logs.
var DefaultSensitiveLogKeys = []string{
	"authorization",
	"x-api-key",
	"password",
	"token",
	"secret",
	"x-vendorshield-signature",
}

// MaskAuthorizationHeader returns the Authorization header value with the token
// replaced by a masked version (first 8 chars + "...") for log-safe display.
func MaskAuthorizationHeader(header string) string {
	if header == "" {
		return ""
	}
	if strings.HasPrefix(strings.ToLower(header), "bearer ") {
		token := header[7:]
		if len(token) > 8 {
			return fmt.Sprintf("Bearer %s...", token[:8])
		}
	}
	return "[REDACTED]"
}
