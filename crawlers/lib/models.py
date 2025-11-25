"""
Shared Pydantic models for VendorShield crawler payloads.
These models define the schema for the internal ingest API endpoint.
"""
from __future__ import annotations

import uuid
from datetime import datetime
from enum import Enum
from typing import Any

from pydantic import BaseModel, Field, field_validator


class CrawlerType(str, Enum):
    CVE = "cve"
    DNS = "dns"
    SSL = "ssl"
    BREACH = "breach"


class ScanStatus(str, Enum):
    OK = "ok"
    ERROR = "error"
    CHANGED = "changed"


class IngestPayload(BaseModel):
    """Payload submitted to POST /api/internal/ingest by each crawler Lambda."""

    vendor_id: uuid.UUID
    crawler_type: CrawlerType
    scanned_at: datetime
    status: ScanStatus
    data: dict[str, Any] = Field(default_factory=dict)
    error_msg: str | None = None
    lambda_request_id: str = ""

    model_config = {"use_enum_values": True}


# ── CVE data model ────────────────────────────────────────────────────────────

class CvssMetrics(BaseModel):
    version: str
    vector_string: str
    base_score: float
    base_severity: str


class CveData(BaseModel):
    """Data payload for crawler_type='cve'."""

    cve_id: str = Field(pattern=r"CVE-\d{4}-\d+")
    published: datetime
    last_modified: datetime
    descriptions: list[str]
    cvss_metrics: CvssMetrics | None = None
    affected_cpes: list[str] = Field(default_factory=list)
    has_exploit: bool = False
    patch_available: bool = False

    @field_validator("cve_id")
    @classmethod
    def cve_id_uppercase(cls, v: str) -> str:
        return v.upper()


# ── DNS data model ────────────────────────────────────────────────────────────

class DnsRecordData(BaseModel):
    record_type: str  # A, AAAA, MX, NS, CNAME, TXT
    record_value: str
    ttl: int
    is_change: bool = False
    previous_value: str | None = None


class DnsData(BaseModel):
    """Data payload for crawler_type='dns'."""

    domain: str
    records: list[DnsRecordData]
    resolver_used: str = ""
    query_time_ms: float = 0.0


# ── SSL data model ────────────────────────────────────────────────────────────

class SslData(BaseModel):
    """Data payload for crawler_type='ssl'."""

    hostname: str
    port: int = 443
    serial_number: str
    subject_cn: str
    issuer_org: str
    not_before: datetime
    not_after: datetime
    days_until_expiry: int
    signature_algorithm: str
    is_self_signed: bool = False
    chain_valid: bool = True
    chain_error: str | None = None
    tls_version: str  # TLSv1.2, TLSv1.3


# ── Breach data model ─────────────────────────────────────────────────────────

class BreachData(BaseModel):
    """Data payload for crawler_type='breach'."""

    source_url: str
    breach_date: str | None = None  # ISO date string, e.g. "2025-09-01"
    record_count: int | None = None
    data_types: list[str] = Field(default_factory=list)
    severity: str  # low, medium, high, critical
    raw_summary: str | None = None
