package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"github.com/google/uuid"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
)

// SSLRepository fetches SSL certificate data from ClickHouse.
type SSLRepository struct {
	ch driver.Conn
}

// NewSSLRepository creates a new SSLRepository.
func NewSSLRepository(ch driver.Conn) *SSLRepository {
	return &SSLRepository{ch: ch}
}

// GetLatestSSLCerts returns the most recent certificate observation for each
// hostname/port combination for the given vendor.
func (r *SSLRepository) GetLatestSSLCerts(ctx context.Context, vendorID uuid.UUID) ([]domain.SslCert, error) {
	query := `
		SELECT
			vendor_id, hostname, port, serial_number, subject_cn, issuer_org,
			not_before, not_after,
			toInt32(dateDiff('day', now(), not_after)) AS days_until_expiry,
			signature_alg, is_self_signed, chain_valid, chain_error,
			tls_version, scanned_at
		FROM ssl_certs
		WHERE vendor_id = $1
		  AND scanned_at = (
		      SELECT max(scanned_at)
		      FROM ssl_certs
		      WHERE vendor_id = $1 AND hostname = ssl_certs.hostname AND port = ssl_certs.port
		  )
		ORDER BY hostname, port
	`

	rows, err := r.ch.Query(ctx, query, vendorID)
	if err != nil {
		return nil, fmt.Errorf("SSLRepository.GetLatestSSLCerts: %w", err)
	}
	defer rows.Close()

	var certs []domain.SslCert
	for rows.Next() {
		var c domain.SslCert
		if err := rows.Scan(
			&c.VendorID, &c.Hostname, &c.Port, &c.SerialNumber, &c.SubjectCN, &c.IssuerOrg,
			&c.NotBefore, &c.NotAfter, &c.DaysUntilExpiry,
			&c.SignatureAlg, &c.IsSelfSigned, &c.ChainValid, &c.ChainError,
			&c.TLSVersion, &c.ScannedAt,
		); err != nil {
			return nil, fmt.Errorf("SSLRepository.GetLatestSSLCerts scan: %w", err)
		}
		certs = append(certs, c)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("SSLRepository.GetLatestSSLCerts rows: %w", err)
	}

	return certs, nil
}

// WriteCert inserts an SSL certificate observation into ClickHouse.
func (r *SSLRepository) WriteCert(ctx context.Context, c domain.SslCert) error {
	return r.ch.Exec(ctx, `
		INSERT INTO ssl_certs
		  (vendor_id, hostname, port, serial_number, subject_cn, issuer_org,
		   not_before, not_after, days_until_expiry, signature_alg,
		   is_self_signed, chain_valid, chain_error, tls_version, scanned_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)
	`,
		c.VendorID, c.Hostname, c.Port, c.SerialNumber, c.SubjectCN, c.IssuerOrg,
		c.NotBefore, c.NotAfter, c.DaysUntilExpiry, c.SignatureAlg,
		c.IsSelfSigned, c.ChainValid, c.ChainError, c.TLSVersion,
		c.ScannedAt.Truncate(time.Second),
	)
}
