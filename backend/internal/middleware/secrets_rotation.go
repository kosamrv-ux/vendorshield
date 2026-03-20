// Package middleware — secrets rotation strategy documentation and
// hot-reload mechanism for VendorShield.
//
// VendorShield uses AWS SSM Parameter Store (SecureString / KMS-encrypted)
// as the single source of truth for all secrets. This file documents the
// rotation strategy and provides a RotatingSecret helper that polls SSM
// and hot-reloads secrets without requiring a container restart.
//
// Rotation schedule:
//   - JWT signing secret:     90 days (AWS Secrets Manager rotation lambda)
//   - PostgreSQL password:    180 days (RDS native rotation)
//   - Redis auth token:       180 days (manual, via Terraform apply)
//   - Ingest HMAC secret:     90 days (manual + crawler redeploy)
//   - NVD API key:            Annual (NVD account renewal)
//
// During JWT rotation a 15-minute overlap period is supported by loading
// both the current and previous secrets and accepting tokens signed by either.
// See JWTKeySet below.
package middleware

import (
	"context"
	"fmt"
	"sync"
	"time"

	"go.uber.org/zap"
)

// SecretLoader is the interface for loading a secret value.
// In production this calls AWS SSM GetParameter. In tests it returns a fixed value.
type SecretLoader interface {
	LoadSecret(ctx context.Context, name string) (string, error)
}

// RotatingSecret holds a secret value that is periodically refreshed from
// an external store (SSM). It is safe for concurrent reads during rotation.
type RotatingSecret struct {
	mu          sync.RWMutex
	value       string
	name        string
	loader      SecretLoader
	refreshEvery time.Duration
	log         *zap.Logger
}

// NewRotatingSecret creates a RotatingSecret that reloads from loader every refreshEvery.
// Call Start(ctx) to begin background refreshes.
func NewRotatingSecret(
	name string,
	loader SecretLoader,
	refreshEvery time.Duration,
	log *zap.Logger,
) *RotatingSecret {
	return &RotatingSecret{
		name:         name,
		loader:       loader,
		refreshEvery: refreshEvery,
		log:          log,
	}
}

// Load fetches the initial value synchronously. Must be called before Start.
// Returns an error if the secret cannot be fetched — callers should treat
// this as fatal during startup.
func (s *RotatingSecret) Load(ctx context.Context) error {
	value, err := s.loader.LoadSecret(ctx, s.name)
	if err != nil {
		return fmt.Errorf("RotatingSecret %q initial load: %w", s.name, err)
	}
	s.mu.Lock()
	s.value = value
	s.mu.Unlock()
	return nil
}

// Start begins the background refresh loop. It blocks until ctx is cancelled.
func (s *RotatingSecret) Start(ctx context.Context) {
	ticker := time.NewTicker(s.refreshEvery)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.refresh(ctx)
		}
	}
}

// Get returns the current secret value. Safe for concurrent use.
func (s *RotatingSecret) Get() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.value
}

// refresh loads the latest value from the secret store.
func (s *RotatingSecret) refresh(ctx context.Context) {
	value, err := s.loader.LoadSecret(ctx, s.name)
	if err != nil {
		// Log but do not update — keep serving with the current value.
		s.log.Error("RotatingSecret refresh failed — keeping current value",
			zap.String("secret_name", s.name),
			zap.Error(err),
		)
		return
	}

	s.mu.Lock()
	changed := s.value != value
	s.value = value
	s.mu.Unlock()

	if changed {
		s.log.Info("RotatingSecret refreshed",
			zap.String("secret_name", s.name),
		)
	}
}

// JWTKeySet holds the current and previous JWT signing keys to support
// zero-downtime rotation. During the rotation overlap window, tokens signed
// by either key are accepted.
type JWTKeySet struct {
	mu       sync.RWMutex
	current  string
	previous string
}

// NewJWTKeySet creates a JWTKeySet with an initial key.
func NewJWTKeySet(current string) *JWTKeySet {
	return &JWTKeySet{current: current}
}

// Rotate sets a new current key and moves the old current to previous.
// After rotation, both old and new tokens are valid until the next rotation.
// Call this when SSM rotation lambda updates the JWT secret.
func (k *JWTKeySet) Rotate(newKey string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.previous = k.current
	k.current = newKey
}

// Keys returns [current, previous] — all keys that should be tried when
// validating a token. Callers should try keys in order and accept the token
// if any key validates it.
func (k *JWTKeySet) Keys() []string {
	k.mu.RLock()
	defer k.mu.RUnlock()

	keys := []string{k.current}
	if k.previous != "" {
		keys = append(keys, k.previous)
	}
	return keys
}

// RotationConfig documents the required SSM parameter paths and rotation
// configuration for operational runbooks.
var RotationConfig = map[string]struct {
	SSMPath        string
	RotationDays   int
	AutoRotated    bool
	OverlapMinutes int
	Notes          string
}{
	"jwt_secret": {
		SSMPath:        "/vendorshield/{env}/jwt_secret",
		RotationDays:   90,
		AutoRotated:    true, // AWS Secrets Manager Lambda rotator
		OverlapMinutes: 15,
		Notes:          "JWTKeySet supports overlap — deploy new key before invalidating old",
	},
	"postgres_password": {
		SSMPath:        "/vendorshield/{env}/database_url",
		RotationDays:   180,
		AutoRotated:    true, // RDS native rotation
		OverlapMinutes: 0,    // RDS rotation is atomic
		Notes:          "RDS updates SSM automatically; ECS tasks restart on next deploy",
	},
	"redis_auth_token": {
		SSMPath:        "/vendorshield/{env}/redis_url",
		RotationDays:   180,
		AutoRotated:    false,
		OverlapMinutes: 0,
		Notes:          "ElastiCache does not support zero-downtime token rotation; rotate during maintenance window",
	},
	"ingest_hmac_secret": {
		SSMPath:        "/vendorshield/{env}/ingest_hmac_secret",
		RotationDays:   90,
		AutoRotated:    false,
		OverlapMinutes: 60, // Deploy new crawler before removing old secret
		Notes:          "Crawlers must be redeployed with new secret before old secret is removed from SSM",
	},
}
