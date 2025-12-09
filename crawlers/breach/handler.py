"""
Breach disclosure crawler Lambda handler.

Polls Have I Been Pwned (HIBP) enterprise API and a configurable list of
RSS/Atom breach disclosure feeds.  When a breach is matched to a monitored
vendor domain, the event is forwarded to the VendorShield ingest endpoint.

Environment variables:
    INGEST_URL           – full URL of /api/v1/ingest
    INGEST_SECRET        – HMAC-SHA256 signing secret
    HIBP_API_KEY         – Have I Been Pwned Enterprise API key (optional)
    VENDOR_SSM_PATH      – SSM parameter path with vendor JSON list
    BREACH_FEEDS_SSM     – SSM parameter path with JSON list of feed URLs
    S3_BUCKET            – bucket for storing last-seen breach IDs per vendor
"""

from __future__ import annotations

import asyncio
import json
import logging
import os
import re
import time
from datetime import datetime, timezone
from typing import Any

import boto3
import feedparser  # type: ignore[import-untyped]
import httpx

from lib.ingest_client import ingest
from lib.models import BreachData, IngestPayload

logger = logging.getLogger(__name__)
logger.setLevel(logging.INFO)

INGEST_URL = os.environ["INGEST_URL"]
INGEST_SECRET = os.environ["INGEST_SECRET"]
HIBP_API_KEY = os.environ.get("HIBP_API_KEY", "")
VENDOR_SSM_PATH = os.environ.get("VENDOR_SSM_PATH", "/vendorshield/vendors")
BREACH_FEEDS_SSM = os.environ.get("BREACH_FEEDS_SSM", "/vendorshield/breach_feeds")
S3_BUCKET = os.environ.get("S3_BUCKET", "")

ssm = boto3.client("ssm")
s3 = boto3.client("s3") if S3_BUCKET else None


# ---------------------------------------------------------------------------
# Helpers
# ---------------------------------------------------------------------------

def _load_ssm_json(path: str, default: Any = None) -> Any:
    try:
        resp = ssm.get_parameter(Name=path, WithDecryption=True)
        return json.loads(resp["Parameter"]["Value"])
    except Exception:  # noqa: BLE001
        logger.warning("SSM parameter not found: %s", path)
        return default


def _seen_key(vendor_id: str) -> str:
    return f"breach-seen/{vendor_id}.json"


def _load_seen(vendor_id: str) -> set[str]:
    if not s3:
        return set()
    try:
        obj = s3.get_object(Bucket=S3_BUCKET, Key=_seen_key(vendor_id))
        return set(json.loads(obj["Body"].read()))
    except s3.exceptions.NoSuchKey:  # type: ignore[union-attr]
        return set()
    except Exception:  # noqa: BLE001
        return set()


def _save_seen(vendor_id: str, ids: set[str]) -> None:
    if not s3:
        return
    s3.put_object(
        Bucket=S3_BUCKET,
        Key=_seen_key(vendor_id),
        Body=json.dumps(list(ids)),
        ContentType="application/json",
    )


def _domain_matches(text: str, domains: list[str]) -> bool:
    """Case-insensitive check whether any vendor domain appears in text."""
    text_lower = text.lower()
    return any(d.lower() in text_lower for d in domains)


# ---------------------------------------------------------------------------
# HIBP Enterprise
# ---------------------------------------------------------------------------

async def _poll_hibp(
    client: httpx.AsyncClient,
    vendor_id: str,
    domains: list[str],
) -> list[BreachData]:
    """
    Query HIBP enterprise /breaches endpoint and filter by vendor domain.
    Returns matching BreachData objects for new breaches only.
    """
    if not HIBP_API_KEY:
        return []

    results: list[BreachData] = []
    seen = _load_seen(vendor_id)
    new_ids: set[str] = set()

    try:
        resp = await client.get(
            "https://haveibeenpwned.com/api/v3/breaches",
            headers={"hibp-api-key": HIBP_API_KEY},
            timeout=20,
        )
        resp.raise_for_status()
        breaches = resp.json()
    except httpx.HTTPError as exc:
        logger.error("HIBP request failed: %s", exc)
        return []

    for breach in breaches:
        name: str = breach.get("Name", "")
        breach_domain: str = breach.get("Domain", "")
        description: str = breach.get("Description", "")
        breach_date: str = breach.get("BreachDate", "")
        pwn_count: int = breach.get("PwnCount", 0)
        data_classes: list[str] = breach.get("DataClasses", [])

        if not _domain_matches(
            f"{name} {breach_domain} {description}", domains
        ):
            continue

        breach_id = f"hibp:{name}"
        if breach_id in seen:
            continue

        new_ids.add(breach_id)
        results.append(
            BreachData(
                source="hibp",
                breach_id=breach_id,
                title=name,
                domain=breach_domain or domains[0],
                disclosed_at=breach_date or datetime.now(timezone.utc).isoformat(),
                records_affected=pwn_count,
                data_classes=data_classes,
                description=description[:500] if description else "",
            )
        )

    if new_ids:
        seen.update(new_ids)
        _save_seen(vendor_id, seen)

    return results


# ---------------------------------------------------------------------------
# RSS / Atom feeds
# ---------------------------------------------------------------------------

_RECORDS_PATTERN = re.compile(r"(\d[\d,]+)\s*(records?|accounts?|users?|emails?)", re.I)


def _extract_record_count(text: str) -> int:
    m = _RECORDS_PATTERN.search(text)
    if not m:
        return 0
    return int(m.group(1).replace(",", ""))


async def _poll_feed(
    client: httpx.AsyncClient,
    feed_url: str,
    vendor_id: str,
    domains: list[str],
) -> list[BreachData]:
    seen = _load_seen(f"{vendor_id}-feed")
    new_ids: set[str] = set()
    results: list[BreachData] = []

    try:
        resp = await client.get(feed_url, timeout=20)
        resp.raise_for_status()
        feed = feedparser.parse(resp.text)
    except httpx.HTTPError as exc:
        logger.warning("Feed fetch failed %s: %s", feed_url, exc)
        return []

    for entry in feed.entries:
        title: str = getattr(entry, "title", "")
        summary: str = getattr(entry, "summary", "")
        link: str = getattr(entry, "link", "")
        published: str = getattr(entry, "published", "") or getattr(entry, "updated", "")
        entry_id: str = getattr(entry, "id", link)

        combined = f"{title} {summary}"
        if not _domain_matches(combined, domains):
            continue

        breach_id = f"feed:{entry_id}"
        if breach_id in seen:
            continue

        new_ids.add(breach_id)
        records = _extract_record_count(combined)
        results.append(
            BreachData(
                source="feed",
                breach_id=breach_id,
                title=title[:200],
                domain=domains[0],
                disclosed_at=published or datetime.now(timezone.utc).isoformat(),
                records_affected=records,
                data_classes=[],
                description=(summary[:500] if summary else ""),
            )
        )

    if new_ids:
        seen.update(new_ids)
        _save_seen(f"{vendor_id}-feed", seen)

    return results


# ---------------------------------------------------------------------------
# Core runner
# ---------------------------------------------------------------------------

async def _run(vendors: list[dict], feed_urls: list[str]) -> None:
    async with httpx.AsyncClient(
        follow_redirects=True,
        headers={"User-Agent": "VendorShield-BreachCrawler/1.0"},
    ) as client:
        sem = asyncio.Semaphore(5)

        async def process_vendor(vendor: dict) -> None:
            vendor_id: str = vendor["id"]
            domains: list[str] = vendor.get("domains", [vendor.get("primary_domain", "")])
            if not domains:
                return

            async with sem:
                # Collect breach events from all sources
                breach_items: list[BreachData] = []

                hibp_items = await _poll_hibp(client, vendor_id, domains)
                breach_items.extend(hibp_items)

                for feed_url in feed_urls:
                    feed_items = await _poll_feed(client, feed_url, vendor_id, domains)
                    breach_items.extend(feed_items)

                if not breach_items:
                    logger.debug("No new breaches for vendor %s", vendor_id)
                    return

                for breach in breach_items:
                    payload = IngestPayload(
                        vendor_id=vendor_id,
                        crawler_type="breach",
                        scan_timestamp=datetime.now(timezone.utc).isoformat(),
                        breach=breach,
                    )
                    ok = await ingest(INGEST_URL, INGEST_SECRET, payload, client)
                    status = "ok" if ok else "failed"
                    logger.info(
                        "breach=%s vendor=%s status=%s",
                        breach.breach_id,
                        vendor_id,
                        status,
                    )

        tasks = [process_vendor(v) for v in vendors]
        await asyncio.gather(*tasks)


# ---------------------------------------------------------------------------
# Lambda entrypoint
# ---------------------------------------------------------------------------

def handler(event: dict, context: object) -> dict:  # noqa: ARG001
    start = time.perf_counter()

    vendors: list[dict] = _load_ssm_json(VENDOR_SSM_PATH, [])
    feed_urls: list[str] = _load_ssm_json(BREACH_FEEDS_SSM, [])

    if not vendors:
        logger.warning("No vendors configured; skipping breach crawl")
        return {"status": "ok", "vendors_processed": 0}

    asyncio.run(_run(vendors, feed_urls))

    elapsed = time.perf_counter() - start
    logger.info("breach crawl completed in %.2fs for %d vendors", elapsed, len(vendors))
    return {"status": "ok", "vendors_processed": len(vendors), "elapsed_s": round(elapsed, 2)}
