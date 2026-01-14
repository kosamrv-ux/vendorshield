import { useParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { AlertTriangle, ShieldAlert, ShieldCheck, Bug } from 'lucide-react'
import { apiGet } from '@/api/client'

interface CVERecord {
  cve_id: string
  severity: 'CRITICAL' | 'HIGH' | 'MEDIUM' | 'LOW'
  cvss_score: number
  description: string
  published_at: string
  has_exploit: boolean
  patch_available: boolean
  affected_cpes: string[]
}

interface CVEExposureResponse {
  vendor_id: string
  since: string
  total_count: number
  with_exploit: number
  with_patch: number
  by_severity: Record<string, number>
  top_cves: CVERecord[]
}

const severityColor: Record<string, string> = {
  CRITICAL: '#dc2626',
  HIGH: '#ea580c',
  MEDIUM: '#d97706',
  LOW: '#65a30d',
}

export function CVEPage() {
  const { id } = useParams<{ id: string }>()

  const { data, isLoading, error } = useQuery<CVEExposureResponse>({
    queryKey: ['vendor-cves', id],
    queryFn: () => apiGet(`/api/v1/vendors/${id}/cves`),
    enabled: !!id,
  })

  if (isLoading) return <div style={{ padding: '2rem' }}>Loading CVE data…</div>
  if (error || !data) return <div style={{ padding: '2rem', color: 'red' }}>Failed to load CVE data.</div>

  return (
    <div style={{ padding: '1.5rem', maxWidth: 900 }}>
      <h2 style={{ marginBottom: '1rem' }}>CVE Exposure</h2>

      {/* Summary cards */}
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, 1fr)', gap: '1rem', marginBottom: '2rem' }}>
        <StatCard icon={<Bug size={20} />} label="Total CVEs" value={data.total_count} color="#6366f1" />
        <StatCard icon={<AlertTriangle size={20} />} label="With Exploit" value={data.with_exploit} color="#dc2626" />
        <StatCard icon={<ShieldCheck size={20} />} label="Patched" value={data.with_patch} color="#16a34a" />
        <StatCard icon={<ShieldAlert size={20} />} label="Critical" value={data.by_severity['CRITICAL'] ?? 0} color="#7f1d1d" />
      </div>

      {/* Severity breakdown */}
      <section style={{ marginBottom: '2rem' }}>
        <h3 style={{ marginBottom: '0.75rem', fontSize: '1rem' }}>By Severity</h3>
        <div style={{ display: 'flex', gap: '0.75rem', flexWrap: 'wrap' }}>
          {(['CRITICAL', 'HIGH', 'MEDIUM', 'LOW'] as const).map((sev) => (
            <div key={sev} style={{
              background: severityColor[sev] + '22',
              border: `1px solid ${severityColor[sev]}55`,
              borderRadius: 8, padding: '0.5rem 1rem', textAlign: 'center',
            }}>
              <div style={{ fontSize: '1.5rem', fontWeight: 700, color: severityColor[sev] }}>
                {data.by_severity[sev] ?? 0}
              </div>
              <div style={{ fontSize: '0.75rem', color: '#6b7280' }}>{sev}</div>
            </div>
          ))}
        </div>
      </section>

      {/* CVE list */}
      <section>
        <h3 style={{ marginBottom: '0.75rem', fontSize: '1rem' }}>Recent CVEs</h3>
        <table style={{ width: '100%', borderCollapse: 'collapse', fontSize: '0.875rem' }}>
          <thead>
            <tr style={{ textAlign: 'left', borderBottom: '2px solid #e5e7eb' }}>
              <th style={{ padding: '0.5rem' }}>CVE ID</th>
              <th style={{ padding: '0.5rem' }}>Severity</th>
              <th style={{ padding: '0.5rem' }}>CVSS</th>
              <th style={{ padding: '0.5rem' }}>Exploit</th>
              <th style={{ padding: '0.5rem' }}>Patch</th>
              <th style={{ padding: '0.5rem' }}>Published</th>
            </tr>
          </thead>
          <tbody>
            {data.top_cves.map((cve) => (
              <tr key={cve.cve_id} style={{ borderBottom: '1px solid #f3f4f6' }}>
                <td style={{ padding: '0.5rem', fontFamily: 'monospace', color: '#4f46e5' }}>
                  {cve.cve_id}
                </td>
                <td style={{ padding: '0.5rem' }}>
                  <span style={{
                    background: severityColor[cve.severity] + '22',
                    color: severityColor[cve.severity],
                    borderRadius: 4, padding: '0.125rem 0.5rem',
                    fontWeight: 600, fontSize: '0.75rem',
                  }}>
                    {cve.severity}
                  </span>
                </td>
                <td style={{ padding: '0.5rem', fontWeight: 600 }}>{cve.cvss_score.toFixed(1)}</td>
                <td style={{ padding: '0.5rem', color: cve.has_exploit ? '#dc2626' : '#6b7280' }}>
                  {cve.has_exploit ? 'Yes' : 'No'}
                </td>
                <td style={{ padding: '0.5rem', color: cve.patch_available ? '#16a34a' : '#6b7280' }}>
                  {cve.patch_available ? 'Yes' : 'No'}
                </td>
                <td style={{ padding: '0.5rem', color: '#6b7280' }}>
                  {new Date(cve.published_at).toLocaleDateString()}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
        {data.top_cves.length === 0 && (
          <p style={{ color: '#6b7280', textAlign: 'center', padding: '2rem' }}>
            No CVEs found in the selected time window.
          </p>
        )}
      </section>
    </div>
  )
}

function StatCard({ icon, label, value, color }: {
  icon: React.ReactNode
  label: string
  value: number
  color: string
}) {
  return (
    <div style={{
      border: '1px solid #e5e7eb', borderRadius: 10,
      padding: '1rem', display: 'flex', flexDirection: 'column', gap: 4,
    }}>
      <div style={{ color, display: 'flex', alignItems: 'center', gap: 6 }}>
        {icon}
        <span style={{ fontSize: '0.75rem', fontWeight: 600 }}>{label}</span>
      </div>
      <div style={{ fontSize: '2rem', fontWeight: 700, color }}>{value}</div>
    </div>
  )
}
