/**
 * useOrg — React hook for accessing the current organization context.
 *
 * Fetches the current org info from GET /api/v1/org and caches it
 * for the duration of the session. Used by:
 *   - OrgSettingsPage — to show plan info and feature gates
 *   - Layout — to show org name in the header
 *   - Feature flag checks — plan-gated enterprise features
 */

import { useState, useEffect, useCallback } from 'react';

export interface OrgInfo {
  org_id: string;
  plan: 'starter' | 'growth' | 'enterprise';
}

interface UseOrgResult {
  org: OrgInfo | null;
  loading: boolean;
  error: string | null;
  refetch: () => void;
}

let cachedOrg: OrgInfo | null = null;

export function useOrg(): UseOrgResult {
  const [org, setOrg] = useState<OrgInfo | null>(cachedOrg);
  const [loading, setLoading] = useState(cachedOrg === null);
  const [error, setError] = useState<string | null>(null);

  const fetchOrg = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const token = localStorage.getItem('vs_token');
      if (!token) {
        setOrg(null);
        return;
      }

      const res = await fetch('/api/v1/org', {
        headers: { Authorization: `Bearer ${token}` },
      });

      if (!res.ok) {
        throw new Error(`Failed to fetch org: ${res.status}`);
      }

      const data: OrgInfo = await res.json();
      cachedOrg = data;
      setOrg(data);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    if (!cachedOrg) {
      fetchOrg();
    }
  }, [fetchOrg]);

  return { org, loading, error, refetch: fetchOrg };
}

/**
 * useIsEnterprise — convenience hook for enterprise feature gating.
 */
export function useIsEnterprise(): boolean {
  const { org } = useOrg();
  return org?.plan === 'enterprise';
}

/**
 * clearOrgCache — call on logout to remove cached org data.
 */
export function clearOrgCache(): void {
  cachedOrg = null;
}
