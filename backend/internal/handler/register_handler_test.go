package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestRegisterHandler_ValidationErrors verifies that the register endpoint
// rejects requests with missing or invalid fields before touching the DB.
func TestRegisterHandler_ValidationErrors(t *testing.T) {
	tests := []struct {
		name       string
		body       map[string]any
		wantStatus int
		wantCode   string
	}{
		{
			name:       "missing email and password",
			body:       map[string]any{},
			wantStatus: http.StatusUnprocessableEntity,
			wantCode:   "VALIDATION_ERROR",
		},
		{
			name:       "invalid email format",
			body:       map[string]any{"email": "not-an-email", "password": "SuperSecret123!"},
			wantStatus: http.StatusUnprocessableEntity,
			wantCode:   "VALIDATION_ERROR",
		},
		{
			name:       "password too short",
			body:       map[string]any{"email": "user@example.com", "password": "short"},
			wantStatus: http.StatusUnprocessableEntity,
			wantCode:   "VALIDATION_ERROR",
		},
		{
			name:       "invalid role",
			body:       map[string]any{"email": "user@example.com", "password": "ValidPassword123!", "role": "superuser"},
			wantStatus: http.StatusUnprocessableEntity,
			wantCode:   "VALIDATION_ERROR",
		},
		{
			name:       "malformed JSON",
			body:       nil, // will be overridden with raw string
			wantStatus: http.StatusBadRequest,
			wantCode:   "INVALID_REQUEST",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var bodyBytes []byte

			if tc.body == nil {
				bodyBytes = []byte(`{"email": bad json`)
			} else {
				var err error
				bodyBytes, err = json.Marshal(tc.body)
				if err != nil {
					t.Fatalf("failed to marshal body: %v", err)
				}
			}

			req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", bytes.NewReader(bodyBytes))
			req.Header.Set("Content-Type", "application/json")
			rr := httptest.NewRecorder()

			// Use a nil DB handler — validation errors must fire before any DB call
			h := &RegisterHandler{db: nil, log: noopLogger()}
			h.Register(rr, req)

			if rr.Code != tc.wantStatus {
				t.Errorf("expected status %d, got %d (body: %s)", tc.wantStatus, rr.Code, rr.Body.String())
			}

			var resp map[string]any
			if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
				t.Fatalf("response is not valid JSON: %v", err)
			}

			errObj, ok := resp["error"].(map[string]any)
			if !ok {
				t.Fatalf("expected 'error' object in response, got: %v", resp)
			}
			if errObj["code"] != tc.wantCode {
				t.Errorf("expected code %q, got %q", tc.wantCode, errObj["code"])
			}
		})
	}
}

// TestEmailNormalization verifies that email is lowercased and trimmed before validation.
func TestEmailNormalization(t *testing.T) {
	// This tests the normalize-then-validate path without hitting the DB.
	// The regex would fail on invalid format only AFTER normalization.
	cases := []struct {
		raw      string
		wantPass bool
	}{
		{"  USER@EXAMPLE.COM  ", true},
		{"user+tag@subdomain.example.com", true},
		{"@nodomain", false},
		{"nodomain@", false},
	}

	for _, c := range cases {
		normalized := normalizeEmail(c.raw)
		passed := emailRegex.MatchString(normalized)
		if passed != c.wantPass {
			t.Errorf("email %q: want pass=%v got pass=%v (normalized=%q)",
				c.raw, c.wantPass, passed, normalized)
		}
	}
}
