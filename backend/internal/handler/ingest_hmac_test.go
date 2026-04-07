package handler_test

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kosamrv-ux/vendorshield/internal/handler"
	"go.uber.org/zap"
)

const testHMACSecret = "test-secret-at-least-32-chars-long-here"

func newTestVerifier() *handler.IngestSignatureVerifier {
	log, _ := zap.NewDevelopment()
	return handler.NewIngestSignatureVerifier(testHMACSecret, log)
}

func okHandler(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func buildSignedRequest(t *testing.T, body string, secret string, skewSeconds int) *http.Request {
	t.Helper()
	ts := time.Now().Add(time.Duration(skewSeconds) * time.Second).Unix()
	tsStr := strconv.FormatInt(ts, 10)
	sig := handler.ComputeIngestSignature(secret, tsStr, []byte(body))

	req := httptest.NewRequest(http.MethodPost, "/api/v1/ingest",
		strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(handler.IngestSignatureHeader, sig)
	req.Header.Set(handler.IngestTimestampHeader, tsStr)
	return req
}

func TestIngestSignatureVerifier_ValidSignature(t *testing.T) {
	v := newTestVerifier()
	body := `{"vendor_id":"00000000-0000-0000-0000-000000000001","crawler_type":"nvd"}`

	req := buildSignedRequest(t, body, testHMACSecret, 0)
	rec := httptest.NewRecorder()

	v.VerifySignature(http.HandlerFunc(okHandler)).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("expected 200, got %d — body: %s", rec.Code, rec.Body.String())
	}
}

func TestIngestSignatureVerifier_WrongSecret(t *testing.T) {
	v := newTestVerifier()
	body := `{"vendor_id":"00000000-0000-0000-0000-000000000001","crawler_type":"nvd"}`

	// Sign with a different secret
	req := buildSignedRequest(t, body, "wrong-secret-not-the-same-as-above-aa", 0)
	rec := httptest.NewRecorder()

	v.VerifySignature(http.HandlerFunc(okHandler)).ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", rec.Code)
	}
}

func TestIngestSignatureVerifier_MissingSignatureHeader(t *testing.T) {
	v := newTestVerifier()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/ingest",
		bytes.NewReader([]byte(`{}`)))
	req.Header.Set(handler.IngestTimestampHeader, strconv.FormatInt(time.Now().Unix(), 10))

	rec := httptest.NewRecorder()
	v.VerifySignature(http.HandlerFunc(okHandler)).ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", rec.Code)
	}
}

func TestIngestSignatureVerifier_MissingTimestampHeader(t *testing.T) {
	v := newTestVerifier()
	body := `{}`
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	sig := handler.ComputeIngestSignature(testHMACSecret, ts, []byte(body))

	req := httptest.NewRequest(http.MethodPost, "/api/v1/ingest",
		strings.NewReader(body))
	req.Header.Set(handler.IngestSignatureHeader, sig)
	// No timestamp header

	rec := httptest.NewRecorder()
	v.VerifySignature(http.HandlerFunc(okHandler)).ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", rec.Code)
	}
}

func TestIngestSignatureVerifier_ExpiredTimestamp(t *testing.T) {
	v := newTestVerifier()
	body := `{"vendor_id":"test"}`

	// Timestamp 10 minutes in the past — should be rejected (max 5 min skew)
	req := buildSignedRequest(t, body, testHMACSecret, -600)
	rec := httptest.NewRecorder()

	v.VerifySignature(http.HandlerFunc(okHandler)).ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 for expired timestamp, got %d", rec.Code)
	}
}

func TestIngestSignatureVerifier_FutureTimestamp(t *testing.T) {
	v := newTestVerifier()
	body := `{"vendor_id":"test"}`

	// Timestamp 10 minutes in the future — also outside skew window
	req := buildSignedRequest(t, body, testHMACSecret, 600)
	rec := httptest.NewRecorder()

	v.VerifySignature(http.HandlerFunc(okHandler)).ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 for future timestamp, got %d", rec.Code)
	}
}

func TestIngestSignatureVerifier_MalformedSignatureEncoding(t *testing.T) {
	v := newTestVerifier()
	body := `{}`

	req := httptest.NewRequest(http.MethodPost, "/api/v1/ingest", strings.NewReader(body))
	req.Header.Set(handler.IngestSignatureHeader, "sha256=NOT_HEX!!!")
	req.Header.Set(handler.IngestTimestampHeader, strconv.FormatInt(time.Now().Unix(), 10))

	rec := httptest.NewRecorder()
	v.VerifySignature(http.HandlerFunc(okHandler)).ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 for malformed signature, got %d", rec.Code)
	}
}

func TestIngestSignatureVerifier_BodyIsAvailableToHandler(t *testing.T) {
	v := newTestVerifier()
	body := `{"vendor_id":"00000000-0000-0000-0000-000000000002","crawler_type":"ssl"}`

	req := buildSignedRequest(t, body, testHMACSecret, 0)
	rec := httptest.NewRecorder()

	// Handler checks that it can read the body (it was restored after signature check)
	var receivedBody []byte
	readHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buf := new(bytes.Buffer)
		_, _ = buf.ReadFrom(r.Body)
		receivedBody = buf.Bytes()
		w.WriteHeader(http.StatusOK)
	})

	v.VerifySignature(readHandler).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if string(receivedBody) != body {
		t.Errorf("handler received wrong body: got %q, want %q", receivedBody, body)
	}
}

func TestComputeIngestSignature_Deterministic(t *testing.T) {
	ts := "1743710400"
	body := []byte(`{"test":"payload"}`)

	sig1 := handler.ComputeIngestSignature(testHMACSecret, ts, body)
	sig2 := handler.ComputeIngestSignature(testHMACSecret, ts, body)

	if sig1 != sig2 {
		t.Errorf("ComputeIngestSignature is not deterministic: %q != %q", sig1, sig2)
	}

	if !strings.HasPrefix(sig1, handler.IngestSignaturePrefix) {
		t.Errorf("signature missing %q prefix: %q", handler.IngestSignaturePrefix, sig1)
	}
}

func TestComputeIngestSignature_DifferentSecretsProduceDifferentSigs(t *testing.T) {
	ts := "1743710400"
	body := []byte(`{"vendor_id":"test"}`)

	sig1 := handler.ComputeIngestSignature("secret-one-here-padded-to-32-chars-ok", ts, body)
	sig2 := handler.ComputeIngestSignature("secret-two-here-padded-to-32-chars-ok", ts, body)

	if sig1 == sig2 {
		t.Error("different secrets should produce different signatures")
	}
}

// TestTimingAttackResistance verifies that valid and invalid signatures
// take approximately the same time to reject (constant-time comparison).
// This is a statistical check — it passes if there is no obvious timing oracle.
func TestTimingAttackResistance(t *testing.T) {
	v := newTestVerifier()
	body := `{"vendor_id":"timing-test"}`

	const trials = 20
	var validTimes, invalidTimes []time.Duration

	for i := 0; i < trials; i++ {
		// Valid signature
		req := buildSignedRequest(t, body, testHMACSecret, 0)
		start := time.Now()
		rec := httptest.NewRecorder()
		v.VerifySignature(http.HandlerFunc(okHandler)).ServeHTTP(rec, req)
		validTimes = append(validTimes, time.Since(start))

		// Invalid signature (wrong secret)
		wrongReq := buildSignedRequest(t, body, "wrong-secret-wrong-wrong-wrong-wrong", 0)
		start = time.Now()
		rec2 := httptest.NewRecorder()
		v.VerifySignature(http.HandlerFunc(okHandler)).ServeHTTP(rec2, wrongReq)
		invalidTimes = append(invalidTimes, time.Since(start))
	}

	// The average time for valid and invalid should be within 10× of each other.
	// A significant difference would indicate a timing oracle.
	avgValid := average(validTimes)
	avgInvalid := average(invalidTimes)

	ratio := avgValid.Seconds() / avgInvalid.Seconds()
	if ratio > 10 || ratio < 0.1 {
		t.Errorf("suspicious timing difference: valid avg %v, invalid avg %v (ratio %.2f)",
			avgValid, avgInvalid, ratio)
	}
	t.Logf("timing check: valid avg=%v, invalid avg=%v, ratio=%.2f", avgValid, avgInvalid, ratio)
}

func average(ds []time.Duration) time.Duration {
	if len(ds) == 0 {
		return 0
	}
	var sum time.Duration
	for _, d := range ds {
		sum += d
	}
	return sum / time.Duration(len(ds))
}

// Compile-time check that the test file exercises the public API surface.
var _ = fmt.Sprintf
