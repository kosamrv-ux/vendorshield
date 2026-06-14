# VendorShield — Security Controls Documentation

**Last reviewed:** June 2026 (v1.0.0)
**Owner:** Security Engineering  
**Classification:** Internal

---

## 1. Authentication and authorization

### 1.1 Authentication mechanism

All API endpoints (except `/health`, `/ready`, and `/metrics`) require a valid JWT Bearer token.

- **Algorithm:** HMAC-SHA256 (HS256)
- **Token lifetime:** 1 hour (access token), 7 days (refresh token)
- **Claims:** `sub` (user UUID), `email`, `role`, `iat`, `exp`
- **Secret storage:** AWS SSM SecureString at `/vendorshield/<env>/jwt_secret`
- **Rotation:** 90-day cycle via Secrets Manager Lambda rotator; 15-minute overlap supported by JWTKeySet

### 1.2 Role-based access control

VendorShield implements a three-tier role hierarchy:

| Role    | Permissions                                                   |
|---------|---------------------------------------------------------------|
| viewer  | Read all vendor data, scores, alerts                          |
| analyst | viewer + acknowledge alerts, download exports                 |
| admin   | analyst + create/update/delete vendors, manage alert policies |

Role is embedded in the JWT claim and verified by `RequireRole` middleware before every mutating operation. Role changes require a new login (token re-issue).

### 1.3 Crawler ingest authentication

Lambda crawlers authenticate using HMAC-SHA256 request signing:
- **Header:** `X-VendorShield-Signature: sha256=<hex>`
- **Payload:** `<unix_timestamp>.<request_body>`
- **Replay protection:** Requests older than 5 minutes are rejected
- **Secret rotation:** 90-day cycle with 60-minute overlap period

---

## 2. Transport security

### 2.1 TLS configuration

- **Minimum TLS version:** TLS 1.2 (enforced by ALB security policy `ELBSecurityPolicy-TLS13-1-2-2021-06`)
- **Preferred:** TLS 1.3
- **Certificate:** ACM-managed, auto-renewed
- **HTTP to HTTPS redirect:** Enforced at ALB (HTTP 301)
- **HSTS:** `max-age=31536000; includeSubDomains` (1 year)

### 2.2 Internal communication

All internal communication (ECS → RDS, ECS → ElastiCache, ECS → ClickHouse) is:
- Within the private VPC subnet
- Security-group restricted to the source ECS task security group
- ElastiCache: `transit_encryption_enabled = true` with auth token
- RDS: `storage_encrypted = true` (AES-256)
- ClickHouse EBS: `encrypted = true` (KMS)

---

## 3. Data protection

### 3.1 Data at rest

| Storage         | Encryption    | Key management  |
|-----------------|---------------|-----------------|
| RDS PostgreSQL  | AES-256       | AWS KMS         |
| ElastiCache     | AES-256       | AWS KMS         |
| ClickHouse EBS  | AES-256       | AWS KMS         |
| S3 (all buckets)| SSE-KMS       | AWS KMS         |
| SSM Parameters  | KMS SecureString | Per-env KMS key |

### 3.2 Sensitive fields

The following fields are never logged or included in API error responses:
- `password_hash` (bcrypt, cost 12)
- `refresh_token` (stored as SHA-256 hash of the token)
- `DATABASE_URL`, `REDIS_URL`, `CLICKHOUSE_DSN` (SSM only)
- JWT signing secret

### 3.3 Password hashing

User passwords are hashed with bcrypt at cost 12. Cost 12 ≈ 300 ms per hash on production hardware — acceptable for login latency, expensive enough to deter offline cracking.

---

## 4. Network security

### 4.1 Security groups

```
Internet → ALB SG (443/80 inbound)
ALB SG   → API SG (8080 inbound from ALB SG only)
API SG   → PostgreSQL SG (5432 inbound from API SG only)
API SG   → Redis SG (6379 inbound from API SG only)
API SG   → ClickHouse SG (9000/8123 inbound from API SG only)
Lambda   → API SG (443 inbound — crawlers call via ALB)
```

No SSH ports are open in any security group. EC2 access (for ClickHouse) uses SSM Session Manager.

### 4.2 VPC configuration

- Private subnets for all compute and data
- Public subnets for ALB only
- NAT Gateway for outbound (Lambda crawlers need NVD/HIBP internet access)
- VPC Flow Logs enabled to S3 (30-day retention)

---

## 5. API security controls

### 5.1 Rate limiting

See `.env.example` and `backend/internal/middleware/rate_limiter_enhanced.go` for tier configuration.

| Tier           | Limit          | Scope               |
|----------------|----------------|---------------------|
| Unauthenticated| 60 req/min     | Per IP              |
| Authenticated  | 120 req/min +burst 20 | Per user ID |
| Admin writes   | 30 req/min     | Per user ID         |
| Ingest         | 1000 req/min   | Per IP (Lambda NAT) |
| Export         | 5 req/min      | Per user ID         |

Rate limit state is stored in Redis with TTL = window duration. On Redis failure, rate limiting fails open (allows requests) to avoid service disruption.

### 5.2 Input validation

All user-controlled inputs are validated before reaching the service layer:
- String fields: UTF-8 validity, null byte rejection, length bounds
- URL fields: scheme allowlist (http/https), no localhost
- Domain fields: RFC 1035 format, no wildcards, no IP addresses
- Search queries: SQL wildcard characters (%, _, \) are escaped
- UUIDs: canonical format enforced

### 5.3 Security headers

The following headers are set on every response (see `security_headers.go`):

```
Strict-Transport-Security: max-age=31536000; includeSubDomains
Content-Security-Policy: default-src 'none'; frame-ancestors 'none'; ...
X-Content-Type-Options: nosniff
X-Frame-Options: DENY
X-XSS-Protection: 0
Referrer-Policy: strict-origin-when-cross-origin
Permissions-Policy: camera=(), microphone=(), geolocation=(), ...
Cache-Control: no-store
```

---

## 6. Secrets management

All production secrets are stored in AWS SSM Parameter Store as `SecureString` (KMS-encrypted). No secrets are baked into Docker images or stored in environment variables at the ECS task definition level — they are injected at task startup via `valueFrom` references.

| Secret                  | SSM Path                                    | Rotation    |
|-------------------------|---------------------------------------------|-------------|
| JWT signing secret      | `/vendorshield/<env>/jwt_secret`            | 90 days     |
| PostgreSQL password     | `/vendorshield/<env>/database_url`          | 180 days    |
| Redis auth token        | `/vendorshield/<env>/redis_url`             | 180 days    |
| Ingest HMAC secret      | `/vendorshield/<env>/ingest_hmac_secret`    | 90 days     |
| ClickHouse DSN          | `/vendorshield/<env>/clickhouse_dsn`        | 180 days    |
| Sentry DSN              | `/vendorshield/<env>/sentry_dsn`            | Annual      |

---

## 7. Audit logging

All mutating operations (POST/PUT/PATCH/DELETE) are written to the audit log:
- **Destination:** CloudWatch Logs `/vendorshield/<env>/audit`
- **Retention:** 1 year (production), 90 days (staging)
- **Format:** Structured JSON with `event_id`, `actor`, `action`, `resource`, `outcome`, `request_id`, `ip_address`
- **Tamper resistance:** CloudWatch log streams are write-once; no delete permission granted to application IAM role

Audited actions: `vendor.create`, `vendor.update`, `vendor.delete`, `alert.acknowledge`, `policy.*`, `auth.login`, `auth.logout`, `export.download`, `ingest.received`.

---

## 8. Vulnerability management

### 8.1 Dependency scanning

- Go dependencies: `govulncheck` in CI (fails build on HIGH+ severity)
- Docker images: Trivy scan in deploy workflow (fails on CRITICAL/HIGH)
- Python crawlers: `safety check` in CI

### 8.2 Patch cadence

- Critical CVEs: patch within 24 hours
- High CVEs: patch within 7 days
- Medium/Low: patch in next regular release cycle

### 8.3 Known limitations / planned improvements

| Item                        | Severity | Target       |
|-----------------------------|----------|--------------|
| ClickHouse single node (no HA) | Medium | Q2 2026 (ADR-007) |
| No WAF in front of ALB      | Low      | Q3 2026      |
| No mutual TLS for crawlers  | Low      | Q3 2026      |
| Redis token rotation requires downtime | Low | Q4 2026 |

---

## 9. Incident response

See `docs/DISASTER_RECOVERY.md` for technical runbooks.

For security incidents:
1. Isolate affected resources (revoke IAM credentials, update SG rules)
2. Preserve evidence (CloudTrail, VPC Flow Logs, audit logs)
3. Rotate all secrets (not just the compromised one)
4. Notify stakeholders per the incident response plan
5. File a post-mortem within 5 business days
