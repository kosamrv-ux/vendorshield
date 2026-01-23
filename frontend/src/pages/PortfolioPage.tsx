import { useQuery } from '@tanstack/react-query'
import { PieChart, Pie, Cell, Tooltip, Legend, ResponsiveContainer } from 'recharts'
import { TrendingUp, AlertOctagon, CheckCircle, HelpCircle } from 'lucide-react'
import { apiGet } from '@/api/client'

interface RiskDistribution {
  unknown: number
  low: number
  medium: number
  high: number
  critical: number
}

interface PortfolioSummary {
  total_vendors: number
  active_vendors: number
  average_score: number
  max_score: number
  risk_distribution: RiskDistribution
  by_tier: Record<string, number>
  high_risk_vendors: number
  unscored_vendors: number
}

const RISK_COLORS = {
  low: '#16a34a',
  medium: '#d97706',
  high: '#ea580c',
  critical: '#dc2626',
  unknown: '#9ca3af',
}

export function PortfolioPage() {
  const { data, isLoading, error } = useQuery<PortfolioSummary>({
    queryKey: ['portfolio-summary'],
    queryFn: () => apiGet('/api/v1/portfolio/summary'),
    refetchInterval: 60_000,
  })

  if (isLoading) return <div style={{ padding: '2rem' }}>Loading portfolio data…</div>
  if (error || !data) return <div style={{ padding: '2rem', color: 'red' }}>Failed to load portfolio summary.</div>

  const chartData = Object.entries(data.risk_distribution)
    .filter(([, v]) => v > 0)
    .map(([name, value]) => ({ name: name.charAt(0).toUpperCase() + name.slice(1), value }))

  return (
    <div style={{ padding: '1.5rem', maxWidth: 1000 }}>
      <h2 style={{ marginBottom: '1rem' }}>Portfolio Risk Overview</h2>

      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, 1fr)', gap: '1rem', marginBottom: '2rem' }}>
        <MetricCard
          icon={<TrendingUp size={20} />}
          label="Avg Risk Score"
          value={data.average_score.toFixed(1)}
          color={scoreColor(data.average_score)}
        />
        <MetricCard
          icon={<AlertOctagon size={20} />}
          label="High Risk"
          value={String(data.high_risk_vendors)}
          color="#dc2626"
        />
        <MetricCard
          icon={<CheckCircle size={20} />}
          label="Active Vendors"
          value={String(data.active_vendors)}
          color="#16a34a"
        />
        <MetricCard
          icon={<HelpCircle size={20} />}
          label="Unscored"
          value={String(data.unscored_vendors)}
          color="#9ca3af"
        />
      </div>

      <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: '2rem' }}>
        {/* Risk distribution chart */}
        <div style={{ border: '1px solid #e5e7eb', borderRadius: 10, padding: '1.25rem' }}>
          <h3 style={{ marginBottom: '1rem', fontSize: '1rem' }}>Risk Distribution</h3>
          <ResponsiveContainer width="100%" height={220}>
            <PieChart>
              <Pie
                data={chartData}
                cx="50%"
                cy="50%"
                innerRadius={55}
                outerRadius={90}
                dataKey="value"
                label={({ name, value }) => `${name}: ${value}`}
              >
                {chartData.map((entry) => (
                  <Cell
                    key={entry.name}
                    fill={RISK_COLORS[entry.name.toLowerCase() as keyof typeof RISK_COLORS] ?? '#6366f1'}
                  />
                ))}
              </Pie>
              <Tooltip />
              <Legend />
            </PieChart>
          </ResponsiveContainer>
        </div>

        {/* Tier breakdown */}
        <div style={{ border: '1px solid #e5e7eb', borderRadius: 10, padding: '1.25rem' }}>
          <h3 style={{ marginBottom: '1rem', fontSize: '1rem' }}>By Tier</h3>
          <table style={{ width: '100%', borderCollapse: 'collapse', fontSize: '0.875rem' }}>
            <thead>
              <tr style={{ textAlign: 'left', borderBottom: '2px solid #e5e7eb' }}>
                <th style={{ padding: '0.5rem' }}>Tier</th>
                <th style={{ padding: '0.5rem' }}>Description</th>
                <th style={{ padding: '0.5rem', textAlign: 'right' }}>Count</th>
              </tr>
            </thead>
            <tbody>
              {[
                { key: 'critical', label: 'Tier 1', desc: 'Critical suppliers' },
                { key: 'important', label: 'Tier 2', desc: 'Important vendors' },
                { key: 'standard', label: 'Tier 3', desc: 'Standard vendors' },
              ].map(({ key, label, desc }) => (
                <tr key={key} style={{ borderBottom: '1px solid #f3f4f6' }}>
                  <td style={{ padding: '0.5rem', fontWeight: 600 }}>{label}</td>
                  <td style={{ padding: '0.5rem', color: '#6b7280' }}>{desc}</td>
                  <td style={{ padding: '0.5rem', textAlign: 'right', fontWeight: 700 }}>
                    {data.by_tier[key] ?? 0}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>

          <div style={{ marginTop: '1.5rem' }}>
            <div style={{ fontSize: '0.8125rem', color: '#6b7280', marginBottom: 4 }}>Highest risk score</div>
            <div style={{ fontSize: '2rem', fontWeight: 700, color: scoreColor(data.max_score) }}>
              {data.max_score.toFixed(1)}
            </div>
          </div>
        </div>
      </div>
    </div>
  )
}

function MetricCard({ icon, label, value, color }: {
  icon: React.ReactNode; label: string; value: string; color: string
}) {
  return (
    <div style={{ border: '1px solid #e5e7eb', borderRadius: 8, padding: '1rem' }}>
      <div style={{ display: 'flex', alignItems: 'center', gap: 6, color, marginBottom: 6 }}>
        {icon}
        <span style={{ fontSize: '0.75rem', fontWeight: 600 }}>{label}</span>
      </div>
      <div style={{ fontSize: '1.75rem', fontWeight: 700, color }}>{value}</div>
    </div>
  )
}

function scoreColor(score: number): string {
  if (score < 25) return '#16a34a'
  if (score < 50) return '#d97706'
  if (score < 75) return '#ea580c'
  return '#dc2626'
}
