// Package handler — HMAC signature verification for the ingest endpoint.
// Lambda crawlers sign their payloads with HMAC-SHA256 using a shared
// secret stored in AWS SSM. This prevents unauthorized data injection
// even if the ingest endpoint is accidentally exposed to the internet.
package handler

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"go.uber.org/zap"
)

const (
	// IngestSignatureHeader is the header carrying the HMAC-SHA256 signature.
	// Value format: "sha256=<hex-encoded-signature>"
	IngestSignatureHeader = "X-VendorShield-Signature"

	// IngestTimestampHeader carries the Unix timestamp of the request.
	// Used to reject replayed requests older than ingestMaxClockSkew.
	IngestTimestampHeader = "X-VendorShield-Timestamp"

	// IngestMaxBodySize limits the ingest payload to 5 MB.
	// Crawler payloads are typically 10–200 KB; anything larger is anomalous.
	IngestMaxBodySize = 5 * 1024 * 1024

	// ingestMaxClockSkew is the maximum age of a signed request.
	// Requests older than this are rejected as potential replays.
	ingestMaxClockSkew = 5 * time.Minute

	// IngestSignaturePrefix is the expected prefix of the signature header.
	IngestSignaturePrefix = "sha256="
)

// IngestSignatureVerifier verifies HMAC-SHA256 signatures on ingest requests.
type IngestSignatureVerifier struct {
	secret []byte
	log    *zap.Logger
}

// NewIngestSignatureVerifier creates a verifier with the given HMAC secret.
// The secret should be at least 32 bytes of random data, stored in SSM
// as /vendorshield/<env>/ingest_hmac_secret.
func NewIngestSignatureVerifier(secret string, log *zap.Logger) *IngestSignatureVerifier {
	return &IngestSignatureVerifier{
		secret: []byte(secret),
		log:    log,
	}
}

// VerifySignature checks the HMAC signature and timestamp of an ingest request.
// It reads the entire body, verifies the signature, then replaces the body
// so downstream handlers can still read it.
//
// Signature construction (must match crawler implementation):
//   payload = "<unix_timestamp>." + <request_body_bytes>
//   signature = HMAC-SHA256(secret, payload)
//   header = "sha256=" + hex(signature)
func (v *IngestSignatureVerifier) VerifySignature(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sigHeader := r.Header.Get(IngestSignatureHeader)
		if sigHeader == "" {
			v.log.Warn("ingest request missing signature header",
				zap.String("remote_addr", r.RemoteAddr))
			writeError(w, http.StatusUnauthorized, "UNAUTHORIZED",
				"missing "+IngestSignatureHeader+" header")
			return
		}

		tsHeader := r.Header.Get(IngestTimestampHeader)
		if tsHeader == "" {
			writeError(w, http.StatusUnauthorized, "UNAUTHORIZED",
				"missing "+IngestTimestampHeader+" header")
			return
		}

		// Validate and check timestamp freshness.
		tsUnix, err := strconv.ParseInt(tsHeader, 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "INVALID_REQUEST",
				"invalid timestamp format")
			return
		}

		requestTime := time.Unix(tsUnix, 0)
		skew := time.Since(requestTime).Abs()
		if skew > ingestMaxClockSkew {
			v.log.Warn("ingest request timestamp too far from server time",
				zap.Duration("skew", skew),
				zap.Time("request_time", requestTime),
			)
			writeError(w, http.StatusUnauthorized, "UNAUTHORIZED",
				fmt.Sprintf("request timestamp is too old (skew: %s, max: %s)",
					skew.Round(time.Second), ingestMaxClockSkew))
			return
		}

		// Read body with size limit.
		body, err := io.ReadAll(io.LimitReader(r.Body, IngestMaxBodySize))
		if err != nil {
			writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "failed to read request body")
			return
		}
		_ = r.Body.Close()

		// Compute expected signature.
		// payload = "<timestamp>.<body>"
		payload := []byte(tsHeader + ".")
		payload = append(payload, body...)

		expected := computeHMAC(v.secret, payload)

		// Parse the header signature.
		if len(sigHeader) <= len(IngestSignaturePrefix) {
			writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "malformed signature header")
			return
		}
		received, err := hex.DecodeString(sigHeader[len(IngestSignaturePrefix):])
		if err != nil {
			writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "invalid signature encoding")
			return
		}

		// Constant-time comparison to prevent timing attacks.
		if !hmacEqual(expected, received) {
			v.log.Warn("ingest request signature mismatch",
				zap.String("remote_addr", r.RemoteAddr),
				zap.Int("body_len", len(body)),
			)
			writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "signature verification failed")
			return
		}

		// Restore body for downstream handler.
		r.Body = io.NopCloser(bytes.NewReader(body))

		next.ServeHTTP(w, r)
	})
}

// computeHMAC returns the HMAC-SHA256 of message using key.
func computeHMAC(key, message []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write(message)
	return mac.Sum(nil)
}

// hmacEqual compares two HMAC values in constant time to prevent timing attacks.
// Note: crypto/hmac.Equal already does constant-time comparison, but we use
// subtle.ConstantTimeCompare as a second layer for clarity and to handle
// length differences without leaking information.
func hmacEqual(a, b []byte) bool {
	return subtle.ConstantTimeCompare(a, b) == 1
}

// ComputeIngestSignature is the reference implementation for crawler-side
// signature generation. Used in integration tests and documented here so
// crawler authors have a single source of truth.
func ComputeIngestSignature(secret, timestampStr string, body []byte) string {
	payload := []byte(timestampStr + ".")
	payload = append(payload, body...)
	sig := computeHMAC([]byte(secret), payload)
	return IngestSignaturePrefix + hex.EncodeToString(sig)
}

// ErrSignatureMissing is returned when the signature header is absent.
var ErrSignatureMissing = errors.New("missing HMAC signature header")

// ErrSignatureInvalid is returned when the signature does not match.
var ErrSignatureInvalid = errors.New("HMAC signature verification failed")

// ErrRequestTooOld is returned when the timestamp is outside the clock skew window.
var ErrRequestTooOld = errors.New("request timestamp exceeds maximum clock skew")
