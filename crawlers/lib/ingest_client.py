"""
VendorShield internal ingest API client.

Handles HMAC-SHA256 request signing and submits scan results to
the Go API's /api/internal/ingest endpoint.
"""
from __future__ import annotations

import hashlib
import hmac
import json
import logging
import os
import time
from typing import Any

import httpx
from pydantic import BaseModel

logger = logging.getLogger(__name__)

_INGEST_SECRET = os.environ.get("CRAWLER_INGEST_SECRET", "")
_API_BASE_URL = os.environ.get("API_BASE_URL", "http://localhost:8080")
_INGEST_URL = f"{_API_BASE_URL}/api/internal/ingest"

# Retry settings
_MAX_RETRIES = 3
_RETRY_DELAYS = [1.0, 2.0, 5.0]  # seconds, exponential-ish


def sign_payload(body: bytes, secret: str) -> str:
    """Compute HMAC-SHA256 signature matching the Go API's verification logic.

    Returns the signature as 'sha256=<hex_digest>'.
    """
    mac = hmac.new(secret.encode(), body, hashlib.sha256)
    return f"sha256={mac.hexdigest()}"


def ingest(payload: BaseModel) -> dict[str, Any]:
    """Submit a scan result to the ingest endpoint with retry and HMAC auth.

    Args:
        payload: An IngestPayload (or subclass) instance to submit.

    Returns:
        The parsed JSON response body.

    Raises:
        httpx.HTTPStatusError: If the API returns a non-2xx response after all retries.
        httpx.RequestError: If the request fails due to a network error after all retries.
    """
    body_bytes = payload.model_dump_json().encode("utf-8")
    signature = sign_payload(body_bytes, _INGEST_SECRET)

    headers = {
        "Content-Type": "application/json",
        "X-VendorShield-Signature": signature,
    }

    last_exc: Exception | None = None

    for attempt, delay in enumerate(([0.0] + _RETRY_DELAYS)[:_MAX_RETRIES + 1]):
        if delay > 0:
            logger.info(
                "retrying ingest request after %.1fs (attempt %d/%d)",
                delay,
                attempt,
                _MAX_RETRIES,
            )
            time.sleep(delay)

        try:
            with httpx.Client(timeout=30.0) as client:
                response = client.post(_INGEST_URL, content=body_bytes, headers=headers)
                response.raise_for_status()

            result = response.json()
            logger.info(
                "ingest success: scan_id=%s vendor_id=%s type=%s",
                result.get("scan_id"),
                payload.vendor_id,  # type: ignore[attr-defined]
                payload.crawler_type,  # type: ignore[attr-defined]
            )
            return result

        except (httpx.HTTPStatusError, httpx.RequestError) as exc:
            last_exc = exc
            logger.warning(
                "ingest attempt %d failed: %s",
                attempt + 1,
                exc,
            )

    raise last_exc or RuntimeError("ingest failed after all retries")
