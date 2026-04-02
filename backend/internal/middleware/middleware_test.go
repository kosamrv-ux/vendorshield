package middleware_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.uber.org/zap"

	"github.com/kosamrv-ux/vendorshield/internal/middleware"
)

// ── SecurityHeaders tests ─────────────────────────────────────────────────────

func TestSecurityHeaders_ProductionCSP(t *testing.T) {
	cfg := middleware.DefaultSecurityHeadersConfig("production",
		[]string{"https://app.vendorshield.example.com"})
	handler := middleware.SecurityHeaders(cfg)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	t.Run("HSTS is set", func(t *testing.T) {
		hsts := rec.Header().Get("Strict-Transport-Security")
		if hsts == "" {
			t.Fatal("expected HSTS header, got empty")
		}
		if !strings.Contains(hsts, "max-age=31536000") {
			t.Errorf("expected max-age=31536000 in HSTS, got %q", hsts)
		}
		if !strings.Contains(hsts, "includeSubDomains") {
			t.Errorf("expected includeSubDomains in HSTS, got %q", hsts)
		}
	})

	t.Run("CSP default-src is none", func(t *testing.T) {
		csp := rec.Header().Get("Content-Security-Policy")
		if !strings.Contains(csp, "default-src 'none'") {
			t.Errorf("expected default-src 'none' in CSP, got %q", csp)
		}
	})

	t.Run("CSP upgrade-insecure-requests in production", func(t *testing.T) {
		csp := rec.Header().Get("Content-Security-Policy")
		if !strings.Contains(csp, "upgrade-insecure-requests") {
			t.Errorf("expected upgrade-insecure-requests in production CSP, got %q", csp)
		}
	})

	t.Run("X-Content-Type-Options is nosniff", func(t *testing.T) {
		if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("expected nosniff, got %q", got)
		}
	})

	t.Run("X-Frame-Options is DENY", func(t *testing.T) {
		if got := rec.Header().Get("X-Frame-Options"); got != "DENY" {
			t.Errorf("expected DENY, got %q", got)
		}
	})

	t.Run("Cache-Control is no-store", func(t *testing.T) {
		if got := rec.Header().Get("Cache-Control"); got != "no-store" {
			t.Errorf("expected no-store, got %q", got)
		}
	})

	t.Run("Server header removed", func(t *testing.T) {
		if got := rec.Header().Get("Server"); got != "" {
			t.Errorf("expected Server header removed, got %q", got)
		}
	})
}

func TestSecurityHeaders_DevelopmentNoUpgradeInsecure(t *testing.T) {
	cfg := middleware.DefaultSecurityHeadersConfig("development", nil)
	handler := middleware.SecurityHeaders(cfg)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/api/v1/vendors", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	csp := rec.Header().Get("Content-Security-Policy")
	if strings.Contains(csp, "upgrade-insecure-requests") {
		t.Errorf("upgrade-insecure-requests should not appear in development CSP, got %q", csp)
	}
}

// ── InputValidation tests ─────────────────────────────────────────────────────

func TestValidateURL(t *testing.T) {
	tests := []struct {
		name    string
		url     string
		wantErr bool
	}{
		{"valid https", "https://example.com", false},
		{"valid http", "http://example.com", false},
		{"empty", "", true},
		{"localhost rejected", "https://localhost/api", true},
		{"127.0.0.1 rejected", "http://127.0.0.1:8080", true},
		{"no scheme", "example.com", true},
		{"ftp scheme rejected", "ftp://example.com/file", true},
		{"no host", "https://", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := middleware.ValidateURL(tt.url, "website_url")
			if (err != nil) != tt.wantErr {
				t.Errorf("ValidateURL(%q) error = %v, wantErr %v", tt.url, err, tt.wantErr)
			}
		})
	}
}

func TestValidateDomain(t *testing.T) {
	tests := []struct {
		name    string
		domain  string
		wantErr bool
	}{
		{"valid fqdn", "example.com", false},
		{"valid subdomain", "api.example.com", false},
		{"valid multi-level", "deep.sub.example.co.uk", false},
		{"wildcard rejected", "*.example.com", true},
		{"localhost rejected", "localhost", true},
		{"IP rejected", "127.0.0.1", true},
		{"empty rejected", "", true},
		{"too long", strings.Repeat("a", 254), true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := middleware.ValidateDomain(tt.domain, "primary_domain")
			if (err != nil) != tt.wantErr {
				t.Errorf("ValidateDomain(%q) error = %v, wantErr %v", tt.domain, err, tt.wantErr)
			}
		})
	}
}

func TestValidateSlug(t *testing.T) {
	tests := []struct {
		slug    string
		wantErr bool
	}{
		{"valid-slug", false},
		{"simple", false},
		{"with-numbers-123", false},
		{"", false},               // empty is allowed (generated from name)
		{"-leading-hyphen", true}, // must not start with hyphen
		{"trailing-hyphen-", true},
		{"UPPERCASE", true},
		{"with space", true},
		{"with_underscore", true},
	}

	for _, tt := range tests {
		t.Run(tt.slug, func(t *testing.T) {
			err := middleware.ValidateSlug(tt.slug)
			if (err != nil) != tt.wantErr {
				t.Errorf("ValidateSlug(%q) error = %v, wantErr %v", tt.slug, err, tt.wantErr)
			}
		})
	}
}

func TestSanitizeSearchQuery(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"normal search", "normal search"},
		{"with % percent", `with \% percent`},
		{"under_score", `under\_score`},
		{"back\\slash", `back\\slash`},
		{"null\x00byte", "nullbyte"},
		{strings.Repeat("a", 250), strings.Repeat("a", 200)}, // truncated
	}

	for _, tt := range tests {
		t.Run(tt.input[:min(len(tt.input), 20)], func(t *testing.T) {
			got := middleware.SanitizeSearchQuery(tt.input)
			if got != tt.expected {
				t.Errorf("SanitizeSearchQuery(%q) = %q, want %q", tt.input, got, tt.expected)
			}
		})
	}
}

// ── CORS tests ────────────────────────────────────────────────────────────────

func TestOriginIsAllowed(t *testing.T) {
	allowed := middleware.CORSOrigins("staging")

	tests := []struct {
		origin string
		want   bool
	}{
		{"https://app-staging.vendorshield.example.com", true},
		{"https://vendorshield-pr-123.vercel.app", true},
		{"https://vendorshield-pr-456.vercel.app", true},
		{"https://evil.example.com", false},
		{"http://app-staging.vendorshield.example.com", false}, // http not allowed
		{"https://app.vendorshield.example.com", false},        // prod origin not in staging
	}

	for _, tt := range tests {
		t.Run(tt.origin, func(t *testing.T) {
			got := middleware.OriginIsAllowed(tt.origin, allowed)
			if got != tt.want {
				t.Errorf("OriginIsAllowed(%q) = %v, want %v", tt.origin, got, tt.want)
			}
		})
	}
}

// ── RotatingSecret tests ──────────────────────────────────────────────────────

type fixedLoader struct{ val string }

func (f *fixedLoader) LoadSecret(_ context.Context, _ string) (string, error) {
	return f.val, nil
}

func TestRotatingSecret_Get(t *testing.T) {
	loader := &fixedLoader{val: "initial-secret"}
	log, _ := zap.NewDevelopment()
	rs := middleware.NewRotatingSecret("test-secret", loader, 1*time.Hour, log)

	if err := rs.Load(context.Background()); err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	if got := rs.Get(); got != "initial-secret" {
		t.Errorf("Get() = %q, want %q", got, "initial-secret")
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
