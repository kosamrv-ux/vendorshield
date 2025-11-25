"""
VendorShield NVD CVE Poller — AWS Lambda handler.

Polls the NVD CVE 2.0 API for new and modified CVEs, matches them against
vendor product names, and submits findings to the VendorShield ingest endpoint.

Triggered by: EventBridge rule (cron: 0 */2 * * ? *)
Memory: 512 MB
Timeout: 5 minutes
"""
from __future__ import annotations

import json
import logging
import os
import time
import uuid
from datetime import datetime, timedelta, timezone
from typing import Any

import boto3
import httpx
from pydantic import ValidationError

from lib.ingest_client import ingest
from lib.models import CveData, CvssMetrics, IngestPayload, CrawlerType, ScanStatus

logger = logging.getLogger(__name__)
logger.setLevel(logging.INFO)

NVD_API_KEY = os.environ.get("NVD_API_KEY", "")
NVD_BASE_URL = os.environ.get(
    "NVD_API_BASE_URL", "https://services.nvd.nist.gov/rest/json/cves/2.0"
)
NVD_RESULTS_PER_PAGE = int(os.environ.get("NVD_RESULTS_PER_PAGE", "500"))

# How far back to look for CVE modifications on each run (slightly overlapping to avoid gaps)
LOOKBACK_HOURS = 2.5

# NVD rate limit: 50 req/30s with API key, 5 req/30s without
NVD_RATE_LIMIT_DELAY = 0.7 if NVD_API_KEY else 7.0

# SSM parameter prefix for vendor product names lookup
SSM_VENDORS_PARAM = os.environ.get("SSM_VENDORS_PARAM", "/vendorshield/vendor-products")


def lambda_handler(event: dict[str, Any], context: Any) -> dict[str, Any]:
    """Lambda entry point. Polls NVD and ingests matching CVEs."""
    run_id = getattr(context, "aws_request_id", str(uuid.uuid4()))
    logger.info("NVD crawler starting (run_id=%s)", run_id)

    try:
        vendor_products = load_vendor_products()
        if not vendor_products:
            logger.warning("No vendor products configured — nothing to match against NVD")
            return {"status": "skipped", "reason": "no vendor products"}

        cutoff = datetime.now(tz=timezone.utc) - timedelta(hours=LOOKBACK_HOURS)
        cves = fetch_recent_cves(cutoff)
        logger.info("Fetched %d CVEs from NVD since %s", len(cves), cutoff.isoformat())

        matched = 0
        errors = 0
        for cve in cves:
            for vendor_id, product_names in vendor_products.items():
                if matches_vendor(cve, product_names):
                    try:
                        submit_cve(cve, vendor_id=vendor_id, lambda_request_id=run_id)
                        matched += 1
                    except Exception as exc:
                        logger.error(
                            "Failed to ingest CVE %s for vendor %s: %s",
                            cve.get("id"),
                            vendor_id,
                            exc,
                        )
                        errors += 1

        logger.info(
            "NVD crawler complete: %d CVEs fetched, %d matched, %d errors",
            len(cves),
            matched,
            errors,
        )
        return {
            "status": "ok",
            "cves_fetched": len(cves),
            "matches_submitted": matched,
            "errors": errors,
        }

    except Exception as exc:
        logger.exception("NVD crawler failed: %s", exc)
        raise


def fetch_recent_cves(since: datetime) -> list[dict[str, Any]]:
    """Fetch CVEs published or modified since the given datetime from NVD."""
    all_cves: list[dict[str, Any]] = []
    start_index = 0

    headers: dict[str, str] = {}
    if NVD_API_KEY:
        headers["apiKey"] = NVD_API_KEY

    with httpx.Client(timeout=30.0) as client:
        while True:
            params = {
                "lastModStartDate": since.strftime("%Y-%m-%dT%H:%M:%S.000"),
                "lastModEndDate": datetime.now(tz=timezone.utc).strftime("%Y-%m-%dT%H:%M:%S.000"),
                "resultsPerPage": NVD_RESULTS_PER_PAGE,
                "startIndex": start_index,
            }

            response = client.get(NVD_BASE_URL, params=params, headers=headers)
            response.raise_for_status()
            data = response.json()

            vulnerabilities = data.get("vulnerabilities", [])
            all_cves.extend(vulnerabilities)

            total = data.get("totalResults", 0)
            logger.info(
                "NVD page: startIndex=%d, retrieved=%d, total=%d",
                start_index,
                len(vulnerabilities),
                total,
            )

            start_index += len(vulnerabilities)
            if start_index >= total or not vulnerabilities:
                break

            time.sleep(NVD_RATE_LIMIT_DELAY)

    return all_cves


def matches_vendor(cve_item: dict[str, Any], product_names: list[str]) -> bool:
    """Check if a CVE matches any of a vendor's product name keywords.

    The match is case-insensitive substring check against CVE descriptions
    and affected product CPEs.
    """
    cve = cve_item.get("cve", {})
    descriptions = " ".join(
        d.get("value", "") for d in cve.get("descriptions", []) if d.get("lang") == "en"
    ).lower()

    configs_text = json.dumps(cve.get("configurations", {})).lower()
    combined = descriptions + " " + configs_text

    return any(name.lower() in combined for name in product_names)


def submit_cve(cve_item: dict[str, Any], vendor_id: str, lambda_request_id: str) -> None:
    """Parse a raw NVD CVE item and submit it to the ingest endpoint."""
    cve = cve_item.get("cve", {})
    cve_id = cve.get("id", "")

    # Extract English description
    descriptions = [
        d.get("value", "")
        for d in cve.get("descriptions", [])
        if d.get("lang") == "en"
    ]

    # Extract CVSS metrics (prefer CVSS v3.1, fall back to v3.0, then v2)
    cvss = extract_cvss(cve)

    # Extract CPEs from configurations
    cpes: list[str] = []
    for config in cve.get("configurations", []):
        for node in config.get("nodes", []):
            for cpe_match in node.get("cpeMatch", []):
                if cpe_match.get("vulnerable"):
                    cpes.append(cpe_match.get("criteria", ""))

    cve_data = CveData(
        cve_id=cve_id,
        published=cve.get("published", datetime.now(tz=timezone.utc).isoformat()),
        last_modified=cve.get("lastModified", datetime.now(tz=timezone.utc).isoformat()),
        descriptions=descriptions,
        cvss_metrics=cvss,
        affected_cpes=cpes[:50],  # Cap at 50 CPEs to limit payload size
        has_exploit=bool(cve.get("cisaExploitAdd")),
        patch_available=False,  # Would require additional EPSS/patch feed lookup
    )

    payload = IngestPayload(
        vendor_id=uuid.UUID(vendor_id),
        crawler_type=CrawlerType.CVE,
        scanned_at=datetime.now(tz=timezone.utc),
        status=ScanStatus.OK,
        data=cve_data.model_dump(mode="json"),
        lambda_request_id=lambda_request_id,
    )

    ingest(payload)


def extract_cvss(cve: dict[str, Any]) -> CvssMetrics | None:
    """Extract the highest-priority CVSS metrics from a CVE entry."""
    metrics = cve.get("metrics", {})

    for version_key in ["cvssMetricV31", "cvssMetricV30", "cvssMetricV2"]:
        entries = metrics.get(version_key, [])
        if entries:
            primary = next(
                (e for e in entries if e.get("type") == "Primary"),
                entries[0],
            )
            cvss_data = primary.get("cvssData", {})
            return CvssMetrics(
                version=cvss_data.get("version", ""),
                vector_string=cvss_data.get("vectorString", ""),
                base_score=float(cvss_data.get("baseScore", 0.0)),
                base_severity=cvss_data.get("baseSeverity", primary.get("baseSeverity", "NONE")),
            )

    return None


def load_vendor_products() -> dict[str, list[str]]:
    """Load vendor ID → product name list mapping from SSM Parameter Store.

    Returns a dict of {vendor_uuid: [product_name, ...]}

    In production, this is a JSON blob stored in SSM.
    Falls back to env var VENDOR_PRODUCTS_JSON for local development.
    """
    # Local dev fallback
    local_json = os.environ.get("VENDOR_PRODUCTS_JSON")
    if local_json:
        return json.loads(local_json)

    try:
        ssm = boto3.client("ssm")
        response = ssm.get_parameter(Name=SSM_VENDORS_PARAM, WithDecryption=False)
        return json.loads(response["Parameter"]["Value"])
    except Exception as exc:
        logger.error("Failed to load vendor products from SSM %s: %s", SSM_VENDORS_PARAM, exc)
        return {}
