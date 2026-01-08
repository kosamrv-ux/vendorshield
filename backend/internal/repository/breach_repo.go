package repository

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
)

// BreachRepository handles persistence for breach events.
type BreachRepository struct {
	db *sqlx.DB
}

// NewBreachRepository creates a new BreachRepository.
func NewBreachRepository(db *sqlx.DB) *BreachRepository {
	return &BreachRepository{db: db}
}

// GetBreachEvents returns all breach events for a vendor, newest first.
func (r *BreachRepository) GetBreachEvents(ctx context.Context, vendorID uuid.UUID) ([]domain.BreachEvent, error) {
	rows, err := r.db.QueryxContext(ctx, `
		SELECT id, vendor_id, source_url, breach_date, disclosed_at,
		       record_count, data_types, severity, raw_summary, created_at
		FROM breach_events
		WHERE vendor_id = $1
		ORDER BY disclosed_at DESC
	`, vendorID)
	if err != nil {
		return nil, fmt.Errorf("BreachRepository.GetBreachEvents: %w", err)
	}
	defer rows.Close()

	var events []domain.BreachEvent
	for rows.Next() {
		var e domain.BreachEvent
		var dataTypes pq.StringArray
		if err := rows.Scan(
			&e.ID, &e.VendorID, &e.SourceURL, &e.BreachDate, &e.DisclosedAt,
			&e.RecordCount, &dataTypes, &e.Severity, &e.RawSummary, &e.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("BreachRepository.GetBreachEvents scan: %w", err)
		}
		e.DataTypes = []string(dataTypes)
		events = append(events, e)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("BreachRepository.GetBreachEvents rows: %w", err)
	}

	return events, nil
}

// CreateBreachEvent inserts a new breach event. Called by the breach crawler ingest path.
func (r *BreachRepository) CreateBreachEvent(ctx context.Context, e domain.BreachEvent) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO breach_events
		  (id, vendor_id, source_url, breach_date, disclosed_at,
		   record_count, data_types, severity, raw_summary)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (vendor_id, source_url) DO NOTHING
	`,
		e.ID, e.VendorID, e.SourceURL, e.BreachDate, e.DisclosedAt,
		e.RecordCount, pq.Array(e.DataTypes), e.Severity, e.RawSummary,
	)
	if err != nil {
		return fmt.Errorf("BreachRepository.CreateBreachEvent: %w", err)
	}

	return nil
}
