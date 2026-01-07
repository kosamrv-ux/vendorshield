package handler

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
)

// SSLRepository fetches SSL certificate observations from ClickHouse.
type SSLRepository interface {
	GetLatestSSLCerts(ctx context.Context, vendorID uuid.UUID) ([]domain.SslCert, error)
}

// SSLHandler exposes SSL certificate monitoring endpoints.
type SSLHandler struct {
	repo SSLRepository
	log  *zap.Logger
}

// NewSSLHandler creates a new SSLHandler.
func NewSSLHandler(repo SSLRepository, log *zap.Logger) *SSLHandler {
	return &SSLHandler{repo: repo, log: log}
}

// SSLSummary aggregates certificate health across all hostnames for a vendor.
type SSLSummary struct {
	VendorID       string           `json:"vendor_id"`
	ScannedAt      time.Time        `json:"scanned_at"`
	TotalCerts     int              `json:"total_certs"`
	Expired        int              `json:"expired"`
	ExpiringSoon   int              `json:"expiring_soon"`   // < 30 days
	ExpiringCritical int            `json:"expiring_critical"` // < 14 days
	SelfSigned     int              `json:"self_signed"`
	ChainInvalid   int              `json:"chain_invalid"`
	WeakTLS        int              `json:"weak_tls"` // TLSv1.0 or TLSv1.1
	Certificates   []domain.SslCert `json:"certificates"`
}

// GetSSLSummary handles GET /api/v1/vendors/{id}/ssl
func (h *SSLHandler) GetSSLSummary(w http.ResponseWriter, r *http.Request) {
	vendorID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_ID", "vendor id must be a valid UUID")
		return
	}

	certs, err := h.repo.GetLatestSSLCerts(r.Context(), vendorID)
	if err != nil {
		h.log.Error("GetSSLSummary: fetch failed",
			zap.Error(err), zap.String("vendor_id", vendorID.String()))
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "could not retrieve SSL data")
		return
	}

	summary := SSLSummary{
		VendorID:     vendorID.String(),
		ScannedAt:    time.Now().UTC(),
		TotalCerts:   len(certs),
		Certificates: certs,
	}

	for _, c := range certs {
		switch {
		case c.DaysUntilExpiry <= 0:
			summary.Expired++
		case c.DaysUntilExpiry <= 14:
			summary.ExpiringCritical++
		case c.DaysUntilExpiry <= 30:
			summary.ExpiringSoon++
		}
		if c.IsSelfSigned {
			summary.SelfSigned++
		}
		if !c.ChainValid {
			summary.ChainInvalid++
		}
		if c.TLSVersion == "TLSv1.0" || c.TLSVersion == "TLSv1.1" {
			summary.WeakTLS++
		}
	}

	writeJSON(w, http.StatusOK, summary)
}
