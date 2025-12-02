"""
VendorShield DNS Monitor — AWS Lambda handler.

For each active vendor domain, resolves DNS records (A, AAAA, MX, NS, CNAME)
and compares them against the previous scan to detect changes.

Triggered by: EventBridge rule (cron: */15 * * * ? *)
Memory: 256 MB
Timeout: 3 minutes
"""
from __future__ import annotations

import asyncio
import json
import logging
import os
import uuid
from datetime import datetime, timezone
from typing import Any

import boto3
import dns.asyncresolver
import dns.resolver

from lib.ingest_client import ingest
from lib.models import IngestPayload, CrawlerType, ScanStatus, DnsData, DnsRecordData

logger = logging.getLogger(__name__)
logger.setLevel(logging.INFO)

RECORD_TYPES = ["A", "AAAA", "MX", "NS", "CNAME"]
MAX_CONCURRENT = int(os.environ.get("DNS_MAX_CONCURRENT", "50"))

# S3 bucket for storing previous DNS state (for change detection)
S3_BUCKET = os.environ.get("DNS_STATE_BUCKET", "vendorshield-dns-state")
S3_PREFIX = "dns-state/"


def lambda_handler(event: dict[str, Any], context: Any) -> dict[str, Any]:
    """Lambda entry point. Resolves DNS for all active vendor domains."""
    run_id = getattr(context, "aws_request_id", str(uuid.uuid4()))
    logger.info("DNS monitor starting (run_id=%s)", run_id)

    vendors = load_active_vendors()
    if not vendors:
        return {"status": "skipped", "reason": "no active vendors"}

    results = asyncio.run(monitor_all(vendors, run_id))

    ok = sum(1 for r in results if r.get("ok"))
    changed = sum(1 for r in results if r.get("changed"))
    errors = len(results) - ok - changed

    logger.info(
        "DNS monitor complete: %d domains, %d ok, %d changed, %d errors",
        len(results),
        ok,
        changed,
        errors,
    )
    return {
        "status": "ok",
        "checked": len(results),
        "ok": ok,
        "changed": changed,
        "errors": errors,
    }


async def monitor_all(vendors: list[dict[str, str]], run_id: str) -> list[dict[str, Any]]:
    """Check all vendor domains concurrently."""
    semaphore = asyncio.Semaphore(MAX_CONCURRENT)
    tasks = [monitor_vendor(v, run_id, semaphore) for v in vendors]
    return await asyncio.gather(*tasks, return_exceptions=False)


async def monitor_vendor(
    vendor: dict[str, str],
    run_id: str,
    semaphore: asyncio.Semaphore,
) -> dict[str, Any]:
    """Resolve DNS for a single vendor domain and submit results."""
    vendor_id = vendor["vendor_id"]
    domain = vendor["primary_domain"]

    async with semaphore:
        try:
            resolver = dns.asyncresolver.Resolver()
            current_records = await resolve_all(resolver, domain)

            # Load previous state for change detection
            previous_records = load_previous_state(vendor_id, domain)
            has_changes = current_records != previous_records

            # Build ingest data
            record_data: list[DnsRecordData] = []
            for rtype, values in current_records.items():
                for value in values:
                    prev_values = previous_records.get(rtype, [])
                    is_change = has_changes and value not in prev_values
                    previous_value = prev_values[0] if prev_values and is_change else None
                    record_data.append(DnsRecordData(
                        record_type=rtype,
                        record_value=value,
                        ttl=300,  # Would need a separate TTL lookup
                        is_change=is_change,
                        previous_value=previous_value,
                    ))

            dns_data = DnsData(
                domain=domain,
                records=record_data,
                resolver_used=str(resolver.nameservers[0]) if resolver.nameservers else "",
            )

            status = ScanStatus.CHANGED if has_changes else ScanStatus.OK
            payload = IngestPayload(
                vendor_id=uuid.UUID(vendor_id),
                crawler_type=CrawlerType.DNS,
                scanned_at=datetime.now(tz=timezone.utc),
                status=status,
                data=dns_data.model_dump(mode="json"),
                lambda_request_id=run_id,
            )

            loop = asyncio.get_event_loop()
            await loop.run_in_executor(None, ingest, payload)

            if has_changes:
                save_current_state(vendor_id, domain, current_records)
                logger.info("DNS change detected for %s", domain)

            return {"ok": True, "changed": has_changes, "vendor_id": vendor_id, "domain": domain}

        except Exception as exc:
            logger.warning("DNS check failed for %s: %s", domain, exc)
            return {"ok": False, "changed": False, "vendor_id": vendor_id, "domain": domain, "error": str(exc)}


async def resolve_all(resolver: dns.asyncresolver.Resolver, domain: str) -> dict[str, list[str]]:
    """Resolve all relevant record types for a domain."""
    results: dict[str, list[str]] = {}

    for rtype in RECORD_TYPES:
        try:
            answer = await resolver.resolve(domain, rtype)
            results[rtype] = sorted(str(r) for r in answer)
        except (dns.resolver.NXDOMAIN, dns.resolver.NoAnswer, dns.resolver.NoNameservers):
            pass
        except Exception as exc:
            logger.debug("Could not resolve %s %s: %s", rtype, domain, exc)

    return results


def load_previous_state(vendor_id: str, domain: str) -> dict[str, list[str]]:
    """Load the previously observed DNS state from S3."""
    if os.environ.get("DNS_STATE_LOCAL"):
        return {}  # Local dev: always treat as first run

    try:
        s3 = boto3.client("s3")
        key = f"{S3_PREFIX}{vendor_id}/{domain}.json"
        response = s3.get_object(Bucket=S3_BUCKET, Key=key)
        return json.loads(response["Body"].read())
    except s3.exceptions.NoSuchKey:  # type: ignore[attr-defined]
        return {}
    except Exception as exc:
        logger.warning("Failed to load DNS state for %s: %s", domain, exc)
        return {}


def save_current_state(vendor_id: str, domain: str, state: dict[str, list[str]]) -> None:
    """Save the current DNS state to S3 for comparison on the next run."""
    if os.environ.get("DNS_STATE_LOCAL"):
        return

    try:
        s3 = boto3.client("s3")
        key = f"{S3_PREFIX}{vendor_id}/{domain}.json"
        s3.put_object(
            Bucket=S3_BUCKET,
            Key=key,
            Body=json.dumps(state).encode(),
            ContentType="application/json",
        )
    except Exception as exc:
        logger.warning("Failed to save DNS state for %s: %s", domain, exc)


def load_active_vendors() -> list[dict[str, str]]:
    """Load active vendor domains from SSM or env var."""
    local_json = os.environ.get("VENDOR_DOMAINS_JSON")
    if local_json:
        return json.loads(local_json)

    try:
        ssm = boto3.client("ssm")
        param = os.environ.get("SSM_VENDOR_DOMAINS_PARAM", "/vendorshield/vendor-domains")
        response = ssm.get_parameter(Name=param)
        return json.loads(response["Parameter"]["Value"])
    except Exception as exc:
        logger.error("Failed to load vendor domains: %s", exc)
        return []
