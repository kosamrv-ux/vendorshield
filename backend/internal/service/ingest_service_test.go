package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
	"github.com/kosamrv-ux/vendorshield/internal/service"
)

// ── Scan writer stub ──────────────────────────────────────────────────────────

type memScanWriter struct {
	results  []domain.ScanResult
	writeErr error
}

func (m *memScanWriter) WriteScanResult(_ context.Context, sr domain.ScanResult) error {
	if m.writeErr != nil {
		return m.writeErr
	}
	m.results = append(m.results, sr)
	return nil
}

// ── Full score repo stub (implements ScoreRepository) ─────────────────────────

type ingestScoreRepo struct {
	latestScore *domain.RiskScore
}

func (r *ingestScoreRepo) GetLatestScore(_ context.Context, _ uuid.UUID) (*domain.RiskScore, error) {
	return r.latestScore, nil
}

func (r *ingestScoreRepo) WriteScore(_ context.Context, score domain.RiskScore) error {
	r.latestScore = &score
	return nil
}

func (r *ingestScoreRepo) GetScoreHistory(
	_ context.Context,
	_ uuid.UUID,
	_, _ time.Time,
	_ string,
) ([]domain.ScoreHistoryPoint, error) {
	return nil, nil
}

func (r *ingestScoreRepo) CountCVEsBySeverity(
	_ context.Context,
	_ uuid.UUID,
	_ time.Time,
) (map[string]int, error) {
	return map[string]int{}, nil
}

func (r *ingestScoreRepo) GetRecentCVEs(
	_ context.Context,
	_ uuid.UUID,
	_ time.Time,
) ([]domain.CveRecord, error) {
	return nil, nil
}

// ── Vendor repo stub ──────────────────────────────────────────────────────────

type memVendorRepoForIngest struct{}

func (m *memVendorRepoForIngest) GetByID(_ context.Context, _ uuid.UUID) (*domain.Vendor, error) {
	return &domain.Vendor{ID: uuid.New(), Name: "Test", PrimaryDomain: "test.example.com"}, nil
}

func (m *memVendorRepoForIngest) List(_ context.Context, _ domain.VendorFilter) ([]domain.Vendor, int, error) {
	return nil, 0, nil
}

func (m *memVendorRepoForIngest) Create(_ context.Context, _ domain.Vendor) (*domain.Vendor, error) {
	return nil, nil
}

func (m *memVendorRepoForIngest) Update(_ context.Context, _ uuid.UUID, _ domain.UpdateVendorInput) (*domain.Vendor, error) {
	return nil, nil
}

func (m *memVendorRepoForIngest) SoftDelete(_ context.Context, _ uuid.UUID) error { return nil }

func (m *memVendorRepoForIngest) GetBySlug(_ context.Context, _ string) (*domain.Vendor, error) {
	return nil, nil
}

func (m *memVendorRepoForIngest) ListActiveDomains(_ context.Context) ([]string, error) {
	return []string{"test.example.com"}, nil
}

// ── Tests ─────────────────────────────────────────────────────────────────────

func buildIngestService(sw *memScanWriter) *service.IngestService {
	scoreRepo := &ingestScoreRepo{}
	scoreSvc := service.NewScoreService(scoreRepo, nil, zap.NewNop())
	alertRepo := &memAlertRepo{}
	alertSvc := service.NewAlertService(alertRepo, zap.NewNop())
	vendorRepo := &memVendorRepoForIngest{}

	return service.NewIngestService(sw, scoreSvc, alertSvc, vendorRepo, zap.NewNop())
}

func TestIngestService_WriteScanResult_Persists(t *testing.T) {
	sw := &memScanWriter{}
	svc := buildIngestService(sw)

	vid := uuid.New()
	sr := domain.ScanResult{
		ID:          uuid.New(),
		VendorID:    vid,
		CrawlerType: domain.CrawlerTypeCVE,
		Status:      domain.CrawlerStatusSuccess,
		ScannedAt:   time.Now(),
	}

	if err := svc.WriteScanResult(context.Background(), sr); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(sw.results) != 1 {
		t.Errorf("expected 1 persisted result, got %d", len(sw.results))
	}
	if sw.results[0].VendorID != vid {
		t.Errorf("persisted vendor ID = %v, want %v", sw.results[0].VendorID, vid)
	}
}

func TestIngestService_WriteScanResult_PropagatesError(t *testing.T) {
	sw := &memScanWriter{writeErr: errNotFoundStub}
	svc := buildIngestService(sw)

	err := svc.WriteScanResult(context.Background(), domain.ScanResult{})
	if err == nil {
		t.Fatal("expected error propagated from scan writer, got nil")
	}
}

func TestIngestService_WriteScanResult_MultipleResults(t *testing.T) {
	sw := &memScanWriter{}
	svc := buildIngestService(sw)

	vid := uuid.New()

	for i := 0; i < 3; i++ {
		sr := domain.ScanResult{
			ID:          uuid.New(),
			VendorID:    vid,
			CrawlerType: domain.CrawlerTypeDNS,
			Status:      domain.CrawlerStatusSuccess,
			ScannedAt:   time.Now().Add(-time.Duration(i) * time.Hour),
		}
		if err := svc.WriteScanResult(context.Background(), sr); err != nil {
			t.Fatalf("iteration %d: unexpected error: %v", i, err)
		}
	}

	if len(sw.results) != 3 {
		t.Errorf("expected 3 persisted results, got %d", len(sw.results))
	}
}

func TestIngestService_WriteScanResult_PreservesFields(t *testing.T) {
	sw := &memScanWriter{}
	svc := buildIngestService(sw)

	vid := uuid.New()
	ts := time.Now().UTC().Truncate(time.Second)
	sr := domain.ScanResult{
		ID:          uuid.New(),
		VendorID:    vid,
		CrawlerType: domain.CrawlerTypeSSL,
		Status:      domain.CrawlerStatusFailed,
		ScannedAt:   ts,
	}

	_ = svc.WriteScanResult(context.Background(), sr)

	got := sw.results[0]
	if got.CrawlerType != domain.CrawlerTypeSSL {
		t.Errorf("crawler type = %q, want ssl", got.CrawlerType)
	}
	if got.Status != domain.CrawlerStatusFailed {
		t.Errorf("status = %q, want failed", got.Status)
	}
}
