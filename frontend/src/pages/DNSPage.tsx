import { useParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { AlertTriangle, CheckCircle, Globe } from 'lucide-react'
import { apiGet } from '@/api/client'

interface DnsRecord {
  domain: string
  record_type: string
  record_value: string
  ttl: number
  is_change: boolean
  previous_value?: string
  scanned_at: string
}

interface DNSSummary {
  vendor_id: string
  since: string
  current_records: DnsRecord[]
  recent_changes: DnsRecord[]
  change_summary: Record<string, number>
  has_anomalies: boolean
  anomaly_types: string[]
}

const anomalyLabel: Record<string, string> = {
  nameserver_change: 'Nameserver Change',
  mail_exchange_change: 'Mail Exchange Change',
  excessive_a_record_changes: 'Excessive A Record Changes',
}

export function DNSPage() {
  const { id } = useParams<{ id: string }>()

  const { data, isLoading, error } = useQuery<DNSSummary>({
    queryKey: ['vendor-dns', id],
    queryFn: () => apiGet(`/api/v1/vendors/${id}/dns`),
    enabled: !!id,
    refetchInterval: 30_000,
  })

  if (isLoading) return <div style={{ padding: '2rem' }}>Loading DNS data…</div>
  if (error || !data) return <div style={{ padding: '2rem', color: 'red' }}>Failed to load DNS data.</div>

  return (
    <div style={{ padding: '1.5rem', maxWidth: 900 }}>
      <div style={{ display: 'flex', alignItems: 'center', gap: 12, marginBottom: '1.5rem' }}>
        <Globe size={22} color="#4f46e5" />
        <h2 style={{ margin: 0 }}>DNS Monitoring</h2>
        {data.has_anomalies
          ? <AlertTriangle size={18} color="#dc2626" />
          : <CheckCircle size={18} color="#16a34a" />}
        <span style={{ fontSize: '0.875rem', color: data.has_anomalies ? '#dc2626' : '#16a34a' }}>
          {data.has_anomalies ? 'Anomalies detected' : 'No anomalies'}
        </span>
      </div>

      {data.has_anomalies && (
        <div style={{
          background: '#fef2f2', border: '1px solid #fca5a5',
          borderRadius: 8, padding: '0.875rem 1rem', marginBottom: '1.5rem',
        }}>
          <div style={{ fontWeight: 600, color: '#dc2626', marginBottom: 4 }}>
            Anomalies Detected
          </div>
          <ul style={{ margin: 0, paddingLeft: '1.25rem', color: '#b91c1c', fontSize: '0.875rem' }}>
            {data.anomaly_types.map((a) => (
              <li key={a}>{anomalyLabel[a] ?? a}</li>
            ))}
          </ul>
        </div>
      )}

      {/* Change summary */}
      {Object.keys(data.change_summary).length > 0 && (
        <section style={{ marginBottom: '1.5rem' }}>
          <h3 style={{ marginBottom: '0.75rem', fontSize: '1rem' }}>Recent Changes by Type</h3>
          <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
            {Object.entries(data.change_summary).map(([type, count]) => (
              <div key={type} style={{
                background: '#fef3c7', border: '1px solid #fcd34d',
                borderRadius: 6, padding: '0.375rem 0.75rem',
                fontSize: '0.8125rem', fontWeight: 600,
              }}>
                {type}: {count}
              </div>
            ))}
          </div>
        </section>
      )}

      {/* Recent changes */}
      {data.recent_changes.length > 0 && (
        <section style={{ marginBottom: '1.5rem' }}>
          <h3 style={{ marginBottom: '0.75rem', fontSize: '1rem' }}>
            Recent Changes ({data.recent_changes.length})
          </h3>
          <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
            {data.recent_changes.map((rec, i) => (
              <div key={i} style={{
                border: '1px solid #fca5a5', background: '#fef2f2',
                borderRadius: 8, padding: '0.75rem 1rem',
              }}>
                <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                  <TypeBadge type={rec.record_type} />
                  <span style={{ fontFamily: 'monospace', fontSize: '0.875rem' }}>{rec.domain}</span>
                </div>
                <div style={{ marginTop: 4, fontSize: '0.8125rem', color: '#374151' }}>
                  New: <code style={{ background: '#f3f4f6', padding: '0.1rem 0.3rem', borderRadius: 3 }}>{rec.record_value}</code>
                </div>
                {rec.previous_value && (
                  <div style={{ fontSize: '0.8125rem', color: '#6b7280' }}>
                    Was: <code style={{ textDecoration: 'line-through', color: '#9ca3af' }}>{rec.previous_value}</code>
                  </div>
                )}
                <div style={{ fontSize: '0.75rem', color: '#9ca3af', marginTop: 4 }}>
                  {new Date(rec.scanned_at).toLocaleString()}
                </div>
              </div>
            ))}
          </div>
        </section>
      )}

      {/* Current records */}
      <section>
        <h3 style={{ marginBottom: '0.75rem', fontSize: '1rem' }}>
          Current Records ({data.current_records.length})
        </h3>
        <table style={{ width: '100%', borderCollapse: 'collapse', fontSize: '0.875rem' }}>
          <thead>
            <tr style={{ textAlign: 'left', borderBottom: '2px solid #e5e7eb' }}>
              <th style={{ padding: '0.5rem' }}>Type</th>
              <th style={{ padding: '0.5rem' }}>Domain</th>
              <th style={{ padding: '0.5rem' }}>Value</th>
              <th style={{ padding: '0.5rem' }}>TTL</th>
            </tr>
          </thead>
          <tbody>
            {data.current_records.map((rec, i) => (
              <tr key={i} style={{ borderBottom: '1px solid #f3f4f6' }}>
                <td style={{ padding: '0.5rem' }}><TypeBadge type={rec.record_type} /></td>
                <td style={{ padding: '0.5rem', fontFamily: 'monospace' }}>{rec.domain}</td>
                <td style={{ padding: '0.5rem', fontFamily: 'monospace', fontSize: '0.8125rem', color: '#374151' }}>{rec.record_value}</td>
                <td style={{ padding: '0.5rem', color: '#6b7280' }}>{rec.ttl}s</td>
              </tr>
            ))}
          </tbody>
        </table>
      </section>
    </div>
  )
}

function TypeBadge({ type }: { type: string }) {
  const colors: Record<string, string> = {
    NS: '#7c3aed', MX: '#1d4ed8', A: '#059669', AAAA: '#0e7490',
    CNAME: '#d97706', TXT: '#6b7280', SOA: '#dc2626',
  }
  const color = colors[type] ?? '#6b7280'
  return (
    <span style={{
      background: color + '18', color,
      border: `1px solid ${color}44`,
      borderRadius: 4, padding: '0.1rem 0.45rem',
      fontSize: '0.7rem', fontWeight: 700, fontFamily: 'monospace',
    }}>{type}</span>
  )
}
