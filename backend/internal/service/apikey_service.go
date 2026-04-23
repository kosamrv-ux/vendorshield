// Package service — apikey_service.go manages API key lifecycle:
// create, list, rotate, and revoke operations.
package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"go.uber.org/zap"
	"golang.org/x/crypto/bcrypt"
)

// APIKey is the domain representation of an API credential.
type APIKey struct {
	ID          uuid.UUID  `db:"id"           json:"id"`
	OrgID       uuid.UUID  `db:"org_id"       json:"org_id"`
	Name        string     `db:"name"         json:"name"`
	KeyPrefix   string     `db:"key_prefix"   json:"key_prefix"`
	Scopes      []string   `db:"scopes"       json:"scopes"`
	LastUsedAt  *time.Time `db:"last_used_at" json:"last_used_at,omitempty"`
	ExpiresAt   *time.Time `db:"expires_at"   json:"expires_at,omitempty"`
	IsActive    bool       `db:"is_active"    json:"is_active"`
	CreatedAt   time.Time  `db:"created_at"   json:"created_at"`
	RevokedAt   *time.Time `db:"revoked_at"   json:"revoked_at,omitempty"`
}

// CreateAPIKeyInput carries validated input for key creation.
type CreateAPIKeyInput struct {
	Name      string     `json:"name"       validate:"required,min=1,max=100"`
	Scopes    []string   `json:"scopes"     validate:"required,min=1,dive,oneof=vendors:read vendors:write alerts:read alerts:write ingest:write audit:read"`
	ExpiresAt *time.Time `json:"expires_at" validate:"omitempty"`
}

// APIKeyService handles API key operations.
type APIKeyService struct {
	db  *sqlx.DB
	log *zap.Logger
}

// NewAPIKeyService creates an APIKeyService.
func NewAPIKeyService(db *sqlx.DB, log *zap.Logger) *APIKeyService {
	return &APIKeyService{db: db, log: log}
}

// Create generates a new API key for an org. Returns the key record and
// the plaintext key (shown once — not stored in plaintext).
func (s *APIKeyService) Create(ctx context.Context, orgID, createdBy uuid.UUID, in CreateAPIKeyInput) (*APIKey, string, error) {
	plaintext, err := generateAPIKey()
	if err != nil {
		return nil, "", fmt.Errorf("generate key: %w", err)
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(plaintext), bcrypt.DefaultCost)
	if err != nil {
		return nil, "", fmt.Errorf("hash key: %w", err)
	}

	prefix := plaintext[:8]

	const q = `
		INSERT INTO api_keys (org_id, created_by, name, key_prefix, key_hash, scopes, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id, org_id, name, key_prefix, scopes, expires_at, is_active, created_at`

	var key APIKey
	if err := s.db.GetContext(ctx, &key, q, orgID, createdBy, in.Name, prefix, string(hash), in.Scopes, in.ExpiresAt); err != nil {
		return nil, "", fmt.Errorf("api key create: %w", err)
	}

	s.log.Info("api key created",
		zap.String("org_id", orgID.String()),
		zap.String("key_prefix", prefix),
		zap.Strings("scopes", in.Scopes),
	)

	return &key, plaintext, nil
}

// List returns all active API keys for an org (without key_hash).
func (s *APIKeyService) List(ctx context.Context, orgID uuid.UUID) ([]APIKey, error) {
	const q = `
		SELECT id, org_id, name, key_prefix, scopes, last_used_at, expires_at,
		       is_active, created_at, revoked_at
		FROM   api_keys
		WHERE  org_id = $1 AND is_active = TRUE
		ORDER  BY created_at DESC`

	var keys []APIKey
	if err := s.db.SelectContext(ctx, &keys, q, orgID); err != nil {
		return nil, fmt.Errorf("api key list: %w", err)
	}
	return keys, nil
}

// Revoke soft-deletes an API key, recording who revoked it and when.
func (s *APIKeyService) Revoke(ctx context.Context, orgID, keyID, revokedBy uuid.UUID) error {
	const q = `
		UPDATE api_keys
		SET is_active = FALSE, revoked_at = NOW(), revoked_by = $3, updated_at = NOW()
		WHERE id = $1 AND org_id = $2 AND is_active = TRUE`

	res, err := s.db.ExecContext(ctx, q, keyID, orgID, revokedBy)
	if err != nil {
		return fmt.Errorf("api key revoke: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("api key not found or already revoked")
	}
	return nil
}

// Rotate revokes the existing key and creates a new one with the same config.
func (s *APIKeyService) Rotate(ctx context.Context, orgID, keyID, rotatedBy uuid.UUID) (*APIKey, string, error) {
	// Fetch existing key config
	const fetch = `
		SELECT name, scopes, expires_at FROM api_keys WHERE id = $1 AND org_id = $2 AND is_active = TRUE`

	var existing struct {
		Name      string     `db:"name"`
		Scopes    []string   `db:"scopes"`
		ExpiresAt *time.Time `db:"expires_at"`
	}
	if err := s.db.GetContext(ctx, &existing, fetch, keyID, orgID); err != nil {
		return nil, "", fmt.Errorf("key not found: %w", err)
	}

	if err := s.Revoke(ctx, orgID, keyID, rotatedBy); err != nil {
		return nil, "", fmt.Errorf("revoke old key: %w", err)
	}

	return s.Create(ctx, orgID, rotatedBy, CreateAPIKeyInput{
		Name:      existing.Name + " (rotated)",
		Scopes:    existing.Scopes,
		ExpiresAt: existing.ExpiresAt,
	})
}

// Authenticate looks up a key by prefix and verifies the plaintext.
// Updates last_used_at on success.
func (s *APIKeyService) Authenticate(ctx context.Context, plaintext string) (*APIKey, error) {
	if len(plaintext) < 8 {
		return nil, fmt.Errorf("invalid key format")
	}
	prefix := plaintext[:8]

	const q = `
		SELECT id, org_id, name, key_prefix, key_hash, scopes, expires_at, is_active
		FROM   api_keys
		WHERE  key_prefix = $1 AND is_active = TRUE`

	var key struct {
		APIKey
		KeyHash string `db:"key_hash"`
	}
	if err := s.db.GetContext(ctx, &key, q, prefix); err != nil {
		return nil, fmt.Errorf("key not found")
	}

	if key.ExpiresAt != nil && key.ExpiresAt.Before(time.Now()) {
		return nil, fmt.Errorf("key expired")
	}

	if err := bcrypt.CompareHashAndPassword([]byte(key.KeyHash), []byte(plaintext)); err != nil {
		return nil, fmt.Errorf("invalid key")
	}

	// Update last_used_at asynchronously — don't fail the auth if this errors
	go func() {
		const upd = `UPDATE api_keys SET last_used_at = NOW() WHERE id = $1`
		_, _ = s.db.ExecContext(context.Background(), upd, key.ID)
	}()

	return &key.APIKey, nil
}

// generateAPIKey creates a VendorShield-prefixed API key.
// Format: vs_<32 hex chars>
func generateAPIKey() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "vs_" + hex.EncodeToString(b), nil
}
