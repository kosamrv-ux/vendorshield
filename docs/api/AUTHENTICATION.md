# VendorShield API Authentication

VendorShield supports two authentication methods:

## 1. JWT Bearer Tokens (Human Users)

Obtain a JWT via `POST /api/v1/auth/login`:

```bash
curl -X POST https://api.vendorshield.io/api/v1/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"email": "user@example.com", "password": "secret"}'
```

Response:
```json
{
  "access_token": "eyJ...",
  "refresh_token": "...",
  "expires_at": "2026-06-14T11:00:00Z"
}
```

Use the access token in subsequent requests:
```bash
curl https://api.vendorshield.io/api/v2/vendors \
  -H 'Authorization: Bearer eyJ...'
```

Access tokens expire after 15 minutes. Refresh with:
```bash
curl -X POST https://api.vendorshield.io/api/v1/auth/refresh \
  -H 'Authorization: Bearer <refresh_token>'
```

## 2. API Keys (Machine-to-Machine)

Create an API key via the organization settings page or API:

```bash
curl -X POST https://api.vendorshield.io/api/v1/api-keys \
  -H 'Authorization: Bearer <admin_jwt>' \
  -H 'Content-Type: application/json' \
  -d '{"name": "CI Deploy", "scopes": ["vendors:read", "alerts:read"]}'
```

The response includes the full key once:
```json
{
  "api_key": { "id": "...", "key_prefix": "vs_a1b2c3d4" },
  "key": "vs_a1b2c3d4e5f6...",
  "note": "Store this key securely — it will not be shown again."
}
```

Use the key as a Bearer token:
```bash
curl https://api.vendorshield.io/api/v2/vendors \
  -H 'Authorization: Bearer vs_a1b2c3d4e5f6...'
```

VendorShield detects the `vs_` prefix and routes to API key authentication.

### API Key Scopes

| Scope | Allows |
|---|---|
| `vendors:read` | GET /vendors, /scores |
| `vendors:write` | POST/PUT/DELETE /vendors |
| `alerts:read` | GET /alerts |
| `alerts:write` | POST /alerts/policies, POST /alerts/:id/acknowledge |
| `ingest:write` | POST /ingest (crawler endpoint) |
| `audit:read` | GET /audit (enterprise) |

### Rotating API Keys

```bash
curl -X POST https://api.vendorshield.io/api/v1/api-keys/{id}/rotate \
  -H 'Authorization: Bearer <admin_jwt>'
```

The old key is revoked immediately. The response contains the new key.

## 3. Enterprise SSO

Enterprise customers can configure Google Workspace SSO:

```
GET /api/v1/auth/sso/initiate?org=<your-org-slug>
```

This redirects to the configured identity provider. After authentication,
the user is redirected back and a VendorShield JWT is issued.

See [Organization Settings → SSO](./openapi.yaml) for configuration details.

## Security Notes

- Access tokens: 15-minute TTL, stored in `localStorage` (B2B tool, strict CSP)
- Refresh tokens: 7-day TTL, httpOnly cookie
- API keys: no expiry by default; set `expires_at` for compliance requirements
- All API key hashes are bcrypt (cost 12); key material is never logged
