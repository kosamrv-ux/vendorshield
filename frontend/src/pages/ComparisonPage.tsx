import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { ArrowUpDown, Plus, X } from 'lucide-react'
import { apiPost } from '@/api/client'

interface ComparisonEntry {
  vendor: { id: string; name: string; tier: number }
  score: { score: number; cve_score: number; ssl_score: number; dns_score: number; breach_score: number } | null
  rank: number
  risk_level: 'unknown' | 'low' | 'medium' | 'high' | 'critical'
}

interface CompareResponse {
  count: number
  vendors: ComparisonEntry[]
}

const riskColor: Record<string, string> = {
  unknown: '#9ca3af',
  low: '#16a34a',
  medium: '#d97706',
  high: '#ea580c',
  critical: '#dc2626',
}

export function ComparisonPage() {
  const [vendorIds, setVendorIds] = useState<string[]>(['', ''])

  const { mutate, data, isPending, error } = useMutation<CompareResponse, Error, string[]>({
    mutationFn: (ids) => apiPost('/api/v1/vendors/compare', { vendor_ids: ids.filter(Boolean) }),
  })

  function addVendor() {
    if (vendorIds.length < 10) setVendorIds([...vendorIds, ''])
  }

  function removeVendor(i: number) {
    setVendorIds(vendorIds.filter((_, idx) => idx !== i))
  }

  function updateId(i: number, val: string) {
    const next = [...vendorIds]
    next[i] = val
    setVendorIds(next)
  }

  function handleCompare() {
    const ids = vendorIds.filter(Boolean)
    if (ids.length >= 2) mutate(ids)
  }

  return (
    <div style={{ padding: '1.5rem', maxWidth: 900 }}>
      <h2 style={{ marginBottom: '1rem' }}>Vendor Risk Comparison</h2>

      <div style={{ border: '1px solid #e5e7eb', borderRadius: 10, padding: '1.25rem', marginBottom: '1.5rem' }}>
        <p style={{ fontSize: '0.875rem', color: '#6b7280', marginBottom: '0.75rem' }}>
          Enter 2–10 vendor UUIDs to compare their risk scores side by side.
        </p>
        {vendorIds.map((id, i) => (
          <div key={i} style={{ display: 'flex', gap: 8, marginBottom: 8 }}>
            <input
              type="text"
              placeholder={`Vendor UUID ${i + 1}`}
              value={id}
              onChange={(e) => updateId(i, e.target.value)}
              style={{
                flex: 1, border: '1px solid #d1d5db', borderRadius: 6,
                padding: '0.375rem 0.75rem', fontFamily: 'monospace', fontSize: '0.875rem',
              }}
            />
            {vendorIds.length > 2 && (
              <button onClick={() => removeVendor(i)} style={{ background: 'none', border: 'none', cursor: 'pointer', color: '#dc2626' }}>
                <X size={16} />
              </button>
            )}
          </div>
        ))}
        <div style={{ display: 'flex', gap: 8, marginTop: 8 }}>
          {vendorIds.length < 10 && (
            <button onClick={addVendor} style={{
              border: '1px dashed #d1d5db', borderRadius: 6,
              padding: '0.375rem 0.75rem', background: 'none',
              cursor: 'pointer', display: 'flex', alignItems: 'center', gap: 4,
              color: '#6b7280', fontSize: '0.875rem',
            }}>
              <Plus size={14} /> Add vendor
            </button>
          )}
          <button
            onClick={handleCompare}
            disabled={isPending || vendorIds.filter(Boolean).length < 2}
            style={{
              background: '#4f46e5', color: 'white', border: 'none',
              borderRadius: 6, padding: '0.375rem 1rem',
              cursor: 'pointer', fontWeight: 600, fontSize: '0.875rem',
              display: 'flex', alignItems: 'center', gap: 4,
            }}
          >
            <ArrowUpDown size={14} />
            {isPending ? 'Comparing…' : 'Compare'}
          </button>
        </div>
        {error && <p style={{ color: '#dc2626', fontSize: '0.875rem', marginTop: 8 }}>Failed to compare: {error.message}</p>}
      </div>

      {data && (
        <section>
          <h3 style={{ marginBottom: '0.75rem' }}>Results — {data.count} vendors ranked by risk</h3>
          <table style={{ width: '100%', borderCollapse: 'collapse', fontSize: '0.875rem' }}>
            <thead>
              <tr style={{ textAlign: 'left', borderBottom: '2px solid #e5e7eb' }}>
                <th style={{ padding: '0.5rem' }}>Rank</th>
                <th style={{ padding: '0.5rem' }}>Vendor</th>
                <th style={{ padding: '0.5rem' }}>Risk Level</th>
                <th style={{ padding: '0.5rem' }}>Composite</th>
                <th style={{ padding: '0.5rem' }}>CVE</th>
                <th style={{ padding: '0.5rem' }}>SSL</th>
                <th style={{ padding: '0.5rem' }}>DNS</th>
                <th style={{ padding: '0.5rem' }}>Breach</th>
              </tr>
            </thead>
            <tbody>
              {data.vendors.map((v) => (
                <tr key={v.vendor.id} style={{ borderBottom: '1px solid #f3f4f6' }}>
                  <td style={{ padding: '0.5rem', fontWeight: 700, color: '#6b7280' }}>#{v.rank}</td>
                  <td style={{ padding: '0.5rem', fontWeight: 600 }}>{v.vendor.name}</td>
                  <td style={{ padding: '0.5rem' }}>
                    <span style={{
                      background: riskColor[v.risk_level] + '22',
                      color: riskColor[v.risk_level],
                      borderRadius: 4, padding: '0.125rem 0.5rem',
                      fontWeight: 600, fontSize: '0.75rem', textTransform: 'uppercase',
                    }}>{v.risk_level}</span>
                  </td>
                  <td style={{ padding: '0.5rem', fontWeight: 700, color: riskColor[v.risk_level] }}>
                    {v.score ? v.score.score.toFixed(1) : '—'}
                  </td>
                  <td style={{ padding: '0.5rem' }}>{v.score ? v.score.cve_score.toFixed(1) : '—'}</td>
                  <td style={{ padding: '0.5rem' }}>{v.score ? v.score.ssl_score.toFixed(1) : '—'}</td>
                  <td style={{ padding: '0.5rem' }}>{v.score ? v.score.dns_score.toFixed(1) : '—'}</td>
                  <td style={{ padding: '0.5rem' }}>{v.score ? v.score.breach_score.toFixed(1) : '—'}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </section>
      )}
    </div>
  )
}
