import { useParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { BarChart, Bar, XAxis, YAxis, Tooltip, ResponsiveContainer, Cell } from 'recharts'
import { ShieldOff, Database, Calendar } from 'lucide-react'
import { apiGet } from '@/api/client'

interface BreachEvent {
  id: string
  source_url: string
  breach_date?: string
  disclosed_at: string
  record_count?: number
  data_types: string[]
  severity: 'critical' | 'high' | 'medium' | 'low'
  raw_summary?: string
}

interface BreachSummary {
  vendor_id: string
  total_breaches: number
  total_records_exposed: number
  recent_breaches: number
  by_data_type: Record<string, number>
  by_severity: Record<string, number>
  events: BreachEvent[]
}

const SEV_COLOR: Record<string, string> = {
  critical: '#dc2626',
  high: '#ea580c',
  medium: '#d97706',
  low: '#65a30d',
}

export function BreachPage() {
  const { id } = useParams<{ id: string }>()

  const { data, isLoading, error } = useQuery<BreachSummary>({
    queryKey: ['vendor-breaches', id],
    queryFn: () => apiGet(`/api/v1/vendors/${id}/breaches`),
    enabled: !!id,
  })

  if (isLoading) return <div style={{ padding: '2rem' }}>Loading breach data…</div>
  if (error || !data) return <div style={{ padding: '2rem', color: 'red' }}>Failed to load breach data.</div>

  const chartData = Object.entries(data.by_severity).map(([name, value]) => ({ name, value }))

  return (
    <div style={{ padding: '1.5rem', maxWidth: 900 }}>
      <div style={{ display: 'flex', alignItems: 'center', gap: 10, marginBottom: '1.5rem' }}>
        <ShieldOff size={22} color="#dc2626" />
        <h2 style={{ margin: 0 }}>Data Breach History</h2>
      </div>

      {/* Summary metrics */}
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, 1fr)', gap: '1rem', marginBottom: '2rem' }}>
        <MetricCard icon={<ShieldOff size={18} />} label="Total Breaches" value={data.total_breaches} color="#dc2626" />
        <MetricCard icon={<Database size={18} />} label="Records Exposed" value={formatRecords(data.total_records_exposed)} color="#7c3aed" />
        <MetricCard icon={<Calendar size={18} />} label="Recent (365d)" value={data.recent_breaches} color="#ea580c" />
      </div>

      {data.events.length === 0 ? (
        <div style={{ textAlign: 'center', padding: '3rem', color: '#6b7280' }}>
          <ShieldOff size={40} color="#d1d5db" style={{ marginBottom: 12 }} />
          <p>No breach events found for this vendor.</p>
        </div>
      ) : (
        <>
          {/* Severity chart */}
          <section style={{ marginBottom: '2rem' }}>
            <h3 style={{ marginBottom: '0.75rem', fontSize: '1rem' }}>Breaches by Severity</h3>
            <ResponsiveContainer width="100%" height={160}>
              <BarChart data={chartData} layout="vertical">
                <XAxis type="number" />
                <YAxis type="category" dataKey="name" width={70} />
                <Tooltip />
                <Bar dataKey="value" radius={4}>
                  {chartData.map((entry) => (
                    <Cell key={entry.name} fill={SEV_COLOR[entry.name] ?? '#6366f1'} />
                  ))}
                </Bar>
              </BarChart>
            </ResponsiveContainer>
          </section>

          {/* Data types */}
          {Object.keys(data.by_data_type).length > 0 && (
            <section style={{ marginBottom: '2rem' }}>
              <h3 style={{ marginBottom: '0.75rem', fontSize: '1rem' }}>Exposed Data Types</h3>
              <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
                {Object.entries(data.by_data_type).map(([type, count]) => (
                  <div key={type} style={{
                    background: '#fef2f2', border: '1px solid #fca5a5',
                    borderRadius: 6, padding: '0.25rem 0.625rem',
                    fontSize: '0.8125rem', color: '#dc2626',
                  }}>
                    {type} ({count})
                  </div>
                ))}
              </div>
            </section>
          )}

          {/* Events timeline */}
          <section>
            <h3 style={{ marginBottom: '0.75rem', fontSize: '1rem' }}>Breach Timeline</h3>
            <div style={{ display: 'flex', flexDirection: 'column', gap: '0.75rem' }}>
              {data.events.map((e) => (
                <div key={e.id} style={{
                  border: `1px solid ${SEV_COLOR[e.severity] ?? '#e5e7eb'}44`,
                  borderLeft: `4px solid ${SEV_COLOR[e.severity] ?? '#6b7280'}`,
                  borderRadius: 8, padding: '0.875rem 1rem',
                }}>
                  <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start' }}>
                    <div>
                      <span style={{
                        background: SEV_COLOR[e.severity] + '22',
                        color: SEV_COLOR[e.severity],
                        borderRadius: 4, padding: '0.1rem 0.5rem',
                        fontSize: '0.75rem', fontWeight: 700, textTransform: 'uppercase',
                        marginRight: 8,
                      }}>{e.severity}</span>
                      <a href={e.source_url} target="_blank" rel="noopener noreferrer"
                        style={{ fontSize: '0.875rem', color: '#4f46e5', wordBreak: 'break-all' }}>
                        {e.source_url}
                      </a>
                    </div>
                    {e.record_count && (
                      <div style={{ fontSize: '0.875rem', fontWeight: 600, color: '#7c3aed', whiteSpace: 'nowrap', marginLeft: 12 }}>
                        {formatRecords(e.record_count)} records
                      </div>
                    )}
                  </div>
                  {e.raw_summary && (
                    <p style={{ fontSize: '0.8125rem', color: '#374151', margin: '0.5rem 0 0' }}>{e.raw_summary}</p>
                  )}
                  <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap', marginTop: 6 }}>
                    {e.data_types.map((dt) => (
                      <span key={dt} style={{ fontSize: '0.75rem', color: '#6b7280', background: '#f3f4f6', borderRadius: 4, padding: '0.1rem 0.4rem' }}>{dt}</span>
                    ))}
                  </div>
                  <div style={{ fontSize: '0.75rem', color: '#9ca3af', marginTop: 6 }}>
                    Disclosed: {new Date(e.disclosed_at).toLocaleDateString()}
                    {e.breach_date && ` · Occurred: ${new Date(e.breach_date).toLocaleDateString()}`}
                  </div>
                </div>
              ))}
            </div>
          </section>
        </>
      )}
    </div>
  )
}

function MetricCard({ icon, label, value, color }: { icon: React.ReactNode; label: string; value: number | string; color: string }) {
  return (
    <div style={{ border: '1px solid #e5e7eb', borderRadius: 8, padding: '1rem' }}>
      <div style={{ display: 'flex', alignItems: 'center', gap: 6, color, marginBottom: 4 }}>
        {icon}
        <span style={{ fontSize: '0.75rem', fontWeight: 600 }}>{label}</span>
      </div>
      <div style={{ fontSize: '1.75rem', fontWeight: 700, color }}>{value}</div>
    </div>
  )
}

function formatRecords(n: number): string {
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`
  if (n >= 1_000) return `${(n / 1_000).toFixed(1)}K`
  return String(n)
}
