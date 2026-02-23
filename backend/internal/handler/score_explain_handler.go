package handler

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
	"github.com/kosamrv-ux/vendorshield/internal/service"
)

// ScoreExplainScoreRepo fetches signals needed to explain a score.
type ScoreExplainScoreRepo interface {
	GetLatestScore(ctx context.Context, vendorID uuid.UUID) (*domain.RiskScore, error)
	CountCVEsBySeverity(ctx context.Context, vendorID uuid.UUID, since time.Time) (map[string]int, error)
}

// ScoreExplainSSLRepo fetches SSL certs for score explanation.
type ScoreExplainSSLRepo interface {
	GetLatestSSLCerts(ctx context.Context, vendorID uuid.UUID) ([]domain.SslCert, error)
}

// ScoreExplainDNSRepo fetches DNS changes for score explanation.
type ScoreExplainDNSRepo interface {
	GetDNSChanges(ctx context.Context, vendorID uuid.UUID, since time.Time) ([]domain.DnsRecord, error)
}

// ScoreExplainBreachRepo fetches breach events for score explanation.
type ScoreExplainBreachRepo interface {
	GetBreachEvents(ctx context.Context, vendorID uuid.UUID) ([]domain.BreachEvent, error)
}

// ScoreExplainHandler handles the score explanation endpoint.
type ScoreExplainHandler struct {
	scores  ScoreExplainScoreRepo
	ssl     ScoreExplainSSLRepo
	dns     ScoreExplainDNSRepo
	breaches ScoreExplainBreachRepo
	engine  *service.ScoreEngine
	log     *zap.Logger
}

// NewScoreExplainHandler creates a new ScoreExplainHandler.
func NewScoreExplainHandler(
	scores ScoreExplainScoreRepo,
	ssl ScoreExplainSSLRepo,
	dns ScoreExplainDNSRepo,
	breaches ScoreExplainBreachRepo,
	log *zap.Logger,
) *ScoreExplainHandler {
	return &ScoreExplainHandler{
		scores:  scores,
		ssl:     ssl,
		dns:     dns,
		breaches: breaches,
		engine:  service.DefaultScoreEngine(),
		log:     log,
	}
}

// ExplainScore handles GET /api/v1/vendors/{id}/score/explain
// Returns the weighted contribution of each risk signal to the composite score.
func (h *ScoreExplainHandler) ExplainScore(w http.ResponseWriter, r *http.Request) {
	vendorID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_ID", "vendor id must be a valid UUID")
		return
	}

	cveLookback := time.Now().UTC().Add(-90 * 24 * time.Hour)
	dnsLookback := time.Now().UTC().Add(-7 * 24 * time.Hour)

	cveCounts, _ := h.scores.CountCVEsBySeverity(r.Context(), vendorID, cveLookback)
	sslCerts, _ := h.ssl.GetLatestSSLCerts(r.Context(), vendorID)
	dnsChanges, _ := h.dns.GetDNSChanges(r.Context(), vendorID, dnsLookback)
	breachEvents, _ := h.breaches.GetBreachEvents(r.Context(), vendorID)

	input := service.ScoreInput{
		CVECounts:    cveCounts,
		SSLCerts:     sslCerts,
		DNSChanges:   dnsChanges,
		BreachEvents: breachEvents,
	}

	out := h.engine.Compute(input)
	explanation := h.engine.ExplainScore(out)

	// Add signal counts for additional context
	explanation["signal_counts"] = map[string]any{
		"cve_counts":        cveCounts,
		"ssl_certs":         len(sslCerts),
		"dns_changes_7d":    len(dnsChanges),
		"breach_events":     len(breachEvents),
		"critical_cve_count": out.CriticalCVECount,
		"high_cve_count":     out.HighCVECount,
	}

	h.log.Info("score explained",
		zap.String("vendor_id", vendorID.String()),
		zap.Float64("composite", out.Composite),
	)

	writeJSON(w, http.StatusOK, explanation)
}
