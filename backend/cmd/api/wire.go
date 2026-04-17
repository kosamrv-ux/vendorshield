// Package main — wire.go assembles all middleware in the correct order for
// the VendorShield API server. This file documents the middleware stack and
// rationale for the ordering.
//
// Middleware execution order (outermost → innermost):
//
//   1. RequestID          — attach/generate X-Request-ID before any logging
//   2. SanitizeErrorResponse — buffer 4xx/5xx to scrub internal details (prod only)
//   3. SecurityHeaders    — set HSTS, CSP, X-Content-Type-Options, etc.
//   4. CORS               — handle preflight OPTIONS before auth checks
//   5. Timeout            — cancel context if handler exceeds per-path limit
//   6. RequestLogger      — log access with request ID (after CORS, before auth)
//   7. TieredRateLimiter  — check rate limit (unauthenticated tier for public)
//   8. Auth (JWT)         — validate Bearer token for protected routes
//   9. TieredRateLimiter  — re-check rate limit with user identity (authenticated tier)
//  10. RequireRole        — enforce RBAC minimum role
//  11. AuditHTTP          — log mutating operations to audit log
//  12. Handler            — business logic
//
// Ordering rationale:
//   - RequestID must be first so all subsequent middleware can include it in logs.
//   - SecurityHeaders must precede CORS because CORS adds Allow-Origin which
//     could otherwise be clobbered.
//   - CORS must precede Auth so OPTIONS preflight requests don't get a 401.
//   - Timeout wraps the handler (not auth) so auth failures are fast too.
//   - RateLimiter runs twice: before auth (IP-based) and after auth (user-based).
//     The pre-auth limit protects against unauthenticated enumeration attacks.
//   - AuditHTTP is innermost so it only logs requests that passed all checks.
//
// This file is documentation only — the actual wiring is in main.go.
// It exists so the middleware order is searchable and reviewable separately
// from the startup configuration.
package main

// MiddlewareOrder documents the canonical middleware stack order.
// Keys are 1-indexed execution order; values are middleware names.
var MiddlewareOrder = []string{
	"RequestID",
	"SanitizeErrorResponse",
	"SecurityHeaders",
	"CORS",
	"Timeout",
	"RequestLogger",
	"RateLimiter(unauthenticated)",
	"Auth(JWT)",
	"RateLimiter(authenticated)",
	"RequireRole",
	"AuditHTTP",
	"Handler",
}
