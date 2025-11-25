"""
VendorShield SSL Certificate Checker — AWS Lambda handler.

For each active vendor's primary domain, opens a TLS connection,
extracts certificate metadata, and submits results to the ingest endpoint.
Uses asyncio with a semaphore to check 20 hostnames concurrently.

Triggered by: EventBridge rule (cron: 0 6 * * ? *)
Memory: 256 MB
Timeout: 5 minutes
"""
from __future__ import annotations

import asyncio
import logging
import os
import ssl
import socket
import uuid
from datetime import datetime, timezone, timedelta
from typing import Any

import boto3
from cryptography import x509
from cryptography.hazmat.backends import default_backend

from lib.ingest_client import ingest
from lib.models import IngestPayload, CrawlerType, ScanStatus, SslData

logger = logging.getLogger(__name__)
logger.setLevel(logging.INFO)

MAX_CONCURRENT = int(os.environ.get("SSL_MAX_CONCURRENT", "20"))
CONNECT_TIMEOUT = float(os.environ.get("SSL_CONNECT_TIMEOUT", "10"))


def lambda_handler(event: dict[str, Any], context: Any) -> dict[str, Any]:
    """Lambda entry point. Checks SSL certs for all active vendor domains."""
    run_id = getattr(context, "aws_request_id", str(uuid.uuid4()))
    logger.info("SSL checker starting (run_id=%s)", run_id)

    vendors = load_active_vendors()
    if not vendors:
        return {"status": "skipped", "reason": "no active vendors"}

    results = asyncio.run(check_all_vendors(vendors, run_id))

    ok_count = sum(1 for r in results if r.get("ok"))
    error_count = len(results) - ok_count

    logger.info(
        "SSL checker complete: %d checked, %d ok, %d errors",
        len(results),
        ok_count,
        error_count,
    )
    return {"status": "ok", "checked": len(results), "ok": ok_count, "errors": error_count}


async def check_all_vendors(
    vendors: list[dict[str, str]],
    lambda_request_id: str,
) -> list[dict[str, Any]]:
    """Run SSL checks for all vendors concurrently, bounded by a semaphore."""
    semaphore = asyncio.Semaphore(MAX_CONCURRENT)
    tasks = [check_vendor(v, lambda_request_id, semaphore) for v in vendors]
    return await asyncio.gather(*tasks, return_exceptions=False)


async def check_vendor(
    vendor: dict[str, str],
    lambda_request_id: str,
    semaphore: asyncio.Semaphore,
) -> dict[str, Any]:
    """Check the SSL cert for a single vendor hostname."""
    vendor_id = vendor["vendor_id"]
    hostname = vendor["primary_domain"]

    async with semaphore:
        loop = asyncio.get_event_loop()
        try:
            ssl_data = await loop.run_in_executor(None, fetch_cert, hostname)
            payload = IngestPayload(
                vendor_id=uuid.UUID(vendor_id),
                crawler_type=CrawlerType.SSL,
                scanned_at=datetime.now(tz=timezone.utc),
                status=ScanStatus.OK,
                data=ssl_data.model_dump(mode="json"),
                lambda_request_id=lambda_request_id,
            )
            await loop.run_in_executor(None, ingest, payload)
            return {"ok": True, "vendor_id": vendor_id, "hostname": hostname}
        except Exception as exc:
            logger.warning("SSL check failed for %s: %s", hostname, exc)
            payload = IngestPayload(
                vendor_id=uuid.UUID(vendor_id),
                crawler_type=CrawlerType.SSL,
                scanned_at=datetime.now(tz=timezone.utc),
                status=ScanStatus.ERROR,
                data={},
                error_msg=str(exc),
                lambda_request_id=lambda_request_id,
            )
            await loop.run_in_executor(None, ingest, payload)
            return {"ok": False, "vendor_id": vendor_id, "hostname": hostname, "error": str(exc)}


def fetch_cert(hostname: str, port: int = 443) -> SslData:
    """Open a TLS connection to the hostname and extract certificate details."""
    context = ssl.create_default_context()

    conn = socket.create_connection((hostname, port), timeout=CONNECT_TIMEOUT)
    tls_conn = context.wrap_socket(conn, server_hostname=hostname)

    try:
        # Get the DER-encoded cert from the TLS connection
        der_cert = tls_conn.getpeercert(binary_form=True)
        tls_version = tls_conn.version() or "unknown"
    finally:
        tls_conn.close()
        conn.close()

    if der_cert is None:
        raise ValueError(f"No certificate returned by {hostname}:{port}")

    cert = x509.load_der_x509_certificate(der_cert, default_backend())

    now = datetime.now(tz=timezone.utc)
    not_after = cert.not_valid_after_utc
    days_until_expiry = (not_after - now).days

    # Extract subject CN
    try:
        subject_cn = cert.subject.get_attributes_for_oid(x509.NameOID.COMMON_NAME)[0].value  # type: ignore[index]
    except IndexError:
        subject_cn = hostname

    # Extract issuer org
    try:
        issuer_org = cert.issuer.get_attributes_for_oid(x509.NameOID.ORGANIZATION_NAME)[0].value  # type: ignore[index]
    except IndexError:
        issuer_org = "Unknown"

    # Check if self-signed
    is_self_signed = cert.issuer == cert.subject

    return SslData(
        hostname=hostname,
        port=port,
        serial_number=str(cert.serial_number),
        subject_cn=str(subject_cn),
        issuer_org=str(issuer_org),
        not_before=cert.not_valid_before_utc,
        not_after=not_after,
        days_until_expiry=days_until_expiry,
        signature_algorithm=cert.signature_algorithm_oid.dotted_string,
        is_self_signed=is_self_signed,
        chain_valid=True,  # Basic validation — full chain check requires OCSP
        tls_version=tls_version,
    )


def load_active_vendors() -> list[dict[str, str]]:
    """Load {vendor_id, primary_domain} for all active vendors from SSM."""
    local_json = os.environ.get("VENDOR_DOMAINS_JSON")
    if local_json:
        import json
        return json.loads(local_json)

    try:
        ssm = boto3.client("ssm")
        param_name = os.environ.get("SSM_VENDOR_DOMAINS_PARAM", "/vendorshield/vendor-domains")
        response = ssm.get_parameter(Name=param_name, WithDecryption=False)
        import json
        return json.loads(response["Parameter"]["Value"])
    except Exception as exc:
        logger.error("Failed to load vendor domains: %s", exc)
        return []
