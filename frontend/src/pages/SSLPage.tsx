import { useParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { Lock, Unlock, AlertCircle, CheckCircle2 } from 'lucide-react'
import { apiGet } from '@/api/client'

interface SslCert {
  hostname: string
  port: number
  subject_cn: string
  issuer_org: string
  not_after: string
  days_until_expiry: number
  is_self_signed: boolean
  chain_valid: boolean
  tls_version: string
  signature_alg: string
}

interface SSLSummary {
  vendor_id: string
  scanned_at: string
  total_certs: number
  expired: number
  expiring_soon: number
  expiring_critical: number
  self_signed: number
  chain_invalid: number
  weak_tls: number
  certificates: SslCert[]
}

function expiryColor(days: number): string {
  if (days <= 0) return '#dc2626'
  if (days <= 14) return '#ea580c'
  if (days <= 30) return '#d97706'
  return '#16a34a'
}

export function SSLPage() {
  const { id } = useParams<{ id: string }>()

  const { data, isLoading, error } = useQuery<SSLSummary>({
    queryKey: ['vendor-ssl', id],
    queryFn: () => apiGet(`/api/v1/vendors/${id}/ssl`),
    enabled: !!id,
  })

  if (isLoading) return <div style={{ padding: '2rem' }}>Loading SSL data…</div>
  if (error || !data) return <div style={{ padding: '2rem', color: 'red' }}>Failed to load SSL data.</div>

  return (
    <div style={{ padding: '1.5rem', maxWidth: 900 }}>
      <h2 style={{ marginBottom: '1rem' }}>SSL Certificate Health</h2>

      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, 1fr)', gap: '1rem', marginBottom: '2rem' }}>
        <StatCard label="Total Certs" value={data.total_certs} icon={<Lock size={18} />} color="#6366f1" />
        <StatCard label="Expired" value={data.expired} icon={<Unlock size={18} />} color="#dc2626" />
        <StatCard label="Expiring < 14d" value={data.expiring_critical} icon={<AlertCircle size={18} />} color="#ea580c" />
        <StatCard label="Expiring < 30d" value={data.expiring_soon} icon={<AlertCircle size={18} />} color="#d97706" />
        <StatCard label="Self-Signed" value={data.self_signed} icon={<AlertCircle size={18} />} color="#7c3aed" />
        <StatCard label="Weak TLS" value={data.weak_tls} icon={<Unlock size={18} />} color="#be185d" />
      </div>

      <section>
        <h3 style={{ marginBottom: '0.75rem', fontSize: '1rem' }}>Certificates</h3>
        <div style={{ display: 'flex', flexDirection: 'column', gap: '0.75rem' }}>
          {data.certificates.map((cert) => (
            <div key={`${cert.hostname}:${cert.port}`} style={{
              border: '1px solid #e5e7eb', borderRadius: 8,
              padding: '1rem', display: 'grid',
              gridTemplateColumns: '1fr auto', gap: '0.5rem',
            }}>
              <div>
                <div style={{ fontWeight: 600, fontFamily: 'monospace' }}>
                  {cert.hostname}:{cert.port}
                </div>
                <div style={{ color: '#6b7280', fontSize: '0.8125rem' }}>
                  {cert.subject_cn} · Issued by {cert.issuer_org}
                </div>
                <div style={{ marginTop: '0.25rem', display: 'flex', gap: '0.5rem', flexWrap: 'wrap' }}>
                  <Tag label={cert.tls_version} color={cert.tls_version.startsWith('TLSv1.0') || cert.tls_version.startsWith('TLSv1.1') ? '#dc2626' : '#16a34a'} />
                  {cert.is_self_signed && <Tag label="Self-signed" color="#7c3aed" />}
                  {!cert.chain_valid && <Tag label="Invalid chain" color="#dc2626" />}
                  {cert.chain_valid && !cert.is_self_signed && <Tag label="Chain valid" color="#16a34a" />}
                </div>
              </div>
              <div style={{ textAlign: 'right' }}>
                <div style={{ fontWeight: 700, fontSize: '1.25rem', color: expiryColor(cert.days_until_expiry) }}>
                  {cert.days_until_expiry <= 0 ? 'Expired' : `${cert.days_until_expiry}d`}
                </div>
                <div style={{ fontSize: '0.75rem', color: '#6b7280' }}>
                  {cert.days_until_expiry > 0 ? 'until expiry' : ''}
                </div>
                <div style={{ marginTop: 4 }}>
                  {cert.chain_valid && !cert.is_self_signed && cert.days_until_expiry > 30
                    ? <CheckCircle2 size={16} color="#16a34a" />
                    : <AlertCircle size={16} color={expiryColor(cert.days_until_expiry)} />}
                </div>
              </div>
            </div>
          ))}
          {data.certificates.length === 0 && (
            <p style={{ color: '#6b7280', textAlign: 'center', padding: '2rem' }}>
              No SSL certificates scanned yet.
            </p>
          )}
        </div>
      </section>
    </div>
  )
}

function StatCard({ label, value, icon, color }: { label: string; value: number; icon: React.ReactNode; color: string }) {
  return (
    <div style={{ border: '1px solid #e5e7eb', borderRadius: 8, padding: '0.875rem' }}>
      <div style={{ display: 'flex', alignItems: 'center', gap: 6, color, marginBottom: 4 }}>
        {icon}
        <span style={{ fontSize: '0.75rem', fontWeight: 600 }}>{label}</span>
      </div>
      <div style={{ fontSize: '1.5rem', fontWeight: 700, color }}>{value}</div>
    </div>
  )
}

function Tag({ label, color }: { label: string; color: string }) {
  return (
    <span style={{
      background: color + '22', color,
      border: `1px solid ${color}44`,
      borderRadius: 4, padding: '0.1rem 0.4rem',
      fontSize: '0.7rem', fontWeight: 600,
    }}>
      {label}
    </span>
  )
}
