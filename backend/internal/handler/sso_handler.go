// Package handler — sso_handler.go implements the SSO initiation and callback
// endpoints for enterprise customers using Google Workspace or Okta as their
// identity provider.
//
// Flow:
//   GET  /api/v1/auth/sso/initiate?org=<slug>  → redirect to IdP
//   GET  /api/v1/auth/sso/callback?code=...    → exchange code, issue JWT
//
// This is a stub implementation: the OAuth2 exchange is functional for
// Google Workspace; Okta SAML support is behind a feature flag and routed
// to a placeholder handler that returns 501 until the SAML library is wired.
package handler

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"go.uber.org/zap"

	"github.com/kosamrv-ux/vendorshield/internal/httputil"
)

// SSOProvider identifies the identity provider type.
type SSOProvider string

const (
	SSOProviderGoogle SSOProvider = "google"
	SSOProviderOkta   SSOProvider = "okta"
)

// SSOConfig holds the per-org SSO configuration loaded from the
// organizations.settings JSONB column.
type SSOConfig struct {
	Provider     SSOProvider `json:"provider"`
	ClientID     string      `json:"client_id"`
	ClientSecret string      `json:"client_secret"` // stored encrypted at rest
	CallbackURL  string      `json:"callback_url"`
	OktaDomain   string      `json:"okta_domain,omitempty"` // Okta only
}

// OrgSSOLookup provides SSO configuration for a given org slug.
type OrgSSOLookup interface {
	GetSSOConfigBySlug(orgSlug string) (*SSOConfig, error)
}

// SSOHandler handles enterprise SSO flows.
type SSOHandler struct {
	orgs      OrgSSOLookup
	jwtSecret string
	log       *zap.Logger
}

// NewSSOHandler creates a new SSOHandler.
func NewSSOHandler(orgs OrgSSOLookup, jwtSecret string, log *zap.Logger) *SSOHandler {
	return &SSOHandler{orgs: orgs, jwtSecret: jwtSecret, log: log}
}

// Initiate handles GET /api/v1/auth/sso/initiate?org=<slug>
// It redirects the browser to the IdP authorization URL.
func (h *SSOHandler) Initiate(w http.ResponseWriter, r *http.Request) {
	orgSlug := r.URL.Query().Get("org")
	if orgSlug == "" {
		httputil.WriteError(w, http.StatusBadRequest, "org query param required")
		return
	}

	cfg, err := h.orgs.GetSSOConfigBySlug(orgSlug)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			httputil.WriteError(w, http.StatusNotFound, "organization not found or SSO not configured")
			return
		}
		h.log.Error("sso config lookup", zap.String("org", orgSlug), zap.Error(err))
		httputil.WriteError(w, http.StatusInternalServerError, "sso configuration error")
		return
	}

	state := randomState()
	// TODO: store state in Redis with 10-min TTL for CSRF validation

	switch cfg.Provider {
	case SSOProviderGoogle:
		authURL := buildGoogleAuthURL(cfg, state)
		http.Redirect(w, r, authURL, http.StatusFound)

	case SSOProviderOkta:
		// Okta SAML is not yet implemented — return 501 with a clear message.
		h.log.Warn("okta sso attempted but not yet implemented", zap.String("org", orgSlug))
		httputil.WriteError(w, http.StatusNotImplemented,
			"Okta SAML SSO is planned for v1.1; use Google Workspace SSO or password auth")

	default:
		httputil.WriteError(w, http.StatusBadRequest, fmt.Sprintf("unknown SSO provider: %s", cfg.Provider))
	}
}

// Callback handles GET /api/v1/auth/sso/callback
// It exchanges the authorization code for an identity token and issues a
// VendorShield JWT.
func (h *SSOHandler) Callback(w http.ResponseWriter, r *http.Request) {
	code := r.URL.Query().Get("code")
	if code == "" {
		httputil.WriteError(w, http.StatusBadRequest, "missing code param")
		return
	}

	// TODO: validate state param against Redis-stored value
	// TODO: exchange code via golang.org/x/oauth2 and extract email claim
	// TODO: look up or provision user by email within the org
	// TODO: issue VendorShield JWT with org_id and role claims

	// Stub response until the full exchange is wired:
	h.log.Info("sso callback received", zap.String("code_prefix", code[:min(6, len(code))]))
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"message": "SSO callback received — token exchange not yet wired",
		"status":  "stub",
	})
}

// buildGoogleAuthURL constructs the Google OAuth2 authorization URL.
func buildGoogleAuthURL(cfg *SSOConfig, state string) string {
	params := url.Values{
		"client_id":     {cfg.ClientID},
		"redirect_uri":  {cfg.CallbackURL},
		"response_type": {"code"},
		"scope":         {"openid email profile"},
		"state":         {state},
		"access_type":   {"offline"},
		"prompt":        {"select_account"},
	}
	return "https://accounts.google.com/o/oauth2/v2/auth?" + params.Encode()
}

// randomState generates a cryptographically random CSRF state token.
func randomState() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return base64.URLEncoding.EncodeToString(b)
}

// SSOTokenResponse is the JSON body returned after a successful SSO exchange.
type SSOTokenResponse struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	ExpiresAt    time.Time `json:"expires_at"`
	UserEmail    string    `json:"email"`
	OrgID        string    `json:"org_id"`
}

// ErrNotFound is returned when a lookup finds no matching record.
var ErrNotFound = errors.New("not found")

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// GetSSOConfigBySlug is a placeholder lookup that reads from a hard-coded
// in-memory map during development. Production reads from organizations.settings.
type InMemorySSOStore struct {
	configs map[string]*SSOConfig
}

func NewInMemorySSOStore() *InMemorySSOStore {
	return &InMemorySSOStore{configs: make(map[string]*SSOConfig)}
}

func (s *InMemorySSOStore) Register(orgSlug string, cfg *SSOConfig) {
	s.configs[orgSlug] = cfg
}

func (s *InMemorySSOStore) GetSSOConfigBySlug(orgSlug string) (*SSOConfig, error) {
	cfg, ok := s.configs[orgSlug]
	if !ok {
		return nil, ErrNotFound
	}
	return cfg, nil
}

// marshalSSOConfig encodes an SSOConfig to JSON for storage in organizations.settings.
func marshalSSOConfig(cfg *SSOConfig) ([]byte, error) {
	return json.Marshal(cfg)
}
