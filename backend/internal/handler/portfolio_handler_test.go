package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
)

// stubPortfolioVendorRepo implements PortfolioVendorRepo in memory.
type stubPortfolioVendorRepo struct {
	vendors []domain.Vendor
}

func (r *stubPortfolioVendorRepo) ListVendors(_ context.Context, _ domain.VendorFilter) ([]domain.Vendor, int, error) {
	return r.vendors, len(r.vendors), nil
}

// stubPortfolioScoreRepo implements PortfolioScoreRepo in memory.
type stubPortfolioScoreRepo struct {
	scores map[uuid.UUID]*domain.RiskScore
}

func (r *stubPortfolioScoreRepo) GetLatestScore(_ context.Context, vendorID uuid.UUID) (*domain.RiskScore, error) {
	score, ok := r.scores[vendorID]
	if !ok {
		return nil, nil
	}
	return score, nil
}

func makeTestVendors() []domain.Vendor {
	ids := []uuid.UUID{uuid.New(), uuid.New(), uuid.New()}
	return []domain.Vendor{
		{ID: ids[0], Name: "Acme Corp", Tier: domain.VendorTierCritical, IsActive: true, CreatedAt: time.Now()},
		{ID: ids[1], Name: "Beta Inc", Tier: domain.VendorTierImportant, IsActive: true, CreatedAt: time.Now()},
		{ID: ids[2], Name: "Gamma LLC", Tier: domain.VendorTierStandard, IsActive: true, CreatedAt: time.Now()},
	}
}

func TestPortfolioGetSummary_OK(t *testing.T) {
	vendors := makeTestVendors()

	s1 := 20.0 // low
	s2 := 55.0 // high
	s3 := 85.0 // critical

	scores := map[uuid.UUID]*domain.RiskScore{
		vendors[0].ID: {VendorID: vendors[0].ID, Score: s1, ComputedAt: time.Now()},
		vendors[1].ID: {VendorID: vendors[1].ID, Score: s2, ComputedAt: time.Now()},
		vendors[2].ID: {VendorID: vendors[2].ID, Score: s3, ComputedAt: time.Now()},
	}

	h := NewPortfolioHandler(
		&stubPortfolioVendorRepo{vendors: vendors},
		&stubPortfolioScoreRepo{scores: scores},
		noopLogger(),
	)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/portfolio/summary", nil)
	rr := httptest.NewRecorder()

	h.GetSummary(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}

	var resp PortfolioSummary
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}

	if resp.ActiveVendors != 3 {
		t.Errorf("expected 3 active vendors, got %d", resp.ActiveVendors)
	}
	if resp.UnscoredVendors != 0 {
		t.Errorf("expected 0 unscored vendors, got %d", resp.UnscoredVendors)
	}
	if resp.HighRiskVendors != 1 {
		t.Errorf("expected 1 high risk vendor (score>=75), got %d", resp.HighRiskVendors)
	}
	if resp.RiskDistribution.Low != 1 {
		t.Errorf("expected 1 low risk vendor, got %d", resp.RiskDistribution.Low)
	}
	if resp.RiskDistribution.Critical != 1 {
		t.Errorf("expected 1 critical risk vendor, got %d", resp.RiskDistribution.Critical)
	}
}

func TestPortfolioGetSummary_UnscoredVendors(t *testing.T) {
	vendors := makeTestVendors()

	h := NewPortfolioHandler(
		&stubPortfolioVendorRepo{vendors: vendors},
		&stubPortfolioScoreRepo{scores: map[uuid.UUID]*domain.RiskScore{}},
		noopLogger(),
	)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/portfolio/summary", nil)
	rr := httptest.NewRecorder()

	h.GetSummary(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}

	var resp PortfolioSummary
	_ = json.Unmarshal(rr.Body.Bytes(), &resp)

	if resp.UnscoredVendors != 3 {
		t.Errorf("expected 3 unscored vendors, got %d", resp.UnscoredVendors)
	}
	if resp.AverageScore != 0.0 {
		t.Errorf("expected average score 0 for all unscored, got %f", resp.AverageScore)
	}
}

func TestPortfolioGetSummary_AverageScoreCalculation(t *testing.T) {
	vendors := makeTestVendors()[:2]

	scores := map[uuid.UUID]*domain.RiskScore{
		vendors[0].ID: {Score: 40.0},
		vendors[1].ID: {Score: 60.0},
	}

	h := NewPortfolioHandler(
		&stubPortfolioVendorRepo{vendors: vendors},
		&stubPortfolioScoreRepo{scores: scores},
		noopLogger(),
	)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/portfolio/summary", nil)
	rr := httptest.NewRecorder()
	h.GetSummary(rr, req)

	var resp PortfolioSummary
	_ = json.Unmarshal(rr.Body.Bytes(), &resp)

	expectedAvg := 50.0
	if resp.AverageScore != expectedAvg {
		t.Errorf("expected average score %f, got %f", expectedAvg, resp.AverageScore)
	}
}
