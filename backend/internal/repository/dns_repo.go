package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"github.com/google/uuid"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
)

// DNSRepository fetches and writes DNS records in ClickHouse.
type DNSRepository struct {
	ch driver.Conn
}

// NewDNSRepository creates a new DNSRepository.
func NewDNSRepository(ch driver.Conn) *DNSRepository {
	return &DNSRepository{ch: ch}
}

// GetLatestDNSRecords returns the most recent DNS record for each domain/type combination.
func (r *DNSRepository) GetLatestDNSRecords(ctx context.Context, vendorID uuid.UUID) ([]domain.DnsRecord, error) {
	rows, err := r.ch.Query(ctx, `
		SELECT vendor_id, domain, record_type, record_value, ttl, is_change, previous_value, scanned_at
		FROM dns_records
		WHERE vendor_id = $1
		  AND scanned_at = (
		      SELECT max(scanned_at)
		      FROM dns_records AS dr2
		      WHERE dr2.vendor_id = $1
		        AND dr2.domain = dns_records.domain
		        AND dr2.record_type = dns_records.record_type
		  )
		ORDER BY domain, record_type
	`, vendorID)
	if err != nil {
		return nil, fmt.Errorf("DNSRepository.GetLatestDNSRecords: %w", err)
	}
	defer rows.Close()

	return scanDNSRows(rows)
}

// GetDNSChanges returns DNS records that represent changes within the time window.
func (r *DNSRepository) GetDNSChanges(ctx context.Context, vendorID uuid.UUID, since time.Time) ([]domain.DnsRecord, error) {
	rows, err := r.ch.Query(ctx, `
		SELECT vendor_id, domain, record_type, record_value, ttl, is_change, previous_value, scanned_at
		FROM dns_records
		WHERE vendor_id = $1
		  AND is_change = true
		  AND scanned_at >= $2
		ORDER BY scanned_at DESC
	`, vendorID, since)
	if err != nil {
		return nil, fmt.Errorf("DNSRepository.GetDNSChanges: %w", err)
	}
	defer rows.Close()

	return scanDNSRows(rows)
}

// WriteRecord inserts a DNS record observation into ClickHouse.
func (r *DNSRepository) WriteRecord(ctx context.Context, rec domain.DnsRecord) error {
	return r.ch.Exec(ctx, `
		INSERT INTO dns_records
		  (vendor_id, domain, record_type, record_value, ttl, is_change, previous_value, scanned_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
	`,
		rec.VendorID, rec.Domain, rec.RecordType, rec.RecordValue,
		rec.TTL, rec.IsChange, rec.PreviousValue,
		rec.ScannedAt.Truncate(time.Second),
	)
}

func scanDNSRows(rows driver.Rows) ([]domain.DnsRecord, error) {
	var records []domain.DnsRecord
	for rows.Next() {
		var rec domain.DnsRecord
		if err := rows.Scan(
			&rec.VendorID, &rec.Domain, &rec.RecordType, &rec.RecordValue,
			&rec.TTL, &rec.IsChange, &rec.PreviousValue, &rec.ScannedAt,
		); err != nil {
			return nil, fmt.Errorf("scanDNSRows: %w", err)
		}
		records = append(records, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("scanDNSRows rows: %w", err)
	}
	return records, nil
}
