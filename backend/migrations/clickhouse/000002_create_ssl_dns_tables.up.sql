-- Migration 002: SSL certificate and DNS record observations
-- Uses ReplacingMergeTree for idempotent ingestion from crawlers.

-- SSL certificate observations
CREATE TABLE IF NOT EXISTS ssl_certs (
    vendor_id        UUID,
    hostname         String,
    port             UInt16,
    serial_number    String,
    subject_cn       String,
    issuer_org       String,
    not_before       DateTime,
    not_after        DateTime,
    days_until_expiry Int32,
    signature_alg    String,
    is_self_signed   Bool,
    chain_valid      Bool,
    chain_error      Nullable(String),
    tls_version      String,
    scanned_at       DateTime
) ENGINE = ReplacingMergeTree(scanned_at)
  PARTITION BY toYYYYMM(scanned_at)
  ORDER BY (vendor_id, hostname, port, scanned_at)
  TTL scanned_at + INTERVAL 2 YEAR;

-- DNS record observations (with change detection)
CREATE TABLE IF NOT EXISTS dns_records (
    vendor_id      UUID,
    domain         String,
    record_type    LowCardinality(String),  -- A, AAAA, MX, NS, CNAME, TXT, etc.
    record_value   String,
    ttl            UInt32,
    is_change      Bool,
    previous_value Nullable(String),
    scanned_at     DateTime
) ENGINE = MergeTree()
  PARTITION BY toYYYYMM(scanned_at)
  ORDER BY (vendor_id, domain, record_type, scanned_at)
  TTL scanned_at + INTERVAL 1 YEAR;

-- Index for change queries
-- ClickHouse doesn't support secondary indexes the same way as RDBMS,
-- but we can use a projection to speed up the changes-only filter.
ALTER TABLE dns_records
    ADD PROJECTION dns_changes_proj (
        SELECT vendor_id, domain, record_type, record_value, ttl, is_change, previous_value, scanned_at
        WHERE is_change = true
        ORDER BY (vendor_id, scanned_at DESC)
    );

COMMENT ON TABLE ssl_certs IS 'TLS certificate observations per vendor hostname, one row per scan';
