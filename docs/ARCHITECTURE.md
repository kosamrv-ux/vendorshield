# VendorShield — Architecture

## Overview

VendorShield is a multi-tier cybersecurity monitoring platform with a clear separation between the real-time API layer, asynchronous crawl infrastructure, and analytics storage. The system is designed to handle continuous monitoring of hundreds of vendors with sub-minute alerting latency on high-severity CVEs.

---

## System Diagram

```
                         ┌──────────────┐
                         │   Browser    │
                         │  (React SPA) │
                         └──────┬───────┘
                                │ HTTPS
                         ┌──────▼───────┐
                         │  CloudFront  │
                         │  (S3 static) │
                         └──────┬───────┘
                                │ /api/*
                    ┌───────────▼────────────┐
                    │    AWS Application      │
                    │    Load Balancer        │
                    └───────────┬────────────┘
                                │
                    ┌───────────▼────────────┐
                    │   ECS Fargate Cluster   │
                    │  ┌───────────────────┐ │
                    │  │  Go API (Chi)     │ │
                    │  │  cmd/api          │ │
                    │  │  ┌─────────────┐  │ │
                    │  │  │  handlers   │  │ │
                    │  │  │  services   │  │ │
                    │  │  │  repos      │  │ │
                    │  └──┴─────────────┴──┘ │
                    └───┬───────┬────────────┘
                        │       │
           ┌────────────┘       └─────────────┐
           │                                   │
  ┌────────▼────────┐              ┌───────────▼──────┐
  │   PostgreSQL     │              │    ClickHouse     │
  │   (RDS)          │              │    (EC2 cluster)  │
  │                  │              │                   │
  │ • vendors        │              │ • scan_results    │
  │ • alert_policies │              │ • cve_records     │
  │ • breach_events  │              │ • dns_records     │
  │ • users          │              │ • ssl_certs       │
  └──────────────────┘              │ • risk_scores     │
                                    └───────────────────┘

           ┌──────────────────────────────────────────┐
           │             Redis (ElastiCache)           │
           │  • API response cache (vendor scores)     │
           │  • Crawl job queues (RPUSH/BLPOP)         │
           │  • Rate-limit counters (NVD API)          │
           │  • Session tokens                         │
           └──────────────────────────────────────────┘

  ┌───────────────────────────────────────────────────────┐
  │                AWS Lambda + EventBridge                │
  │                                                       │
  │  ┌─────────────────┐  ┌──────────────────────────┐   │
  │  │  nvd-poller      │  │  EventBridge Rules        │   │
  │  │  (every 2h)      │  │  • nvd-scan:   0 */2 * * *│  │
  │  └─────────────────┘  │  • dns-scan:   */15 * * * *│  │
  │  ┌─────────────────┐  │  • ssl-scan:   0 6 * * *  │   │
  │  │  dns-monitor     │  │  • breach-scan:0 */4 * * *│  │
  │  │  (every 15 min)  │  └──────────────────────────┘   │
  │  └─────────────────┘                                  │
  │  ┌─────────────────┐                                  │
  │  │  ssl-checker     │                                  │
  │  │  (daily 06:00)   │                                  │
  │  └─────────────────┘                                  │
  │  ┌─────────────────┐                                  │
  │  │  breach-feed     │                                  │
  │  │  (every 4h)      │                                  │
  │  └─────────────────┘                                  │
  └───────────────────────────────────────────────────────┘
```

---

## Data Flow

### Crawl → Storage Pipeline

```
EventBridge trigger
       │
       ▼
Lambda (Python crawler)
  1. Fetch raw data (NVD API / DNS resolver / TLS handshake / breach feed)
  2. Normalize to canonical scan result schema
  3. POST /internal/ingest (signed with shared secret)
       │
       ▼
Go API — IngestHandler
  1. Validate payload signature
  2. Persist ScanResult to ClickHouse (async, buffered writer)
  3. Trigger risk score recomputation via Redis pub/sub
       │
       ▼
RiskScoreService
  1. Pull last N scan results from ClickHouse per vendor
  2. Apply weighted scoring rules (CVE CVSS × weight, DNS change score, SSL score, breach score)
  3. Write new RiskScore row to ClickHouse
  4. Cache current score in Redis (TTL 5 min)
  5. Evaluate AlertPolicies — publish alert events if thresholds crossed
       │
       ▼
AlertDispatcher
  1. Read alert events from Redis stream
  2. Deduplicate (per vendor × policy, 1h window)
  3. Deliver via configured channels (Slack / PagerDuty / email via SES)
```

### Read Path (API → UI)

```
Browser → GET /api/v1/vendors/:id/score
            │
            ▼ Redis cache hit?
           Yes → return cached score (P99 < 5ms)
            │
            No  → ClickHouse query (last computed score row)
                  cache result → return (P99 < 50ms)
```

---

## Component Responsibilities

### Go API (`backend/`)

| Layer       | Package                   | Responsibility                                              |
|-------------|---------------------------|-------------------------------------------------------------|
| Handler     | `internal/handler`        | HTTP request parsing, input validation, response marshaling |
| Service     | `internal/service`        | Business logic, orchestration, policy evaluation            |
| Repository  | `internal/repository`     | SQL/ClickHouse queries, cache reads/writes                  |
| Domain      | `internal/domain`         | Struct definitions, value objects, constants                |
| Middleware  | `internal/middleware`     | JWT auth, request logging (zap), rate limiting, CORS        |
| Config      | `config/`                 | Viper-based config loading with env override                |

### Python Crawlers (`crawlers/`)

Each crawler is a self-contained Lambda function with its own `requirements.txt`. They share a thin common library (`crawlers/lib/`) for HTTP retry logic and the internal ingest API client.

| Crawler       | Trigger       | Data Source                        | Output Model   |
|---------------|---------------|------------------------------------|----------------|
| `nvd/`        | Every 2h      | `services.nvd.nist.gov/rest/json/cves/2.0` | `CveRecord`  |
| `dns/`        | Every 15 min  | Authoritative DNS + passive DNS    | `DnsRecord`    |
| `ssl/`        | Daily 06:00   | TLS handshake to vendor domains    | `SslCert`      |
| `breach/`     | Every 4h      | HIBP API + OSS breach feeds        | `BreachEvent`  |

### ClickHouse Schema Design

ClickHouse stores all time-series operational data. Tables use `ReplicatedMergeTree` in production (single-node `MergeTree` locally) with `ORDER BY (vendor_id, scanned_at)` to enable fast per-vendor time-range scans.

Materialized views pre-aggregate daily and hourly rollups to support the trending charts in the UI without full-table scans.

### Redis Usage Patterns

| Key Pattern                         | Type   | TTL    | Purpose                            |
|-------------------------------------|--------|--------|------------------------------------|
| `vs:score:{vendor_id}`              | String | 5 min  | Cached current risk score JSON     |
| `vs:crawl:queue:{type}`             | List   | —      | FIFO crawl job queues              |
| `vs:alert:dedup:{vendor_id}:{hash}` | String | 1h     | Alert deduplication                |
| `vs:ratelimit:nvd:{minute}`         | String | 60s    | NVD API rate limit counter         |
| `vs:session:{token_hash}`           | Hash   | 24h    | JWT session data                   |

---

## Scaling Notes

**API Tier**: Horizontal scaling via ECS service auto-scaling on CPU/request-count metrics. The API is stateless (all state in Postgres/ClickHouse/Redis), so scaling is straightforward. Target: 10 ECS tasks at 70% CPU trigger.

**ClickHouse**: Started as single EC2 `r6g.2xlarge` with gp3 SSD. When scan result ingestion exceeds ~50M rows/day, migrate to a 3-shard × 2-replica `ReplicatedMergeTree` cluster. Sharding key: `cityHash64(vendor_id)`.

**Crawlers**: Lambda concurrency is per-function. DNS monitor runs with concurrency=50 (one per vendor batch). NVD poller is naturally sequential due to NVD's rate limit (50 req/30s with API key). SSL checker parallelizes with `asyncio` using semaphore(20).

**PostgreSQL**: Single RDS `db.t4g.medium` for the config store — write volume is low (vendor additions, policy changes). If multi-region deployment is needed, use RDS read replicas for the API read path with write-through to primary.

**Alerting latency**: P99 target for CVE alert delivery is <5 minutes from NVD publication to Slack/PagerDuty notification. Current architecture achieves this via 2h crawl window + immediate risk score recomputation + Redis stream-based dispatcher.
