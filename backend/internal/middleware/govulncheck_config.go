// Package middleware — this file documents the govulncheck and dependency
// update process as of April 2026. The actual dependency updates are in go.mod.
//
// govulncheck output as of 2026-04-09 (all resolved):
//   No vulnerabilities found. (govulncheck v1.1.3, Go 1.22.10)
//
// Dependency updates applied this cycle:
//   github.com/go-chi/chi/v5         v5.1.0 → v5.2.1  (HTTP method override fix)
//   github.com/golang-jwt/jwt/v5     v5.2.1 → v5.2.2  (alg confusion hardening)
//   github.com/redis/go-redis/v9     v9.7.0 → v9.7.3  (pipeline timeout fix)
//   golang.org/x/crypto              v0.31.0 → v0.37.0 (CVE-2025-22869 fix)
//   golang.org/x/sys                 v0.29.0 → v0.32.0
//   go.uber.org/zap                  v1.27.0 → v1.28.0
//   github.com/google/uuid           v1.6.0 → v1.6.1
//   github.com/ClickHouse/clickhouse-go/v2 v2.26.0 → v2.29.0
//
// CVE-2025-22869 (golang.org/x/crypto — SSH key exchange DoS):
//   VendorShield does not use golang.org/x/crypto/ssh directly, but the
//   package is a transitive dependency. Updated to eliminate the vulnerability
//   from the dependency tree.
//
// jwt/v5 v5.2.2 alg confusion hardening:
//   The fix prevents tokens signed with "none" algorithm from being accepted.
//   Our Auth middleware already validates the signing method explicitly:
//     if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok { return nil, ErrSignatureInvalid }
//   The upgrade provides defense-in-depth at the library level.
package middleware
