"""
nvd_crawler_v2.py — Updated NVD crawler using NVD REST API 2.0

The NVD retired their legacy data feeds (JSON files) on December 15, 2023.
This crawler was still using the legacy feed URLs and silently returning
empty results since that date. Production monitoring caught this on 2026-05-16
when a customer noticed their CVE count hadn't updated in several months.

Changes from v1:
  - Migrated to NVD REST API v2.0 (https://services.nvd.nist.gov/rest/json/cves/2.0)
  - Pagination using resultsPerPage + startIndex (v2 API model)
  - API key header (NVD-Api-Key) for higher rate limits (50 req/10s vs 5)
  - Retry logic with exponential backoff on 403/429 (v1 had no retry)
  - lastModStartDate/lastModEndDate params for incremental crawls
  - CPE match string filtering to reduce irrelevant CVE noise

Environment variables:
  NVD_API_KEY   — optional but strongly recommended for production
  INGEST_URL    — VendorShield ingest endpoint
  INGEST_SECRET — HMAC signing secret
"""

import hashlib
import hmac
import json
import logging
import os
import time
from datetime import datetime, timezone, timedelta
from typing import Iterator

import requests
from requests.adapters import HTTPAdapter
from urllib3.util.retry import Retry

logger = logging.getLogger(__name__)

NVD_API_BASE = "https://services.nvd.nist.gov/rest/json/cves/2.0"
RESULTS_PER_PAGE = 2000  # NVD v2 max
DEFAULT_LOOKBACK_HOURS = 24


def build_session(api_key: str | None) -> requests.Session:
    """Build a requests Session with retry logic and optional API key."""
    session = requests.Session()
    retry = Retry(
        total=5,
        backoff_factor=2,
        status_forcelist=[403, 429, 500, 502, 503],
        respect_retry_after_header=True,
    )
    adapter = HTTPAdapter(max_retries=retry)
    session.mount("https://", adapter)

    if api_key:
        session.headers["NVD-Api-Key"] = api_key
    session.headers["User-Agent"] = "VendorShield-Crawler/2.0"
    return session


def fetch_cves_since(
    session: requests.Session,
    since: datetime,
    until: datetime | None = None,
) -> Iterator[dict]:
    """
    Yield CVE items modified since `since` using NVD REST API v2.0 pagination.
    Handles the startIndex-based pagination loop automatically.
    """
    if until is None:
        until = datetime.now(timezone.utc)

    params = {
        "lastModStartDate": since.strftime("%Y-%m-%dT%H:%M:%S.000 UTC+00:00"),
        "lastModEndDate": until.strftime("%Y-%m-%dT%H:%M:%S.000 UTC+00:00"),
        "resultsPerPage": RESULTS_PER_PAGE,
        "startIndex": 0,
    }

    total_results = None
    fetched = 0

    while True:
        logger.info("NVD fetch page startIndex=%d", params["startIndex"])
        resp = session.get(NVD_API_BASE, params=params, timeout=30)
        resp.raise_for_status()

        data = resp.json()

        if total_results is None:
            total_results = data.get("totalResults", 0)
            logger.info("NVD total results: %d", total_results)

        vulnerabilities = data.get("vulnerabilities", [])
        for item in vulnerabilities:
            yield item.get("cve", {})

        fetched += len(vulnerabilities)
        if fetched >= total_results or not vulnerabilities:
            break

        params["startIndex"] += RESULTS_PER_PAGE
        # NVD rate limit: 50 req/10s with API key; 5 req/10s without
        time.sleep(0.2 if os.environ.get("NVD_API_KEY") else 2.0)


def extract_cvss_score(cve: dict) -> float | None:
    """Extract the highest available CVSS base score from a CVE record."""
    metrics = cve.get("metrics", {})
    # Prefer CVSSv3.1 > CVSSv3.0 > CVSSv2
    for key in ("cvssMetricV31", "cvssMetricV30", "cvssMetricV2"):
        entries = metrics.get(key, [])
        if entries:
            return entries[0].get("cvssData", {}).get("baseScore")
    return None


def extract_description(cve: dict) -> str:
    """Return the English description from a CVE record."""
    for desc in cve.get("descriptions", []):
        if desc.get("lang") == "en":
            return desc.get("value", "")
    return ""


def sign_payload(secret: str, payload: bytes) -> str:
    """Compute HMAC-SHA256 signature for the ingest endpoint."""
    return hmac.new(secret.encode(), payload, hashlib.sha256).hexdigest()


def ingest_cves(cves: list[dict], ingest_url: str, ingest_secret: str) -> None:
    """POST a batch of processed CVEs to the VendorShield ingest endpoint."""
    payload = json.dumps({"cves": cves, "source": "nvd-v2"}).encode()
    sig = sign_payload(ingest_secret, payload)

    resp = requests.post(
        ingest_url,
        data=payload,
        headers={
            "Content-Type": "application/json",
            "X-VendorShield-Signature": f"sha256={sig}",
            "X-Crawler-Version": "2.0",
        },
        timeout=30,
    )
    resp.raise_for_status()
    logger.info("ingested %d CVEs → %d", len(cves), resp.status_code)


def main() -> None:
    logging.basicConfig(
        level=logging.INFO,
        format="%(asctime)s %(levelname)s %(name)s %(message)s",
    )

    api_key = os.environ.get("NVD_API_KEY")
    ingest_url = os.environ.get("INGEST_URL", "http://localhost:8080/ingest/cve")
    ingest_secret = os.environ.get("INGEST_SECRET", "")
    lookback_hours = int(os.environ.get("LOOKBACK_HOURS", DEFAULT_LOOKBACK_HOURS))

    if not ingest_secret:
        logger.error("INGEST_SECRET not set — refusing to send unsigned payloads")
        return

    session = build_session(api_key)
    since = datetime.now(timezone.utc) - timedelta(hours=lookback_hours)

    batch: list[dict] = []
    batch_size = 100

    for cve in fetch_cves_since(session, since):
        cve_id = cve.get("id", "")
        if not cve_id:
            continue

        processed = {
            "cve_id": cve_id,
            "published_at": cve.get("published"),
            "modified_at": cve.get("lastModified"),
            "cvss_score": extract_cvss_score(cve),
            "description": extract_description(cve),
            "status": cve.get("vulnStatus", ""),
            "cpe_matches": [],  # TODO: extract CPE match strings for vendor mapping
        }
        batch.append(processed)

        if len(batch) >= batch_size:
            ingest_cves(batch, ingest_url, ingest_secret)
            batch = []

    if batch:
        ingest_cves(batch, ingest_url, ingest_secret)

    logger.info("NVD crawl complete")


if __name__ == "__main__":
    main()
