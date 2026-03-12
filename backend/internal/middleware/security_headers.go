package middleware

import (
	"fmt"
	"net/http"
	"strings"
)

// SecurityHeadersConfig holds configuration for the security headers middleware.
// Values are intentionally explicit rather than using defaults so that callers
// make a conscious choice about each policy directive.
type SecurityHeadersConfig struct {
	// Environment controls CSP strictness — production enforces upgrade-insecure-requests.
	Environment string

	// AllowedOrigins is the list of origins allowed for CORS.
	// Used to construct the Content-Security-Policy frame-ancestors directive.
	AllowedOrigins []string

	// HSTSMaxAge is the max-age value for Strict-Transport-Security in seconds.
	// Recommended minimum: 31536000 (1 year). Must be > 0 to emit the header.
	HSTSMaxAge int

	// HSTSIncludeSubdomains adds includeSubDomains to HSTS.
	HSTSIncludeSubdomains bool

	// HSTSPreload adds the preload directive (only set if you intend HSTS preload submission).
	HSTSPreload bool

	// ReportURI is the URI for CSP violation reports. Empty string disables report-uri.
	ReportURI string
}

// DefaultSecurityHeadersConfig returns a production-appropriate configuration.
func DefaultSecurityHeadersConfig(env string, allowedOrigins []string) SecurityHeadersConfig {
	return SecurityHeadersConfig{
		Environment:           env,
		AllowedOrigins:        allowedOrigins,
		HSTSMaxAge:            31536000, // 1 year
		HSTSIncludeSubdomains: true,
		HSTSPreload:           false, // only set true after HSTS preload submission
		ReportURI:             "",
	}
}

// SecurityHeaders returns middleware that adds security-hardening HTTP headers
// to every response. Applied globally at the router level — not per-route —
// so it protects all endpoints including /health and /metrics.
//
// Headers set:
//   - Strict-Transport-Security:     enforces HTTPS for HSTSMaxAge seconds
//   - Content-Security-Policy:       restricts resource loading; blocks inline scripts
//   - X-Content-Type-Options:        nosniff — prevents MIME sniffing attacks
//   - X-Frame-Options:               DENY — prevents clickjacking
//   - X-XSS-Protection:              0 — disabled; CSP is the modern replacement
//   - Referrer-Policy:               strict-origin-when-cross-origin
//   - Permissions-Policy:            restricts browser feature access
//   - Cache-Control:                 no-store for API responses (prevents caching credentials)
func SecurityHeaders(cfg SecurityHeadersConfig) func(next http.Handler) http.Handler {
	hsts := buildHSTS(cfg)
	csp := buildCSP(cfg)
	permissionsPolicy := buildPermissionsPolicy()

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()

			// HSTS — only meaningful over TLS; ALB enforces HTTPS redirect
			if hsts != "" {
				h.Set("Strict-Transport-Security", hsts)
			}

			// Content-Security-Policy
			h.Set("Content-Security-Policy", csp)

			// Classic hardening headers
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("X-Frame-Options", "DENY")
			// X-XSS-Protection is deprecated; setting to 0 disables the buggy
			// IE/Chrome heuristic scanner which can be exploited for XSS itself.
			h.Set("X-XSS-Protection", "0")
			h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
			h.Set("Permissions-Policy", permissionsPolicy)

			// API responses should never be cached by intermediaries.
			// Individual handlers may override for public/cacheable resources.
			h.Set("Cache-Control", "no-store")

			// Remove server fingerprinting headers set by Go's net/http
			h.Del("Server")

			next.ServeHTTP(w, r)
		})
	}
}

// buildHSTS constructs the Strict-Transport-Security header value.
func buildHSTS(cfg SecurityHeadersConfig) string {
	if cfg.HSTSMaxAge <= 0 {
		return ""
	}

	parts := []string{fmt.Sprintf("max-age=%d", cfg.HSTSMaxAge)}
	if cfg.HSTSIncludeSubdomains {
		parts = append(parts, "includeSubDomains")
	}
	if cfg.HSTSPreload {
		parts = append(parts, "preload")
	}
	return strings.Join(parts, "; ")
}

// buildCSP constructs the Content-Security-Policy header value.
// This CSP is designed for a pure API server — no HTML, no scripts, no styles.
// The frontend app serves its own CSP via its Nginx/CDN configuration.
func buildCSP(cfg SecurityHeadersConfig) string {
	// Frame ancestors: restrict who can embed this API in an iframe.
	// For API servers this is typically 'none', but we also list allowed origins
	// in case API responses are ever rendered in an embedded context.
	frameAncestors := "'none'"
	if len(cfg.AllowedOrigins) > 0 {
		frameAncestors = strings.Join(cfg.AllowedOrigins, " ")
	}

	directives := []string{
		"default-src 'none'",
		"script-src 'none'",
		"style-src 'none'",
		"img-src 'none'",
		"font-src 'none'",
		"connect-src 'none'",
		"media-src 'none'",
		"object-src 'none'",
		"frame-src 'none'",
		"worker-src 'none'",
		fmt.Sprintf("frame-ancestors %s", frameAncestors),
		"base-uri 'none'",
		"form-action 'none'",
	}

	if cfg.Environment == "production" {
		directives = append(directives, "upgrade-insecure-requests")
	}

	if cfg.ReportURI != "" {
		directives = append(directives, fmt.Sprintf("report-uri %s", cfg.ReportURI))
	}

	return strings.Join(directives, "; ")
}

// buildPermissionsPolicy restricts access to browser APIs the API server never needs.
func buildPermissionsPolicy() string {
	return strings.Join([]string{
		"accelerometer=()",
		"ambient-light-sensor=()",
		"autoplay=()",
		"battery=()",
		"camera=()",
		"cross-origin-isolated=()",
		"display-capture=()",
		"document-domain=()",
		"encrypted-media=()",
		"execution-while-not-rendered=()",
		"execution-while-out-of-viewport=()",
		"fullscreen=()",
		"geolocation=()",
		"gyroscope=()",
		"keyboard-map=()",
		"magnetometer=()",
		"microphone=()",
		"midi=()",
		"navigation-override=()",
		"payment=()",
		"picture-in-picture=()",
		"publickey-credentials-get=()",
		"screen-wake-lock=()",
		"sync-xhr=()",
		"usb=()",
		"web-share=()",
		"xr-spatial-tracking=()",
	}, ", ")
}
