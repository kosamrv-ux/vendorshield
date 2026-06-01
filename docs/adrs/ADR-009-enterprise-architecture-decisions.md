# ADR-009: Enterprise Phase Architecture Decisions (v1.0)

**Status:** Accepted  
**Date:** 2026-06-01  
**Deciders:** Full team  
**Supersedes:** N/A  
**Related:** ADR-001 through ADR-008  

---

## Context

As VendorShield reaches v1.0, this ADR documents final architecture decisions
made during the Enterprise & Ship phase (April–June 2026) that did not
warrant a standalone ADR but should be recorded for future maintainers.

---

## Decision 1: API Key Storage — bcrypt over Argon2id

We store API key hashes using `bcrypt` (cost 12) rather than Argon2id.

**Rationale:** API key authentication is a hot path (every M2M request). Argon2id
at recommended memory cost (64 MB) introduced 200–400ms latency per auth.
bcrypt at cost 12 is ~120ms — still brute-force resistant but acceptable for
interactive latency. Keys are 32 random bytes (256 bits), making offline
brute-force impractical regardless of hash function. Will revisit if attack
capability improves.

---

## Decision 2: Webhook Delivery — Outbox Pattern over Message Queue

Webhook delivery uses a PostgreSQL outbox table (webhook_deliveries) polled
by a background worker, rather than SQS/RabbitMQ.

**Rationale:** At current scale (<1000 events/day), adding SQS introduces
operational complexity (IAM, dead-letter queues, visibility timeouts) without
meaningful throughput benefit. The outbox table uses `FOR UPDATE SKIP LOCKED`
to support multiple delivery workers safely. We will migrate to SQS if throughput
exceeds 10k events/day or if delivery latency becomes a customer concern.

---

## Decision 3: Multi-Tenancy — Application-Layer org_id Enforcement

Tenant isolation is enforced at the application layer (OrgScope middleware +
repository-level org_id parameters) rather than PostgreSQL Row Level Security.

**Rationale:** RLS requires setting `app.org_id` via `SET LOCAL` before each
query, which is incompatible with pgBouncer in transaction-pooling mode (our
connection pool mode for >50 connections). Application-layer enforcement is
validated by the TestOrgIsolation integration test suite. Will revisit if we
move to session-pooling mode or add pgBouncer alternatives.

---

## Decision 4: Frontend Auth — localStorage over httpOnly Cookies

JWT access tokens are stored in `localStorage` rather than httpOnly cookies.

**Rationale:** The API is consumed by both the web frontend and by CLI/API
integrations. Cookie-based auth requires `SameSite=Strict`, which breaks
API key integrations from non-browser clients. The application is a B2B SaaS
tool — users are security professionals unlikely to run untrusted JS in the
same browser session. XSS risk is mitigated by the strict CSP header
(`default-src 'none'`, `script-src 'self'`). Refresh tokens use httpOnly
cookies for additional protection.

---

## Decision 5: ClickHouse — EC2 Self-Hosted through v1.0

We continue running ClickHouse on self-managed EC2 (t3.large) rather than
migrating to ClickHouse Cloud for v1.0.

**Rationale:** ADR-007 approved the Cloud migration for Q2 2026. Due to
enterprise customer requirements for data residency (EU customers require EU
region), the Cloud migration is blocked pending ClickHouse Cloud's EU region
availability. EC2 deployment with automated EBS snapshots (30-minute RPO)
is acceptable for the v1.0 release. Cloud migration rescheduled for Q3 2026.

---

## Consequences

All five decisions are pragmatic trade-offs optimizing for shipping speed and
operational simplicity at the current scale (< 500 tenants, < 50k API req/day).
Each has a documented trigger condition for revisitation. Future ADRs should
reference this document when overriding any of these decisions.
