// Package service — webhook_service.go manages webhook subscriptions and
// enqueues deliveries into the outbox table for async fan-out.
package service

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"go.uber.org/zap"
)

// WebhookEvent types that VendorShield emits.
const (
	EventRiskScoreChanged = "risk_score_changed"
	EventCVEDetected      = "cve_detected"
	EventSSLExpiringSoon  = "ssl_expiring_soon"
	EventSSLExpired       = "ssl_expired"
	EventDNSChanged       = "dns_changed"
	EventBreachDetected   = "breach_detected"
	EventVendorActivated  = "vendor_activated"
	EventVendorDeactivated = "vendor_deactivated"
)

// WebhookSubscription represents a customer's registered endpoint.
type WebhookSubscription struct {
	ID        uuid.UUID `db:"id"`
	OrgID     uuid.UUID `db:"org_id"`
	Name      string    `db:"name"`
	URL       string    `db:"url"`
	Secret    string    `db:"secret"`
	Events    []string  `db:"events"`
	IsActive  bool      `db:"is_active"`
	CreatedAt time.Time `db:"created_at"`
	UpdatedAt time.Time `db:"updated_at"`
}

// CreateWebhookInput carries validated input for registering a webhook.
type CreateWebhookInput struct {
	Name   string   `json:"name"   validate:"required,min=1,max=100"`
	URL    string   `json:"url"    validate:"required,url,max=500"`
	Events []string `json:"events" validate:"required,min=1,dive,oneof=risk_score_changed cve_detected ssl_expiring_soon ssl_expired dns_changed breach_detected vendor_activated vendor_deactivated"`
}

// WebhookService manages subscriptions and outbox delivery enqueuing.
type WebhookService struct {
	db  *sqlx.DB
	log *zap.Logger
}

// NewWebhookService creates a WebhookService.
func NewWebhookService(db *sqlx.DB, log *zap.Logger) *WebhookService {
	return &WebhookService{db: db, log: log}
}

// Create registers a new webhook subscription for an org.
// Generates a random HMAC signing secret returned once to the caller.
func (s *WebhookService) Create(ctx context.Context, orgID uuid.UUID, in CreateWebhookInput) (*WebhookSubscription, string, error) {
	secret, err := generateSecret()
	if err != nil {
		return nil, "", fmt.Errorf("generate secret: %w", err)
	}

	const q = `
		INSERT INTO webhook_subscriptions (org_id, name, url, secret, events)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, org_id, name, url, secret, events, is_active, created_at, updated_at`

	var sub WebhookSubscription
	if err := s.db.GetContext(ctx, &sub, q, orgID, in.Name, in.URL, secret, in.Events); err != nil {
		return nil, "", fmt.Errorf("webhook create: %w", err)
	}
	return &sub, secret, nil
}

// List returns all active webhook subscriptions for an org.
func (s *WebhookService) List(ctx context.Context, orgID uuid.UUID) ([]WebhookSubscription, error) {
	const q = `
		SELECT id, org_id, name, url, events, is_active, created_at, updated_at
		FROM   webhook_subscriptions
		WHERE  org_id = $1 AND is_active = TRUE
		ORDER  BY created_at DESC`

	var subs []WebhookSubscription
	if err := s.db.SelectContext(ctx, &subs, q, orgID); err != nil {
		return nil, fmt.Errorf("webhook list: %w", err)
	}
	return subs, nil
}

// Delete deactivates (soft-deletes) a webhook subscription.
func (s *WebhookService) Delete(ctx context.Context, orgID, subID uuid.UUID) error {
	const q = `UPDATE webhook_subscriptions SET is_active = FALSE, updated_at = NOW()
	            WHERE id = $1 AND org_id = $2`
	if _, err := s.db.ExecContext(ctx, q, subID, orgID); err != nil {
		return fmt.Errorf("webhook delete: %w", err)
	}
	return nil
}

// Enqueue fans out an event to all matching active subscriptions for an org.
// Each delivery is inserted as a pending row in webhook_deliveries.
func (s *WebhookService) Enqueue(ctx context.Context, orgID uuid.UUID, eventType string, payload any) error {
	payloadJSON, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal payload: %w", err)
	}

	// Fetch subscriptions that include this event type.
	const q = `
		SELECT id FROM webhook_subscriptions
		WHERE  org_id = $1 AND is_active = TRUE AND $2 = ANY(events)`

	var ids []uuid.UUID
	if err := s.db.SelectContext(ctx, &ids, q, orgID, eventType); err != nil {
		return fmt.Errorf("fetch subscriptions: %w", err)
	}

	if len(ids) == 0 {
		return nil
	}

	const insert = `
		INSERT INTO webhook_deliveries (subscription_id, org_id, event_type, payload)
		VALUES ($1, $2, $3, $4)`

	for _, subID := range ids {
		if _, err := s.db.ExecContext(ctx, insert, subID, orgID, eventType, payloadJSON); err != nil {
			s.log.Error("failed to enqueue webhook delivery",
				zap.String("sub_id", subID.String()),
				zap.Error(err),
			)
		}
	}
	return nil
}

// DeliverPending is called by the webhook worker; it processes up to batchSize
// pending deliveries, attempting HTTP POST to each endpoint.
func (s *WebhookService) DeliverPending(ctx context.Context, batchSize int) error {
	const q = `
		SELECT wd.id, wd.payload, wd.event_type, ws.url, ws.secret, wd.attempt_count
		FROM   webhook_deliveries wd
		JOIN   webhook_subscriptions ws ON ws.id = wd.subscription_id
		WHERE  wd.status IN ('pending', 'retrying')
		  AND  wd.next_attempt_at <= NOW()
		ORDER  BY wd.next_attempt_at ASC
		LIMIT  $1
		FOR UPDATE SKIP LOCKED`

	type row struct {
		ID           uuid.UUID `db:"id"`
		Payload      []byte    `db:"payload"`
		EventType    string    `db:"event_type"`
		URL          string    `db:"url"`
		Secret       string    `db:"secret"`
		AttemptCount int       `db:"attempt_count"`
	}
	var rows []row
	if err := s.db.SelectContext(ctx, &rows, q, batchSize); err != nil {
		return fmt.Errorf("fetch pending: %w", err)
	}

	client := &http.Client{Timeout: 10 * time.Second}

	for _, r := range rows {
		statusCode, deliveryErr := s.deliver(ctx, client, r.URL, r.Secret, r.EventType, r.Payload)

		if deliveryErr == nil {
			s.markDelivered(ctx, r.ID, statusCode)
		} else {
			s.markFailed(ctx, r.ID, r.AttemptCount, statusCode, deliveryErr)
		}
	}
	return nil
}

func (s *WebhookService) deliver(ctx context.Context, client *http.Client, endpoint, secret, eventType string, payload []byte) (int, error) {
	sig := signPayload(secret, payload)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(string(payload)))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-VendorShield-Event", eventType)
	req.Header.Set("X-VendorShield-Signature", "sha256="+sig)

	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return resp.StatusCode, nil
	}
	return resp.StatusCode, fmt.Errorf("endpoint returned %d", resp.StatusCode)
}

func (s *WebhookService) markDelivered(ctx context.Context, id uuid.UUID, code int) {
	const q = `UPDATE webhook_deliveries SET status='delivered', last_status_code=$2,
	            delivered_at=NOW(), last_attempt_at=NOW(), attempt_count=attempt_count+1
	            WHERE id=$1`
	_, _ = s.db.ExecContext(ctx, q, id, code)
}

func (s *WebhookService) markFailed(ctx context.Context, id uuid.UUID, attempts, code int, err error) {
	maxAttempts := 10
	backoff := time.Duration(1<<min(attempts, 6)) * 2 * time.Second // cap at 128s
	nextAttempt := time.Now().Add(backoff)

	status := "retrying"
	if attempts+1 >= maxAttempts {
		status = "failed"
	}

	const q = `UPDATE webhook_deliveries
	            SET status=$2, last_status_code=$3, last_error=$4,
	                last_attempt_at=NOW(), next_attempt_at=$5,
	                attempt_count=attempt_count+1
	            WHERE id=$1`
	_, _ = s.db.ExecContext(ctx, q, id, status, code, err.Error(), nextAttempt)
}

// signPayload computes the HMAC-SHA256 signature for a webhook payload.
func signPayload(secret string, payload []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	return hex.EncodeToString(mac.Sum(nil))
}

// generateSecret creates a 32-byte cryptographically random signing secret.
func generateSecret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
