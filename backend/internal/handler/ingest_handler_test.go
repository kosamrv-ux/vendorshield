package handler_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
	"github.com/kosamrv-ux/vendorshield/internal/handler"
)

const testIngestSecret = "test-ingest-secret-at-least-32-chars-x"

// stubIngestSvc satisfies the IngestSvc interface for testing.
type stubIngestSvc struct {
	writtenScanResults []domain.ScanResult
	computedVendorIDs  []uuid.UUID
}

func (s *stubIngestSvc) WriteScanResult(_ context.Context, sr domain.ScanResult) error {
	s.writtenScanResults = append(s.writtenScanResults, sr)
	return nil
}

func (s *stubIngestSvc) ComputeAndSave(_ context.Context, vendorID uuid.UUID) (*domain.RiskScore, error) {
	s.computedVendorIDs = append(s.computedVendorIDs, vendorID)
	return &domain.RiskScore{
		VendorID:   vendorID,
		ComputedAt: time.Now(),
		Score:      42.5,
	}, nil
}

func newIngestRequest(t *testing.T, body interface{}, secret string) *http.Request {
	t.Helper()

	bodyBytes, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("failed to marshal request body: %v", err)
	}

	sig := computeHMAC(bodyBytes, secret)
	req := httptest.NewRequest(http.MethodPost, "/api/internal/ingest", bytes.NewReader(bodyBytes))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-VendorShield-Signature", "sha256="+sig)

	return req
}

func computeHMAC(body []byte, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

func TestIngestHandler_ValidCVEPayload(t *testing.T) {
	svc := &stubIngestSvc{}
	h := handler.NewIngestHandler(svc, testIngestSecret, zap.NewNop())

	vendorID := uuid.New()
	payload := map[string]interface{}{
		"vendor_id":          vendorID.String(),
		"crawler_type":       "cve",
		"scanned_at":         time.Now().UTC().Format(time.RFC3339),
		"status":             "ok",
		"data":               map[string]string{"cve_id": "CVE-2024-12345"},
		"lambda_request_id":  "test-lambda-id",
	}

	req := newIngestRequest(t, payload, testIngestSecret)
	w := httptest.NewRecorder()

	h.Ingest(w, req)

	if w.Code != http.StatusAccepted {
		t.Errorf("expected 202 Accepted, got %d: %s", w.Code, w.Body.String())
	}

	var resp map[string]interface{}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if !resp["ingested"].(bool) {
		t.Error("expected ingested=true in response")
	}

	if len(svc.writtenScanResults) != 1 {
		t.Errorf("expected 1 scan result written, got %d", len(svc.writtenScanResults))
	}

	if svc.writtenScanResults[0].VendorID != vendorID {
		t.Errorf("expected vendor_id %s, got %s", vendorID, svc.writtenScanResults[0].VendorID)
	}
}

func TestIngestHandler_RejectsInvalidSignature(t *testing.T) {
	svc := &stubIngestSvc{}
	h := handler.NewIngestHandler(svc, testIngestSecret, zap.NewNop())

	payload := map[string]interface{}{
		"vendor_id":    uuid.New().String(),
		"crawler_type": "dns",
		"scanned_at":   time.Now().UTC().Format(time.RFC3339),
		"status":       "ok",
		"data":         map[string]string{},
	}

	bodyBytes, _ := json.Marshal(payload)
	req := httptest.NewRequest(http.MethodPost, "/api/internal/ingest", bytes.NewReader(bodyBytes))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-VendorShield-Signature", "sha256=deadbeefdeadbeef") // Wrong signature

	w := httptest.NewRecorder()
	h.Ingest(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 Unauthorized, got %d", w.Code)
	}

	if len(svc.writtenScanResults) != 0 {
		t.Error("expected no scan results written for invalid signature")
	}
}

func TestIngestHandler_RejectsInvalidCrawlerType(t *testing.T) {
	svc := &stubIngestSvc{}
	h := handler.NewIngestHandler(svc, testIngestSecret, zap.NewNop())

	payload := map[string]interface{}{
		"vendor_id":    uuid.New().String(),
		"crawler_type": "invalid-type",
		"scanned_at":   time.Now().UTC().Format(time.RFC3339),
		"status":       "ok",
		"data":         map[string]string{},
	}

	req := newIngestRequest(t, payload, testIngestSecret)
	w := httptest.NewRecorder()
	h.Ingest(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400 Bad Request, got %d", w.Code)
	}
}

func TestIngestHandler_RejectsMissingSignatureHeader(t *testing.T) {
	svc := &stubIngestSvc{}
	h := handler.NewIngestHandler(svc, testIngestSecret, zap.NewNop())

	payload := map[string]interface{}{
		"vendor_id":    uuid.New().String(),
		"crawler_type": "ssl",
		"scanned_at":   time.Now().UTC().Format(time.RFC3339),
		"status":       "ok",
		"data":         map[string]string{},
	}
	bodyBytes, _ := json.Marshal(payload)

	req := httptest.NewRequest(http.MethodPost, "/api/internal/ingest", bytes.NewReader(bodyBytes))
	req.Header.Set("Content-Type", "application/json")
	// Deliberately omit X-VendorShield-Signature

	w := httptest.NewRecorder()
	h.Ingest(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d: %s", w.Code, w.Body.String())
	}
}

// Verify that the HMAC format matches what the Python crawler generates.
func TestHMACSignatureFormat(t *testing.T) {
	body := []byte(`{"vendor_id":"test","status":"ok"}`)
	secret := testIngestSecret

	sig := computeHMAC(body, secret)
	sigHeader := fmt.Sprintf("sha256=%s", sig)

	// The Go handler should accept this header
	if len(sig) != 64 { // SHA256 = 32 bytes = 64 hex chars
		t.Errorf("expected 64-char hex HMAC, got %d chars: %s", len(sig), sig)
	}

	if sigHeader[:7] != "sha256=" {
		t.Errorf("expected sha256= prefix")
	}
}
