// Package repository — AuditRepository writes audit events to PostgreSQL.
// The audit_log table (migration 000007) is append-only — the application
// role has INSERT/SELECT only, no DELETE/UPDATE.
package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"

	"github.com/kosamrv-ux/vendorshield/internal/middleware"
)

// AuditRepository persists audit events to the audit_log table.
type AuditRepository struct {
	db *sqlx.DB
}

// NewAuditRepository creates a new AuditRepository.
func NewAuditRepository(db *sqlx.DB) *AuditRepository {
	return &AuditRepository{db: db}
}

// auditRow is the database representation of an AuditEvent.
type auditRow struct {
	ID            uuid.UUID       `db:"id"`
	EventID       uuid.UUID       `db:"event_id"`
	Timestamp     time.Time       `db:"timestamp"`
	ActorUserID   *uuid.UUID      `db:"actor_user_id"`
	ActorEmail    *string         `db:"actor_email"`
	ActorRole     *string         `db:"actor_role"`
	ActorService  *string         `db:"actor_service"`
	Action        string          `db:"action"`
	ResourceType  string          `db:"resource_type"`
	ResourceID    *string         `db:"resource_id"`
	ResourceName  *string         `db:"resource_name"`
	Outcome       string          `db:"outcome"`
	StatusCode    *int            `db:"status_code"`
	RequestID     *string         `db:"request_id"`
	IPAddress     *string         `db:"ip_address"`
	UserAgent     *string         `db:"user_agent"`
	Details       json.RawMessage `db:"details"`
	CreatedAt     time.Time       `db:"created_at"`
}

// Write persists an AuditEvent to the audit_log table.
// Uses INSERT ... ON CONFLICT DO NOTHING on event_id to make it idempotent —
// retries from the audit middleware will not produce duplicate rows.
func (r *AuditRepository) Write(ctx context.Context, event middleware.AuditEvent) error {
	row, err := toAuditRow(event)
	if err != nil {
		return fmt.Errorf("AuditRepository.Write: build row: %w", err)
	}

	detailsJSON, err := json.Marshal(event.Details)
	if err != nil {
		return fmt.Errorf("AuditRepository.Write: marshal details: %w", err)
	}

	_, err = r.db.ExecContext(ctx, `
		INSERT INTO audit_log (
			event_id, timestamp,
			actor_user_id, actor_email, actor_role, actor_service,
			action,
			resource_type, resource_id, resource_name,
			outcome, status_code, request_id, ip_address, user_agent, details
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8, $9, $10,
			$11, $12, $13, $14::inet, $15, $16
		)
		ON CONFLICT (event_id) DO NOTHING
	`,
		row.EventID,
		row.Timestamp,
		row.ActorUserID,
		row.ActorEmail,
		row.ActorRole,
		row.ActorService,
		row.Action,
		row.ResourceType,
		row.ResourceID,
		row.ResourceName,
		row.Outcome,
		row.StatusCode,
		row.RequestID,
		row.IPAddress,
		row.UserAgent,
		detailsJSON,
	)
	if err != nil {
		return fmt.Errorf("AuditRepository.Write: insert: %w", err)
	}

	return nil
}

// ListByActor returns audit events for a given user ID, newest first.
// Used by compliance exports and admin investigation tools.
func (r *AuditRepository) ListByActor(
	ctx context.Context,
	userID uuid.UUID,
	from, to time.Time,
	limit int,
) ([]middleware.AuditEvent, error) {
	rows, err := r.db.QueryxContext(ctx, `
		SELECT event_id, timestamp,
		       actor_user_id, actor_email, actor_role, actor_service,
		       action, resource_type, resource_id, resource_name,
		       outcome, status_code, request_id, ip_address::text, user_agent, details
		FROM audit_log
		WHERE actor_user_id = $1
		  AND timestamp >= $2
		  AND timestamp <  $3
		ORDER BY timestamp DESC
		LIMIT $4
	`, userID, from, to, limit)
	if err != nil {
		return nil, fmt.Errorf("AuditRepository.ListByActor: %w", err)
	}
	defer rows.Close()

	return scanAuditRows(rows)
}

// ListByResource returns audit events for a specific resource, newest first.
func (r *AuditRepository) ListByResource(
	ctx context.Context,
	resourceType, resourceID string,
	limit int,
) ([]middleware.AuditEvent, error) {
	rows, err := r.db.QueryxContext(ctx, `
		SELECT event_id, timestamp,
		       actor_user_id, actor_email, actor_role, actor_service,
		       action, resource_type, resource_id, resource_name,
		       outcome, status_code, request_id, ip_address::text, user_agent, details
		FROM audit_log
		WHERE resource_type = $1 AND resource_id = $2
		ORDER BY timestamp DESC
		LIMIT $3
	`, resourceType, resourceID, limit)
	if err != nil {
		return nil, fmt.Errorf("AuditRepository.ListByResource: %w", err)
	}
	defer rows.Close()

	return scanAuditRows(rows)
}

// ── helpers ───────────────────────────────────────────────────────────────────

func toAuditRow(event middleware.AuditEvent) (*auditRow, error) {
	row := &auditRow{
		Timestamp:    event.Timestamp,
		Action:       event.Action,
		ResourceType: event.Resource.Type,
		Outcome:      event.Outcome,
	}

	// Parse event_id as UUID.
	eid, err := uuid.Parse(event.EventID)
	if err != nil {
		return nil, fmt.Errorf("invalid event_id %q: %w", event.EventID, err)
	}
	row.EventID = eid

	// Actor fields.
	if event.Actor.UserID != "" {
		uid, err := uuid.Parse(event.Actor.UserID)
		if err == nil {
			row.ActorUserID = &uid
		}
	}
	if event.Actor.Email != "" {
		row.ActorEmail = &event.Actor.Email
	}
	if event.Actor.Role != "" {
		row.ActorRole = &event.Actor.Role
	}
	if event.Actor.Service != "" {
		row.ActorService = &event.Actor.Service
	}

	// Resource fields.
	if event.Resource.ID != "" {
		row.ResourceID = &event.Resource.ID
	}
	if event.Resource.Name != "" {
		row.ResourceName = &event.Resource.Name
	}

	// Optional fields.
	if event.StatusCode != 0 {
		row.StatusCode = &event.StatusCode
	}
	if event.RequestID != "" {
		row.RequestID = &event.RequestID
	}
	if event.UserAgent != "" {
		row.UserAgent = &event.UserAgent
	}

	// Validate IP address before storing.
	if event.IPAddress != "" {
		if ip := net.ParseIP(event.IPAddress); ip != nil {
			row.IPAddress = &event.IPAddress
		}
	}

	return row, nil
}

func scanAuditRows(rows *sqlx.Rows) ([]middleware.AuditEvent, error) {
	var events []middleware.AuditEvent

	for rows.Next() {
		var r struct {
			EventID      string          `db:"event_id"`
			Timestamp    time.Time       `db:"timestamp"`
			ActorUserID  *string         `db:"actor_user_id"`
			ActorEmail   *string         `db:"actor_email"`
			ActorRole    *string         `db:"actor_role"`
			ActorService *string         `db:"actor_service"`
			Action       string          `db:"action"`
			ResourceType string          `db:"resource_type"`
			ResourceID   *string         `db:"resource_id"`
			ResourceName *string         `db:"resource_name"`
			Outcome      string          `db:"outcome"`
			StatusCode   *int            `db:"status_code"`
			RequestID    *string         `db:"request_id"`
			IPAddress    *string         `db:"ip_address"`
			UserAgent    *string         `db:"user_agent"`
			Details      json.RawMessage `db:"details"`
		}

		if err := rows.StructScan(&r); err != nil {
			return nil, fmt.Errorf("audit row scan: %w", err)
		}

		event := middleware.AuditEvent{
			EventID:   r.EventID,
			Timestamp: r.Timestamp,
			Action:    r.Action,
			Resource: middleware.AuditResource{
				Type: r.ResourceType,
			},
			Outcome: r.Outcome,
		}

		if r.ActorUserID != nil {
			event.Actor.UserID = *r.ActorUserID
		}
		if r.ActorEmail != nil {
			event.Actor.Email = *r.ActorEmail
		}
		if r.ActorRole != nil {
			event.Actor.Role = *r.ActorRole
		}
		if r.ActorService != nil {
			event.Actor.Service = *r.ActorService
		}
		if r.ResourceID != nil {
			event.Resource.ID = *r.ResourceID
		}
		if r.ResourceName != nil {
			event.Resource.Name = *r.ResourceName
		}
		if r.StatusCode != nil {
			event.StatusCode = *r.StatusCode
		}
		if r.RequestID != nil {
			event.RequestID = *r.RequestID
		}
		if r.IPAddress != nil {
			event.IPAddress = *r.IPAddress
		}
		if r.UserAgent != nil {
			event.UserAgent = *r.UserAgent
		}

		// Unmarshal details.
		if len(r.Details) > 0 {
			var details map[string]interface{}
			if err := json.Unmarshal(r.Details, &details); err == nil {
				event.Details = details
			}
		}

		events = append(events, event)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("audit rows error: %w", err)
	}

	return events, nil
}

// Ensure sql.ErrNoRows is imported for potential use in Get methods.
var _ = sql.ErrNoRows
