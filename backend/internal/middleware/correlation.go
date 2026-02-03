// Package middleware provides HTTP middleware for the VendorShield API.
package middleware

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

type correlationKey string

const ctxKeyCorrelationID correlationKey = "correlation_id"

// RequestLogger returns a middleware that logs every request with structured
// fields including correlation ID, method, path, status code, and duration.
// It propagates the correlation ID into both the response header and the
// request context so that downstream handlers and services can attach it to
// their own log lines.
func RequestLogger(log *zap.Logger) func(next http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Use Chi's built-in request ID if present, otherwise generate one
			correlationID := middleware.GetReqID(r.Context())
			if correlationID == "" {
				correlationID = uuid.New().String()
			}

			// Inject into context and response header
			ctx := context.WithValue(r.Context(), ctxKeyCorrelationID, correlationID)
			w.Header().Set("X-Correlation-ID", correlationID)
			w.Header().Set("X-Request-ID", correlationID)

			// Wrap the response writer to capture status code
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)

			// Build request-scoped logger with correlation fields
			reqLog := log.With(
				zap.String("correlation_id", correlationID),
				zap.String("method", r.Method),
				zap.String("path", r.URL.Path),
				zap.String("remote_addr", r.RemoteAddr),
				zap.String("user_agent", r.UserAgent()),
			)

			// Store the scoped logger in context for use by handlers
			ctx = context.WithValue(ctx, ctxKeyRequestLogger, reqLog)

			reqLog.Debug("request started")

			defer func() {
				fields := []zapcore.Field{
					zap.Int("status", ww.Status()),
					zap.Int("bytes", ww.BytesWritten()),
				}

				level := zap.InfoLevel
				if ww.Status() >= 500 {
					level = zap.ErrorLevel
				} else if ww.Status() >= 400 {
					level = zap.WarnLevel
				}

				reqLog.Log(level, "request completed", fields...)
			}()

			next.ServeHTTP(ww, r.WithContext(ctx))
		})
	}
}

type requestLoggerKey string

const ctxKeyRequestLogger requestLoggerKey = "request_logger"

// LoggerFromContext retrieves the request-scoped logger from the context.
// If no logger is found, the fallback logger is returned.
func LoggerFromContext(ctx context.Context, fallback *zap.Logger) *zap.Logger {
	if log, ok := ctx.Value(ctxKeyRequestLogger).(*zap.Logger); ok {
		return log
	}
	return fallback
}

// CorrelationIDFromContext retrieves the correlation ID from the context.
func CorrelationIDFromContext(ctx context.Context) string {
	if id, ok := ctx.Value(ctxKeyCorrelationID).(string); ok {
		return id
	}
	return ""
}
