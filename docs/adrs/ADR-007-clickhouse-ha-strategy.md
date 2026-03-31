# ADR-007: ClickHouse High-Availability Strategy

**Status:** Accepted  
**Date:** 2026-03-31  
**Authors:** Platform Engineering  
**Deciders:** CTO, Engineering Lead

---

## Context

VendorShield's analytics layer (risk score history, CVE time-series, scan results)
runs on a single `r6i.2xlarge` EC2 instance running ClickHouse 24. This instance
is the only single point of failure in the production architecture (all other
components are multi-AZ or managed services with automatic failover).

During the March 2026 load testing phase, we observed:
- ClickHouse P99 query latency: 22 ms (single-node, warm cache)
- Storage utilization: 180 GB / 1 TB (18%) — 8-month runway at current growth
- CPU utilization under load: 35% peak
- No ClickHouse incidents in 4 months of production operation

The DR runbook (docs/DISASTER_RECOVERY.md §6) documents recovery from EBS
snapshot, but the estimated RTO is 30–60 minutes — longer than our 4-hour
production RTO target for P1 incidents.

We evaluated three options for improving ClickHouse resilience:

---

## Options considered

### Option A: ClickHouse Keeper + replica on EC2 (self-managed HA)

Spin up a second EC2 instance as a ClickHouse replica. Use ClickHouse Keeper
(embedded ZooKeeper replacement) for replication coordination.

**Pros:**
- True zero-RTO failover (< 30 s)
- Full control over data locality
- Lower per-GB cost than managed services at our data volume

**Cons:**
- Operational burden: managing Keeper quorum, replica lag monitoring
- Two EC2 instances + EBS volumes: ~$800/month additional
- Terraform complexity (Keeper quorum = 3 nodes recommended)
- Team has limited ClickHouse administration experience

### Option B: ClickHouse Cloud (managed service)

Migrate to ClickHouse Cloud (AWS-hosted). Provides multi-AZ replication,
auto-scaling, backups, and zero operational overhead.

**Pros:**
- Zero operational burden for replication/failover
- Automatic scaling (no right-sizing)
- Built-in backups with 14-day PITR
- SLA: 99.9% uptime

**Cons:**
- ~3× higher cost vs. EC2 at current data volume (~$1,200/month vs. ~$420)
- Data egress costs for cross-service queries
- Vendor lock-in (ClickHouse Cloud uses non-standard cluster topology)
- Migration effort: ~2 engineer-weeks to migrate schema, data, and CI/CD

### Option C: Improve EC2 resilience (incremental approach)

Keep single-node EC2 but improve recovery time:
- Replace daily EBS snapshots with hourly (reduces RPO from 24h to 1h)
- Automate snapshot-based restore with a runbook automation script
- Add CloudWatch alarm on EC2 instance status and disk utilization
- Target: RTO < 30 minutes (from manual steps to semi-automated)

**Pros:**
- Minimal migration risk — no schema or query changes
- Low cost: S3 snapshot storage costs are negligible
- Can be completed this sprint (Q1 2026)

**Cons:**
- Not zero-downtime HA — any ClickHouse failure still causes an outage
- During outage, API returns cached scores from Redis (degraded mode, not down)
- Recovery is still human-triggered

---

## Decision

**Implement Option C immediately (this quarter), plan Option B for Q2 2026.**

Rationale:
1. Current P1 SLA is 4 hours; a 30-minute semi-automated restore meets this target.
2. At 180 GB and 35% peak CPU, we have > 6 months before capacity forces a migration.
3. ClickHouse Cloud pricing becomes competitive above ~2 TB stored data (our Q4 2026 estimate).
4. The team should build ClickHouse Cloud migration experience in staging before production.
5. Option A adds significant operational complexity for a team of 4 engineers.

The degraded-mode behavior (Redis-cached scores, no live scoring) is acceptable
during a ClickHouse outage because:
- Cached scores have a 5-minute TTL and are refreshed continuously
- A 30-minute ClickHouse outage means scores are at most 30 minutes stale
- Clients see the cached score with a `stale: true` indicator added to the API response

---

## Consequences

### Immediate actions (Q1 2026 — this sprint)

- [ ] Change EBS snapshot DLM policy from `daily` to `hourly`
- [ ] Write `scripts/restore-clickhouse.sh` to automate: snapshot list, volume create, attach, mount, start ClickHouse
- [ ] Add CloudWatch alarm: EC2 instance status check failed → PagerDuty P1
- [ ] Add CloudWatch alarm: EBS disk used > 70% → PagerDuty P2
- [ ] Add `stale: true` field to score API response when score age > 10 minutes
- [ ] Update DISASTER_RECOVERY.md with new RTO estimate (30 min)

### Q2 2026 — ClickHouse Cloud migration

- [ ] Provision ClickHouse Cloud cluster in staging
- [ ] Migrate schema, run parallel writes for 2 weeks (dual-write)
- [ ] Validate query result parity between EC2 and Cloud
- [ ] Switch production read traffic to Cloud, keep EC2 as warm standby for 1 week
- [ ] Decommission EC2 ClickHouse

### Metrics to monitor

- ClickHouse query P99 latency (alert if > 200 ms sustained)
- EBS storage utilization (alert at 70%, hard cap at 85%)
- Replication lag (once migrated to Cloud or replica setup)
- Score cache hit rate (leading indicator of ClickHouse health)

---

## References

- [ClickHouse Keeper documentation](https://clickhouse.com/docs/en/guides/sre/keeper/clickhouse-keeper)
- [ClickHouse Cloud pricing](https://clickhouse.com/pricing)
- docs/DISASTER_RECOVERY.md §6 (current ClickHouse recovery runbook)
- docs/adrs/ADR-006-background-job-strategy.md (Redis queue for score workers)
