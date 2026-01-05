// Package middleware provides HTTP middleware for the VendorShield API.
package middleware

import (
	"net/http"
)

// Permission represents a fine-grained action that can be granted.
type Permission string

const (
	// Vendor permissions
	PermVendorRead   Permission = "vendor:read"
	PermVendorWrite  Permission = "vendor:write"
	PermVendorDelete Permission = "vendor:delete"

	// Score permissions
	PermScoreRead    Permission = "score:read"
	PermScoreCompute Permission = "score:compute"

	// Alert permissions
	PermAlertRead        Permission = "alert:read"
	PermAlertAcknowledge Permission = "alert:acknowledge"
	PermAlertManage      Permission = "alert:manage" // create/update/delete policies

	// User management
	PermUserManage Permission = "user:manage"

	// Ingest (internal crawler)
	PermIngest Permission = "ingest:write"
)

// rolePermissions defines the complete permission set for each role.
// The permission matrix is cumulative: analyst inherits viewer permissions, etc.
var rolePermissions = map[string][]Permission{
	"viewer": {
		PermVendorRead,
		PermScoreRead,
		PermAlertRead,
	},
	"analyst": {
		PermVendorRead,
		PermVendorWrite,
		PermScoreRead,
		PermScoreCompute,
		PermAlertRead,
		PermAlertAcknowledge,
	},
	"admin": {
		PermVendorRead,
		PermVendorWrite,
		PermVendorDelete,
		PermScoreRead,
		PermScoreCompute,
		PermAlertRead,
		PermAlertAcknowledge,
		PermAlertManage,
		PermUserManage,
		PermIngest,
	},
}

// HasPermission returns a middleware that checks whether the authenticated
// user has the specified permission based on their role.
// Must be chained after the Auth middleware.
func HasPermission(perm Permission) func(next http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			role, ok := UserRoleFromContext(r.Context())
			if !ok {
				writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
				return
			}

			if !roleHasPermission(role, perm) {
				writeError(w, http.StatusForbidden, "FORBIDDEN",
					"insufficient permissions for this action")
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// roleHasPermission checks whether a role includes the given permission.
func roleHasPermission(role string, perm Permission) bool {
	perms, ok := rolePermissions[role]
	if !ok {
		return false
	}
	for _, p := range perms {
		if p == perm {
			return true
		}
	}
	return false
}

// GetRolePermissions returns the full permission set for a given role.
// Used by the /auth/me endpoint and user management UI.
func GetRolePermissions(role string) []Permission {
	return rolePermissions[role]
}
