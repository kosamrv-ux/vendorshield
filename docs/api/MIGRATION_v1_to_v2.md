# API Migration Guide: v1 → v2

This guide documents breaking and non-breaking changes between VendorShield
API v1 (`/api/v1/`) and v2 (`/api/v2/`).

**v1 remains fully supported** — there is no deprecation timeline. Migrate at
your own pace. Run both versions in parallel during your transition.

---

## Summary of Changes

| Area | v1 | v2 |
|---|---|---|
| Vendor list response | Flat array | `{ data: [], meta: {} }` envelope |
| Risk score in list | Separate call to `/scores/{id}` | Inline `risk_score`, `risk_tier`, `scored_at` |
| Pagination | `page` + `per_page` (offset) | `cursor` + `per_page` (keyset) |
| Error format | `{ error: "..." }` | RFC 7807 Problem Details |
| Timestamps | RFC 3339 string | RFC 3339 string (no change) |

---

## Endpoint Changes

### Vendor List

**v1: `GET /api/v1/vendors`**
```json
[
  {
    "id": "abc...",
    "name": "Acme Corp",
    "current_score": null
  }
]
```

**v2: `GET /api/v2/vendors`**
```json
{
  "data": [
    {
      "id": "abc...",
      "name": "Acme Corp",
      "risk_score": 42.5,
      "risk_tier": "medium",
      "scored_at": "2026-04-28T14:00:00Z"
    }
  ],
  "meta": {
    "total": 150,
    "per_page": 25,
    "next_cursor": "eyJpZCI6IjEyMyJ9"
  }
}
```

**Migration steps:**
1. Update response parsing to read `response.data` instead of `response`
2. Read `response.meta.next_cursor` for pagination instead of incrementing `page`
3. Remove any separate calls to `/api/v1/vendors/{id}/scores/current` from list views

### Cursor Pagination

v1 used offset pagination which is susceptible to page drift (items added
during pagination cause rows to be skipped or duplicated).

v2 uses keyset pagination:

```
# First page
GET /api/v2/vendors?per_page=25

# Subsequent pages — pass cursor from previous response
GET /api/v2/vendors?per_page=25&cursor=<next_cursor from meta>
```

When `meta.next_cursor` is `null`, you have reached the last page.

**Note:** Cursors are opaque base64-encoded values. Do not parse or construct
them manually — their format may change between minor versions.

### Error Format

**v1 errors:**
```json
{ "error": "vendor not found" }
```

**v2 errors (RFC 7807):**
```json
{
  "type": "https://vendorshield.io/errors/not-found",
  "title": "Not Found",
  "status": 404,
  "detail": "Vendor not found"
}
```

Update error handling to read `detail` instead of `error`.

---

## Endpoints Available in v2

All vendor endpoints are available in v2. Other resource types (alerts, CVEs,
SSL, DNS, breaches, webhooks, API keys) remain on v1 paths and are identical
in both versions.

| Resource | v1 path | v2 path |
|---|---|---|
| Vendor list | `/api/v1/vendors` | `/api/v2/vendors` |
| Vendor detail | `/api/v1/vendors/{id}` | `/api/v2/vendors/{id}` |
| Vendor create | `/api/v1/vendors` | `/api/v2/vendors` |
| Vendor update | `/api/v1/vendors/{id}` | `/api/v2/vendors/{id}` |
| Alerts | `/api/v1/alerts` | (v1 only) |
| CVEs | `/api/v1/cves` | (v1 only) |
| Webhooks | `/api/v1/webhooks` | (v1 only) |
| API Keys | `/api/v1/api-keys` | (v1 only) |

---

## Authentication

No changes — the same Bearer JWT works for both v1 and v2.

---

## Questions

Contact [api-support@vendorshield.io](mailto:api-support@vendorshield.io)
or open an issue on the GitHub repository.
