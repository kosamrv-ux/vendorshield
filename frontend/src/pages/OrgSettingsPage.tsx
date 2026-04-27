import { useState, useEffect } from 'react';
import styles from './OrgSettingsPage.module.css';

interface OrgInfo {
  org_id: string;
  plan: 'starter' | 'growth' | 'enterprise';
}

interface APIKey {
  id: string;
  name: string;
  key_prefix: string;
  scopes: string[];
  last_used_at: string | null;
  expires_at: string | null;
  is_active: boolean;
  created_at: string;
}

interface WebhookSub {
  id: string;
  name: string;
  url: string;
  events: string[];
  is_active: boolean;
  created_at: string;
}

type ActiveTab = 'general' | 'api-keys' | 'webhooks' | 'sso';

export default function OrgSettingsPage() {
  const [tab, setTab] = useState<ActiveTab>('general');
  const [org, setOrg] = useState<OrgInfo | null>(null);
  const [apiKeys, setAPIKeys] = useState<APIKey[]>([]);
  const [webhooks, setWebhooks] = useState<WebhookSub[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  // New API key form state
  const [newKeyName, setNewKeyName] = useState('');
  const [newKeyScopes, setNewKeyScopes] = useState<string[]>(['vendors:read']);
  const [createdKey, setCreatedKey] = useState<string | null>(null);

  // New webhook form state
  const [newWebhookName, setNewWebhookName] = useState('');
  const [newWebhookURL, setNewWebhookURL] = useState('');
  const [newWebhookEvents, setNewWebhookEvents] = useState<string[]>(['risk_score_changed']);
  const [createdSecret, setCreatedSecret] = useState<string | null>(null);

  useEffect(() => {
    fetchOrgInfo();
    fetchAPIKeys();
    fetchWebhooks();
  }, []);

  const fetchOrgInfo = async () => {
    try {
      const res = await fetch('/api/v1/org', { headers: authHeaders() });
      if (!res.ok) throw new Error('Failed to load org info');
      setOrg(await res.json());
    } catch (e) {
      setError(String(e));
    } finally {
      setLoading(false);
    }
  };

  const fetchAPIKeys = async () => {
    const res = await fetch('/api/v1/api-keys', { headers: authHeaders() });
    if (res.ok) setAPIKeys((await res.json()).api_keys ?? []);
  };

  const fetchWebhooks = async () => {
    const res = await fetch('/api/v1/webhooks', { headers: authHeaders() });
    if (res.ok) setWebhooks((await res.json()).webhooks ?? []);
  };

  const createAPIKey = async () => {
    const res = await fetch('/api/v1/api-keys', {
      method: 'POST',
      headers: { ...authHeaders(), 'Content-Type': 'application/json' },
      body: JSON.stringify({ name: newKeyName, scopes: newKeyScopes }),
    });
    if (res.ok) {
      const data = await res.json();
      setCreatedKey(data.key);
      setNewKeyName('');
      fetchAPIKeys();
    }
  };

  const revokeAPIKey = async (id: string) => {
    if (!confirm('Revoke this API key? This cannot be undone.')) return;
    await fetch(`/api/v1/api-keys/${id}`, { method: 'DELETE', headers: authHeaders() });
    fetchAPIKeys();
  };

  const rotateAPIKey = async (id: string) => {
    if (!confirm('Rotate this API key? The old key will stop working immediately.')) return;
    const res = await fetch(`/api/v1/api-keys/${id}/rotate`, { method: 'POST', headers: authHeaders() });
    if (res.ok) {
      const data = await res.json();
      setCreatedKey(data.key);
      fetchAPIKeys();
    }
  };

  const createWebhook = async () => {
    const res = await fetch('/api/v1/webhooks', {
      method: 'POST',
      headers: { ...authHeaders(), 'Content-Type': 'application/json' },
      body: JSON.stringify({ name: newWebhookName, url: newWebhookURL, events: newWebhookEvents }),
    });
    if (res.ok) {
      const data = await res.json();
      setCreatedSecret(data.signing_secret);
      setNewWebhookName('');
      setNewWebhookURL('');
      fetchWebhooks();
    }
  };

  const deleteWebhook = async (id: string) => {
    if (!confirm('Delete this webhook subscription?')) return;
    await fetch(`/api/v1/webhooks/${id}`, { method: 'DELETE', headers: authHeaders() });
    fetchWebhooks();
  };

  if (loading) return <div className={styles.loading}>Loading…</div>;
  if (error) return <div className={styles.error}>{error}</div>;

  return (
    <div className={styles.container}>
      <h1 className={styles.title}>Organization Settings</h1>

      {org && (
        <div className={styles.planBadge}>
          Plan: <strong>{org.plan.toUpperCase()}</strong>
        </div>
      )}

      <nav className={styles.tabs}>
        {(['general', 'api-keys', 'webhooks', 'sso'] as ActiveTab[]).map((t) => (
          <button
            key={t}
            className={`${styles.tab} ${tab === t ? styles.tabActive : ''}`}
            onClick={() => setTab(t)}
          >
            {t === 'api-keys' ? 'API Keys' : t === 'sso' ? 'SSO' : t.charAt(0).toUpperCase() + t.slice(1)}
          </button>
        ))}
      </nav>

      {tab === 'general' && (
        <section className={styles.section}>
          <h2>General</h2>
          <p className={styles.hint}>
            Organization ID: <code>{org?.org_id}</code>
          </p>
          <p className={styles.hint}>
            Contact <a href="mailto:support@vendorshield.io">support@vendorshield.io</a> to
            change your organization name or upgrade your plan.
          </p>
        </section>
      )}

      {tab === 'api-keys' && (
        <section className={styles.section}>
          <h2>API Keys</h2>
          <p className={styles.hint}>
            Use API keys for CI/CD pipelines and machine-to-machine integrations.
            Keys are shown once at creation — store them in your secret manager.
          </p>

          {createdKey && (
            <div className={styles.secretBanner}>
              <strong>New key created — copy it now:</strong>
              <code className={styles.secret}>{createdKey}</code>
              <button onClick={() => setCreatedKey(null)}>Dismiss</button>
            </div>
          )}

          <div className={styles.createForm}>
            <input
              placeholder="Key name (e.g. CI Deploy)"
              value={newKeyName}
              onChange={(e) => setNewKeyName(e.target.value)}
              className={styles.input}
            />
            <button onClick={createAPIKey} disabled={!newKeyName} className={styles.btn}>
              Create Key
            </button>
          </div>

          <table className={styles.table}>
            <thead>
              <tr><th>Name</th><th>Prefix</th><th>Scopes</th><th>Last Used</th><th>Actions</th></tr>
            </thead>
            <tbody>
              {apiKeys.map((k) => (
                <tr key={k.id}>
                  <td>{k.name}</td>
                  <td><code>{k.key_prefix}…</code></td>
                  <td>{k.scopes.join(', ')}</td>
                  <td>{k.last_used_at ? new Date(k.last_used_at).toLocaleDateString() : 'Never'}</td>
                  <td>
                    <button onClick={() => rotateAPIKey(k.id)} className={styles.btnSm}>Rotate</button>
                    <button onClick={() => revokeAPIKey(k.id)} className={`${styles.btnSm} ${styles.danger}`}>Revoke</button>
                  </td>
                </tr>
              ))}
              {apiKeys.length === 0 && (
                <tr><td colSpan={5} className={styles.empty}>No API keys yet.</td></tr>
              )}
            </tbody>
          </table>
        </section>
      )}

      {tab === 'webhooks' && (
        <section className={styles.section}>
          <h2>Webhooks</h2>
          <p className={styles.hint}>
            Register HTTP endpoints to receive real-time risk events.
            Payloads are signed with HMAC-SHA256 — verify the
            <code>X-VendorShield-Signature</code> header.
          </p>

          {createdSecret && (
            <div className={styles.secretBanner}>
              <strong>Signing secret — copy it now:</strong>
              <code className={styles.secret}>{createdSecret}</code>
              <button onClick={() => setCreatedSecret(null)}>Dismiss</button>
            </div>
          )}

          <div className={styles.createForm}>
            <input placeholder="Name" value={newWebhookName} onChange={(e) => setNewWebhookName(e.target.value)} className={styles.input} />
            <input placeholder="https://your-server.com/hooks/vs" value={newWebhookURL} onChange={(e) => setNewWebhookURL(e.target.value)} className={styles.input} />
            <button onClick={createWebhook} disabled={!newWebhookName || !newWebhookURL} className={styles.btn}>
              Create Webhook
            </button>
          </div>

          <table className={styles.table}>
            <thead>
              <tr><th>Name</th><th>URL</th><th>Events</th><th>Actions</th></tr>
            </thead>
            <tbody>
              {webhooks.map((w) => (
                <tr key={w.id}>
                  <td>{w.name}</td>
                  <td className={styles.url}>{w.url}</td>
                  <td>{w.events.join(', ')}</td>
                  <td>
                    <button onClick={() => deleteWebhook(w.id)} className={`${styles.btnSm} ${styles.danger}`}>Delete</button>
                  </td>
                </tr>
              ))}
              {webhooks.length === 0 && (
                <tr><td colSpan={4} className={styles.empty}>No webhooks yet.</td></tr>
              )}
            </tbody>
          </table>
        </section>
      )}

      {tab === 'sso' && (
        <section className={styles.section}>
          <h2>Single Sign-On</h2>
          {org?.plan === 'enterprise' ? (
            <div>
              <p>Configure Google Workspace SSO for your organization.</p>
              <p className={styles.hint}>
                Contact your VendorShield account manager to configure SSO credentials.
                Okta SAML support is planned for v1.1.
              </p>
            </div>
          ) : (
            <div className={styles.upsell}>
              SSO is available on the Enterprise plan.{' '}
              <a href="mailto:sales@vendorshield.io">Contact sales</a> to upgrade.
            </div>
          )}
        </section>
      )}
    </div>
  );
}

function authHeaders(): Record<string, string> {
  const token = localStorage.getItem('vs_token');
  return token ? { Authorization: `Bearer ${token}` } : {};
}
