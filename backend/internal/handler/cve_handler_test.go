package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
)

// stubCVERepo implements CVERepository with in-memory data.
type stubCVERepo struct {
	cves   []domain.CveRecord
	counts map[string]int
	err    error
}

func (r *stubCVERepo) GetRecentCVEs(_ context.Context, _ uuid.UUID, _ time.Time) ([]domain.CveRecord, error) {
	if r.err != nil {
		return nil, r.err
	}
	return r.cves, nil
}

func (r *stubCVERepo) CountCVEsBySeverity(_ context.Context, _ uuid.UUID, _ time.Time) (map[string]int, error) {
	if r.err != nil {
		return nil, r.err
	}
	return r.counts, nil
}

func makeCVERecord(severity string, hasExploit, hasPatch bool) domain.CveRecord {
	return domain.CveRecord{
		CveID:          fmt.Sprintf("CVE-2025-%04d", len(severity)),
		VendorID:       uuid.New(),
		Severity:       severity,
		CVSSScore:      8.5,
		HasExploit:     hasExploit,
		PatchAvailable: hasPatch,
		PublishedAt:    time.Now().UTC().Add(-7 * 24 * time.Hour),
	}
}

func TestCVEHandler_ListVendorCVEs_OK(t *testing.T) {
	cves := []domain.CveRecord{
		makeCVERecord("CRITICAL", true, false),
		makeCVERecord("HIGH", false, true),
		makeCVERecord("MEDIUM", false, false),
	}

	repo := &stubCVERepo{
		cves: cves,
		counts: map[string]int{
			"CRITICAL": 1,
			"HIGH":     1,
			"MEDIUM":   1,
		},
	}

	h := NewCVEHandler(repo, noopLogger())
	vendorID := uuid.New()

	r := chi.NewRouter()
	r.Get("/vendors/{id}/cves", h.ListVendorCVEs)

	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/vendors/%s/cves", vendorID), nil)
	rr := httptest.NewRecorder()
	r.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}

	var resp CVEExposureResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}

	if resp.TotalCount != 3 {
		t.Errorf("expected 3 CVEs, got %d", resp.TotalCount)
	}
	if resp.WithExploit != 1 {
		t.Errorf("expected 1 with exploit, got %d", resp.WithExploit)
	}
	if resp.WithPatch != 1 {
		t.Errorf("expected 1 with patch, got %d", resp.WithPatch)
	}
}

func TestCVEHandler_ListVendorCVEs_InvalidID(t *testing.T) {
	h := NewCVEHandler(&stubCVERepo{}, noopLogger())

	r := chi.NewRouter()
	r.Get("/vendors/{id}/cves", h.ListVendorCVEs)

	req := httptest.NewRequest(http.MethodGet, "/vendors/not-a-uuid/cves", nil)
	rr := httptest.NewRecorder()
	r.ServeHTTP(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected 400 for invalid UUID, got %d", rr.Code)
	}
}

func TestCVEHandler_ListVendorCVEs_EmptyResult(t *testing.T) {
	repo := &stubCVERepo{
		cves:   nil,
		counts: map[string]int{},
	}
	h := NewCVEHandler(repo, noopLogger())
	vendorID := uuid.New()

	r := chi.NewRouter()
	r.Get("/vendors/{id}/cves", h.ListVendorCVEs)

	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/vendors/%s/cves", vendorID), nil)
	rr := httptest.NewRecorder()
	r.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 for empty result, got %d", rr.Code)
	}

	var resp CVEExposureResponse
	_ = json.Unmarshal(rr.Body.Bytes(), &resp)

	if resp.TotalCount != 0 {
		t.Errorf("expected 0 CVEs, got %d", resp.TotalCount)
	}
}

func TestCVEHandler_ListVendorCVEs_LimitRespected(t *testing.T) {
	// Create 30 CVEs but request limit=5
	cves := make([]domain.CveRecord, 30)
	for i := range cves {
		cves[i] = makeCVERecord("HIGH", false, false)
	}

	repo := &stubCVERepo{cves: cves, counts: map[string]int{"HIGH": 30}}
	h := NewCVEHandler(repo, noopLogger())
	vendorID := uuid.New()

	r := chi.NewRouter()
	r.Get("/vendors/{id}/cves", h.ListVendorCVEs)

	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/vendors/%s/cves?limit=5", vendorID), nil)
	rr := httptest.NewRecorder()
	r.ServeHTTP(rr, req)

	var resp CVEExposureResponse
	_ = json.Unmarshal(rr.Body.Bytes(), &resp)

	if len(resp.TopCVEs) > 5 {
		t.Errorf("expected at most 5 top CVEs, got %d", len(resp.TopCVEs))
	}
	if resp.TotalCount != 30 {
		t.Errorf("total_count should reflect all CVEs (30), got %d", resp.TotalCount)
	}
}
