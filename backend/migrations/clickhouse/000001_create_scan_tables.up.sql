-- ClickHouse Migration: 000001 Create core scan result tables
-- Note: ClickHouse SQL is NOT standard SQL. Syntax differences apply.
-- Run via: clickhouse-client --multiquery < 000001_create_scan_tables.up.sql

-- ── scan_results ────────────────────────────────────────────────────────────
-- Central append-only table for all crawler output.
-- Heterogeneous payload lives in data_json; typed sub-tables (cve_records etc.)
-- contain normalized data for efficient querying.
CREATE TABLE IF NOT EXISTS scan_results
(
    scan_id            UUID            NOT NULL,
    vendor_id          UUID            NOT NULL,
    crawler_type       LowCardinality(String) NOT NULL,
    scanned_at         DateTime64(3, 'UTC') NOT NULL,
    status             LowCardinality(String) NOT NULL,
    data_json          String          NOT NULL,
    error_msg          Nullable(String),
    lambda_request_id  String          NOT NULL DEFAULT '',

    INDEX idx_vendor_type (vendor_id, crawler_type) TYPE bloom_filter GRANULARITY 4,
    INDEX idx_scanned_at (scanned_at) TYPE minmax GRANULARITY 1
)
ENGINE = MergeTree()
PARTITION BY toYYYYMM(scanned_at)
ORDER BY (vendor_id, crawler_type, scanned_at)
TTL toDateTime(scanned_at) + INTERVAL 2 YEAR
SETTINGS index_granularity = 8192;

-- ── cve_records ─────────────────────────────────────────────────────────────
-- ReplacingMergeTree allows NVD CVE updates to be re-ingested cleanly.
-- Dedup key: (vendor_id, cve_id); version: modified_at
CREATE TABLE IF NOT EXISTS cve_records
(
    cve_id          String          NOT NULL,
    vendor_id       UUID            NOT NULL,
    published_at    DateTime64(3, 'UTC') NOT NULL,
    modified_at     DateTime64(3, 'UTC') NOT NULL,
    severity        LowCardinality(String) NOT NULL,
    cvss_score      Float32         NOT NULL,
    cvss_vector     String          NOT NULL DEFAULT '',
    description     String          NOT NULL,
    affected_cpes   Array(String)   NOT NULL,
    has_exploit     UInt8           NOT NULL DEFAULT 0,
    patch_available UInt8           NOT NULL DEFAULT 0,
    ingested_at     DateTime64(3, 'UTC') NOT NULL DEFAULT now64()
)
ENGINE = ReplacingMergeTree(modified_at)
PARTITION BY toYYYYMM(published_at)
ORDER BY (vendor_id, cve_id)
SETTINGS index_granularity = 8192;

-- ── dns_records ─────────────────────────────────────────────────────────────
CREATE TABLE IF NOT EXISTS dns_records
(
    vendor_id      UUID            NOT NULL,
    domain         String          NOT NULL,
    record_type    LowCardinality(String) NOT NULL,
    record_value   String          NOT NULL,
    ttl            UInt32          NOT NULL,
    is_change      UInt8           NOT NULL DEFAULT 0,
    previous_value Nullable(String),
    scanned_at     DateTime64(3, 'UTC') NOT NULL
)
ENGINE = MergeTree()
PARTITION BY toYYYYMM(scanned_at)
ORDER BY (vendor_id, domain, record_type, scanned_at)
TTL toDateTime(scanned_at) + INTERVAL 1 YEAR
SETTINGS index_granularity = 8192;

-- ── ssl_certs ───────────────────────────────────────────────────────────────
CREATE TABLE IF NOT EXISTS ssl_certs
(
    vendor_id        UUID            NOT NULL,
    hostname         String          NOT NULL,
    port             UInt16          NOT NULL DEFAULT 443,
    serial_number    String          NOT NULL,
    subject_cn       String          NOT NULL,
    issuer_org       String          NOT NULL,
    not_before       DateTime        NOT NULL,
    not_after        DateTime        NOT NULL,
    days_until_expiry Int32          NOT NULL,
    signature_alg    String          NOT NULL,
    is_self_signed   UInt8           NOT NULL DEFAULT 0,
    chain_valid      UInt8           NOT NULL DEFAULT 1,
    chain_error      Nullable(String),
    tls_version      LowCardinality(String) NOT NULL,
    scanned_at       DateTime64(3, 'UTC') NOT NULL
)
ENGINE = MergeTree()
PARTITION BY toYYYYMM(scanned_at)
ORDER BY (vendor_id, hostname, scanned_at)
TTL toDateTime(scanned_at) + INTERVAL 1 YEAR
SETTINGS index_granularity = 8192;

-- ── risk_scores ─────────────────────────────────────────────────────────────
CREATE TABLE IF NOT EXISTS risk_scores
(
    vendor_id           UUID          NOT NULL,
    computed_at         DateTime64(3, 'UTC') NOT NULL,
    score               Float32       NOT NULL,
    cve_score           Float32       NOT NULL,
    dns_score           Float32       NOT NULL,
    ssl_score           Float32       NOT NULL,
    breach_score        Float32       NOT NULL,
    critical_cve_count  UInt16        NOT NULL DEFAULT 0,
    high_cve_count      UInt16        NOT NULL DEFAULT 0,
    open_ssl_issues     UInt8         NOT NULL DEFAULT 0,
    dns_changes_24h     UInt8         NOT NULL DEFAULT 0,
    score_version       UInt8         NOT NULL DEFAULT 1
)
ENGINE = MergeTree()
PARTITION BY toYYYYMM(computed_at)
ORDER BY (vendor_id, computed_at)
TTL toDateTime(computed_at) + INTERVAL 2 YEAR
SETTINGS index_granularity = 8192;

-- ── risk_scores_daily_mv — pre-aggregated daily rollup ──────────────────────
-- Powers the score history chart without full-table scans.
CREATE MATERIALIZED VIEW IF NOT EXISTS risk_scores_daily_mv
ENGINE = AggregatingMergeTree()
PARTITION BY toYYYYMM(day)
ORDER BY (vendor_id, day)
AS
SELECT
    vendor_id,
    toDate(computed_at)           AS day,
    avgState(score)               AS score_avg,
    maxState(score)               AS score_max,
    minState(score)               AS score_min,
    maxState(critical_cve_count)  AS critical_cve_max,
    maxState(high_cve_count)      AS high_cve_max
FROM risk_scores
GROUP BY vendor_id, day;
