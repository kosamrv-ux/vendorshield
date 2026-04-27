# ADR-008: Multi-Tenancy Implementation — Shared Schema with Row-Level Isolation

**Status:** Accepted  
**Date:** 2026-04-20  
**Deciders:** Backend team, Security  
**Supersedes:** N/A  
**Related:** ADR-002 (PostgreSQL), migration 000009  

---

## Context and Problem Statement

VendorShield is expanding to enterprise customers who require tenant isolation:
each organization's vendors, alert policies, audit logs, and API keys must be
logically separated. We need to decide between three standard multi-tenancy
architectures:

1. **Separate databases per tenant** — complete isolation; operationally heavy
2. **Separate schema per tenant** — schema-per-org in one PostgreSQL instance
3. **Shared schema with org_id column** — single schema; row-level filtering

The choice affects data isolation guarantees, operational complexity, migration
cost, and query performance at scale.

---

## Decision Drivers

- **Customer count:** We expect 50–500 enterprise tenants in the first year.
  Separate databases per tenant is operationally untenable without a dedicated
  platform team.
- **Data sensitivity:** All tenants are B2B customers; data leakage between
  tenants is a high-severity incident but not a regulated-data scenario (no PII
  stored in vendor records).
- **Development velocity:** A schema-per-tenant approach requires schema
  management tooling (dynamic migration runner) and complicates ClickHouse
  partitioning. We cannot absorb this complexity at current team size.
- **Compliance:** SOC 2 Type II (target Q4 2026) does not require database-level
  tenant isolation for our data classification.

---

## Considered Options

### Option A: Separate PostgreSQL database per tenant
- PRO: Complete isolation; one tenant's runaway query cannot affect another
- PRO: Backup/restore per tenant
- CON: Requires dynamic connection pool management per tenant
- CON: ClickHouse cannot realistically partition per tenant without dedicated clusters
- CON: 50+ databases means 50+ migration runs per deploy

### Option B: Separate PostgreSQL schema per tenant
- PRO: Reasonable isolation; one `SET search_path` keeps queries clean
- PRO: Migration tooling (golang-migrate) supports schema-qualified paths
- CON: ClickHouse still shared; cross-org isolation at CH layer is harder
- CON: Dynamic schema creation at org signup adds operational risk
- CON: Connection pool per schema complicates pgBouncer configuration

### Option C: Shared schema with org_id FK (chosen)
- PRO: Single migration set; standard golang-migrate workflow unchanged
- PRO: ClickHouse uses org_id partition key natively
- PRO: pgBouncer, Redis, and ALB configuration unchanged
- CON: Application layer must enforce org_id filter on every query — no
  database-level safety net
- CON: A missing WHERE clause in a future query is a data-leak bug, not a
  compile error

---

## Decision: Option C — Shared Schema with org_id

We accept the higher application-layer discipline requirement in exchange for
operational simplicity. Mitigations for the "missing WHERE clause" risk:

1. **Repository interface contract:** All list/update/delete methods take
   `orgID uuid.UUID` as a required parameter. No varargs or optional org filter.
2. **OrgScope middleware:** Mandatory on all non-admin routes; panics in test
   if OrgContext is missing from handler under test.
3. **Integration test:** `TestOrgIsolation` verifies that Org A cannot see
   Org B's vendors by constructing both orgs and asserting cross-tenant query
   returns 0 results.
4. **Database role:** Application role granted `SELECT, INSERT, UPDATE` only
   on specific columns; a future `DELETE` privilege review will catch unexpected
   deletes.

---

## Architecture Details

### org_id propagation path
```
JWT claim (org_id) → OrgScope middleware → OrgContext in request context
→ Service layer (passes orgID to repo) → Repository (WHERE org_id = $N)
```

### tables scoped to org_id
| Table              | org_id column | cascade behavior |
|--------------------|---------------|-----------------|
| vendors            | NOT NULL FK   | DELETE CASCADE  |
| alert_policies     | NOT NULL FK   | DELETE CASCADE  |
| audit_log          | nullable FK   | SET NULL        |
| users              | NOT NULL FK   | RESTRICT        |
| webhook_subscriptions | NOT NULL FK | DELETE CASCADE |
| api_keys           | NOT NULL FK   | DELETE CASCADE  |

### default org
A system org (`00000000-0000-0000-0000-000000000001`, slug `default`) is
created by migration 000009 and assigned to all pre-migration rows. This
org is for internal testing; production orgs are created via
`POST /api/v1/admin/orgs`.

---

## Consequences

### Positive
- Single migration workflow; no per-tenant schema management
- ClickHouse org_id partition key aligns with this model
- Redis key namespacing already uses org prefix (`vendor:org:<id>:...`)

### Negative
- Application-layer discipline required; mitigated by middleware + tests
- Single PostgreSQL instance is a shared resource; noisy-neighbor risk
  at high tenant counts — addressed by connection pool limits per org (Q3 2026)

### Future
- If a single enterprise tenant requires 100% isolation for regulatory reasons,
  we will provision a dedicated VendorShield instance (separate deployment) for
  that tenant rather than retrofitting database isolation into the shared cluster.
