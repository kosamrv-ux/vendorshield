package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
)

// AlertRepository handles PostgreSQL operations for alert_policies and alerts.
type AlertRepository struct {
	db *sqlx.DB
}

// NewAlertRepository creates a new AlertRepository.
func NewAlertRepository(db *sqlx.DB) *AlertRepository {
	return &AlertRepository{db: db}
}

// ListPolicies returns all alert policies.
// If vendorID is provided, returns both global policies and vendor-specific policies for that vendor.
// If vendorID is nil, returns all policies.
func (r *AlertRepository) ListPolicies(ctx context.Context, vendorID *uuid.UUID) ([]domain.AlertPolicy, error) {
	var (
		rows *sqlx.Rows
		err  error
	)

	if vendorID != nil {
		rows, err = r.db.QueryxContext(ctx, `
			SELECT id, vendor_id, name, policy_type, metric,
			       threshold_value, delta_window_seconds, channels::text AS channels,
			       is_enabled, created_at, updated_at
			FROM alert_policies
			WHERE (vendor_id = $1 OR vendor_id IS NULL)
			  AND is_enabled = TRUE
			ORDER BY vendor_id NULLS FIRST, created_at ASC
		`, *vendorID)
	} else {
		rows, err = r.db.QueryxContext(ctx, `
			SELECT id, vendor_id, name, policy_type, metric,
			       threshold_value, delta_window_seconds, channels::text AS channels,
			       is_enabled, created_at, updated_at
			FROM alert_policies
			ORDER BY vendor_id NULLS FIRST, created_at ASC
		`)
	}
	if err != nil {
		return nil, fmt.Errorf("AlertRepository.ListPolicies: %w", err)
	}
	defer rows.Close()

	var policies []domain.AlertPolicy
	for rows.Next() {
		var p domain.AlertPolicy
		var deltaSeconds *int64
		if err := rows.Scan(
			&p.ID, &p.VendorID, &p.Name, &p.PolicyType, &p.Metric,
			&p.ThresholdValue, &deltaSeconds, &p.ChannelsJSON,
			&p.IsEnabled, &p.CreatedAt, &p.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("AlertRepository.ListPolicies scan: %w", err)
		}
		if deltaSeconds != nil {
			d := time.Duration(*deltaSeconds) * time.Second
			p.DeltaWindow = &d
		}
		if err := p.ParseChannels(); err != nil {
			return nil, fmt.Errorf("AlertRepository.ListPolicies parse channels: %w", err)
		}
		policies = append(policies, p)
	}

	return policies, rows.Err()
}

// CreateAlert inserts a new alert event into the database.
func (r *AlertRepository) CreateAlert(ctx context.Context, a domain.Alert) (*domain.Alert, error) {
	var created domain.Alert
	err := r.db.QueryRowxContext(ctx, `
		INSERT INTO alerts (
			vendor_id, policy_id, severity, status, title, message, trigger_value
		) VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id, vendor_id, policy_id, severity, status,
		          title, message, trigger_value,
		          acknowledged_at, acknowledged_by, ack_note, resolved_at, created_at
	`,
		a.VendorID,
		a.PolicyID,
		string(a.Severity),
		string(a.Status),
		a.Title,
		a.Message,
		a.TriggerValue,
	).StructScan(&created)
	if err != nil {
		return nil, fmt.Errorf("AlertRepository.CreateAlert: %w", err)
	}

	return &created, nil
}

// ListAlerts returns a paginated list of alerts, optionally filtered by vendor and status.
func (r *AlertRepository) ListAlerts(
	ctx context.Context,
	vendorID *uuid.UUID,
	status *domain.AlertStatus,
	page, perPage int,
) ([]domain.Alert, int, error) {
	conditions := []string{}
	args := []interface{}{}

	if vendorID != nil {
		args = append(args, *vendorID)
		conditions = append(conditions, fmt.Sprintf("vendor_id = $%d", len(args)))
	}
	if status != nil {
		args = append(args, string(*status))
		conditions = append(conditions, fmt.Sprintf("status = $%d", len(args)))
	}

	where := ""
	if len(conditions) > 0 {
		where = "WHERE " + joinConditions(conditions)
	}

	var total int
	if err := r.db.QueryRowxContext(ctx,
		fmt.Sprintf("SELECT COUNT(*) FROM alerts %s", where), args...,
	).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("AlertRepository.ListAlerts count: %w", err)
	}

	offset := (page - 1) * perPage
	args = append(args, perPage, offset)

	query := fmt.Sprintf(`
		SELECT id, vendor_id, policy_id, severity, status,
		       title, message, trigger_value,
		       acknowledged_at, acknowledged_by, ack_note, resolved_at, created_at
		FROM alerts
		%s
		ORDER BY created_at DESC
		LIMIT $%d OFFSET $%d
	`, where, len(args)-1, len(args))

	rows, err := r.db.QueryxContext(ctx, query, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("AlertRepository.ListAlerts query: %w", err)
	}
	defer rows.Close()

	var alerts []domain.Alert
	for rows.Next() {
		var a domain.Alert
		if err := rows.StructScan(&a); err != nil {
			return nil, 0, fmt.Errorf("AlertRepository.ListAlerts scan: %w", err)
		}
		alerts = append(alerts, a)
	}

	return alerts, total, rows.Err()
}

// AcknowledgeAlert marks an alert as acknowledged by the given user.
func (r *AlertRepository) AcknowledgeAlert(
	ctx context.Context,
	alertID, userID uuid.UUID,
	note *string,
) (*domain.Alert, error) {
	var a domain.Alert
	err := r.db.QueryRowxContext(ctx, `
		UPDATE alerts
		SET status = 'acknowledged',
		    acknowledged_at = now(),
		    acknowledged_by = $2,
		    ack_note = $3
		WHERE id = $1 AND status = 'open'
		RETURNING id, vendor_id, policy_id, severity, status,
		          title, message, trigger_value,
		          acknowledged_at, acknowledged_by, ack_note, resolved_at, created_at
	`, alertID, userID, note).StructScan(&a)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("AlertRepository.AcknowledgeAlert: %w", err)
	}

	return &a, nil
}

func joinConditions(conditions []string) string {
	result := ""
	for i, c := range conditions {
		if i > 0 {
			result += " AND "
		}
		result += c
	}
	return result
}
