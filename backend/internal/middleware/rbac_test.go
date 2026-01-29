package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRoleHasPermission(t *testing.T) {
	tests := []struct {
		role   string
		perm   Permission
		expect bool
	}{
		// Viewer
		{"viewer", PermVendorRead, true},
		{"viewer", PermScoreRead, true},
		{"viewer", PermAlertRead, true},
		{"viewer", PermVendorWrite, false},
		{"viewer", PermVendorDelete, false},
		{"viewer", PermAlertAcknowledge, false},
		{"viewer", PermUserManage, false},

		// Analyst
		{"analyst", PermVendorRead, true},
		{"analyst", PermVendorWrite, true},
		{"analyst", PermScoreCompute, true},
		{"analyst", PermAlertAcknowledge, true},
		{"analyst", PermVendorDelete, false},
		{"analyst", PermUserManage, false},
		{"analyst", PermAlertManage, false},

		// Admin
		{"admin", PermVendorRead, true},
		{"admin", PermVendorWrite, true},
		{"admin", PermVendorDelete, true},
		{"admin", PermAlertManage, true},
		{"admin", PermUserManage, true},
		{"admin", PermIngest, true},

		// Unknown role has no permissions
		{"unknown_role", PermVendorRead, false},
		{"", PermVendorRead, false},
	}

	for _, tc := range tests {
		t.Run(tc.role+":"+string(tc.perm), func(t *testing.T) {
			got := roleHasPermission(tc.role, tc.perm)
			if got != tc.expect {
				t.Errorf("roleHasPermission(%q, %q) = %v, want %v",
					tc.role, tc.perm, got, tc.expect)
			}
		})
	}
}

func TestGetRolePermissions_ReturnsExpectedCounts(t *testing.T) {
	viewerPerms := GetRolePermissions("viewer")
	if len(viewerPerms) != 3 {
		t.Errorf("viewer should have 3 permissions, got %d", len(viewerPerms))
	}

	analystPerms := GetRolePermissions("analyst")
	if len(analystPerms) != 6 {
		t.Errorf("analyst should have 6 permissions, got %d", len(analystPerms))
	}

	adminPerms := GetRolePermissions("admin")
	if len(adminPerms) != 10 {
		t.Errorf("admin should have 10 permissions, got %d", len(adminPerms))
	}

	unknown := GetRolePermissions("ghost")
	if unknown != nil {
		t.Errorf("unknown role should return nil permissions, got %v", unknown)
	}
}

// TestHasPermissionMiddleware tests that the middleware correctly gates requests.
func TestHasPermissionMiddleware(t *testing.T) {
	tests := []struct {
		name       string
		role       string
		perm       Permission
		wantStatus int
		wantNext   bool
	}{
		{"viewer can read vendors", "viewer", PermVendorRead, http.StatusOK, true},
		{"viewer cannot write vendors", "viewer", PermVendorWrite, http.StatusForbidden, false},
		{"analyst can write vendors", "analyst", PermVendorWrite, http.StatusOK, true},
		{"admin can delete vendors", "admin", PermVendorDelete, http.StatusOK, true},
		{"no role = 401", "", PermVendorRead, http.StatusUnauthorized, false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			nextCalled := false
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				nextCalled = true
				w.WriteHeader(http.StatusOK)
			})

			mw := HasPermission(tc.perm)
			handler := mw(next)

			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tc.role != "" {
				ctx := context.WithValue(req.Context(), ctxKeyUserRole, tc.role)
				req = req.WithContext(ctx)
			}
			rr := httptest.NewRecorder()

			handler.ServeHTTP(rr, req)

			if rr.Code != tc.wantStatus {
				t.Errorf("expected status %d, got %d", tc.wantStatus, rr.Code)
			}
			if nextCalled != tc.wantNext {
				t.Errorf("expected nextCalled=%v, got %v", tc.wantNext, nextCalled)
			}
		})
	}
}
