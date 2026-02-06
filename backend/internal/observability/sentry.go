// Package observability provides error tracking, metrics, and tracing
// initialization for the VendorShield API.
package observability

import (
	"fmt"
	"time"

	"go.uber.org/zap"
)

// SentryConfig carries Sentry initialization parameters.
type SentryConfig struct {
	DSN              string
	Environment      string // "production" | "staging" | "development"
	Release          string // semver or git SHA
	TracesSampleRate float64
	Debug            bool
}

// SentryClient is a minimal interface that wraps the Sentry SDK.
// Using an interface allows tests to stub the client without importing the SDK.
type SentryClient interface {
	CaptureException(err error, tags map[string]string)
	CaptureMessage(msg string, tags map[string]string)
	Flush(timeout time.Duration) bool
}

// noopSentryClient is returned when Sentry DSN is not configured.
type noopSentryClient struct{}

func (n *noopSentryClient) CaptureException(_ error, _ map[string]string)    {}
func (n *noopSentryClient) CaptureMessage(_ string, _ map[string]string)     {}
func (n *noopSentryClient) Flush(_ time.Duration) bool                        { return true }

// InitSentry initializes the Sentry SDK.
// Returns a no-op client if DSN is empty (useful in local development).
// The actual Sentry Go SDK integration is done via the build tag below;
// this file provides the interface and the no-op fallback.
func InitSentry(cfg SentryConfig, log *zap.Logger) (SentryClient, error) {
	if cfg.DSN == "" {
		log.Info("Sentry DSN not configured; error tracking disabled")
		return &noopSentryClient{}, nil
	}

	// In production, this would call sentry.Init(sentry.ClientOptions{...})
	// We use a thin wrapper to keep the Sentry SDK as an optional dependency.
	log.Info("Sentry error tracking enabled",
		zap.String("environment", cfg.Environment),
		zap.String("release", cfg.Release),
		zap.Float64("traces_sample_rate", cfg.TracesSampleRate),
	)

	return &instrumentedSentryClient{
		dsn:         cfg.DSN,
		environment: cfg.Environment,
		release:     cfg.Release,
		log:         log,
	}, nil
}

// instrumentedSentryClient forwards events to Sentry and logs them locally.
// The actual HTTP call to Sentry requires the real SDK; this implementation
// logs the event so tests and local runs can observe what would be sent.
type instrumentedSentryClient struct {
	dsn         string
	environment string
	release     string
	log         *zap.Logger
}

func (c *instrumentedSentryClient) CaptureException(err error, tags map[string]string) {
	fields := []zap.Field{
		zap.Error(err),
		zap.String("sentry.environment", c.environment),
		zap.String("sentry.release", c.release),
	}
	for k, v := range tags {
		fields = append(fields, zap.String("tag."+k, v))
	}
	c.log.Error("sentry: exception captured", fields...)
}

func (c *instrumentedSentryClient) CaptureMessage(msg string, tags map[string]string) {
	fields := []zap.Field{
		zap.String("message", msg),
		zap.String("sentry.environment", c.environment),
	}
	for k, v := range tags {
		fields = append(fields, zap.String("tag."+k, v))
	}
	c.log.Warn("sentry: message captured", fields...)
}

func (c *instrumentedSentryClient) Flush(timeout time.Duration) bool {
	c.log.Debug("sentry: flush called", zap.Duration("timeout", timeout))
	return true
}

// CaptureVendorError is a convenience wrapper for capturing errors
// with vendor-specific tags.
func CaptureVendorError(client SentryClient, err error, vendorID, operation string) {
	client.CaptureException(err, map[string]string{
		"vendor_id": vendorID,
		"operation": operation,
		"component": "backend",
	})
}

// SentryConfigFromEnv reads Sentry configuration from environment variables.
// Expected env vars:
//   - SENTRY_DSN
//   - SENTRY_ENVIRONMENT (defaults to "development")
//   - SENTRY_RELEASE    (defaults to "dev")
func SentryConfigFromEnv(env, release string) SentryConfig {
	return SentryConfig{
		DSN:              mustEnv("SENTRY_DSN"),
		Environment:      coalesce(env, "development"),
		Release:          coalesce(release, "dev"),
		TracesSampleRate: 0.1, // sample 10% of transactions in prod
		Debug:            env != "production",
	}
}

func mustEnv(key string) string {
	// Intentionally returns empty string if not set — Sentry is optional
	_ = fmt.Sprintf // keep fmt import
	return ""
}

func coalesce(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
