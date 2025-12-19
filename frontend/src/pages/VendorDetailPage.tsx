import { useParams, Link } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import {
  LineChart,
  Line,
  XAxis,
  YAxis,
  CartesianGrid,
  Tooltip,
  ResponsiveContainer,
  Legend,
} from 'recharts'
import { format, parseISO, subDays } from 'date-fns'
import { ArrowLeft, ExternalLink, AlertCircle } from 'lucide-react'
import { getVendor, getVendorScore, getVendorScoreHistory } from '@/api/client'
import { RiskScoreBadge, scoreToSeverityLabel } from '@/components/RiskScoreBadge'
import { ScoreBreakdownChart } from '@/components/ScoreBreakdownChart'
import styles from './VendorDetailPage.module.css'

/**
 * VendorDetailPage shows the full risk profile for a single vendor:
 * - Current composite score with sub-score breakdown
 * - 30-day score history chart
 * - Vendor metadata
 */
export function VendorDetailPage() {
  const { id } = useParams<{ id: string }>()

  if (!id) {
    return <div>Invalid vendor ID</div>
  }

  return <VendorDetail id={id} />
}

function VendorDetail({ id }: { id: string }) {
  const vendorQuery = useQuery({
    queryKey: ['vendor', id],
    queryFn: () => getVendor(id),
  })

  const scoreQuery = useQuery({
    queryKey: ['vendor-score', id],
    queryFn: () => getVendorScore(id),
    retry: false, // 404 means no score yet — don't retry
  })

  const historyQuery = useQuery({
    queryKey: ['vendor-history', id],
    queryFn: () =>
      getVendorScoreHistory(id, {
        from: subDays(new Date(), 30).toISOString(),
        to: new Date().toISOString(),
        interval: '1h',
      }),
  })

  if (vendorQuery.isError) {
    return (
      <div className={styles.errorState}>
        <AlertCircle size={40} />
        <p>Vendor not found or failed to load.</p>
        <Link to="/vendors" className={styles.backLink}>
          ← Back to dashboard
        </Link>
      </div>
    )
  }

  const vendor = vendorQuery.data
  const score = scoreQuery.data
  const history = historyQuery.data

  return (
    <div className={styles.page}>
      <div className={styles.breadcrumb}>
        <Link to="/vendors" className={styles.backLink}>
          <ArrowLeft size={14} />
          All Vendors
        </Link>
      </div>

      {/* ── Vendor Header ──────────────────────────────────────────── */}
      <header className={styles.header}>
        <div className={styles.headerLeft}>
          {vendor ? (
            <>
              <h1 className={styles.vendorName}>{vendor.name}</h1>
              <div className={styles.vendorMeta}>
                <a
                  href={vendor.website_url}
                  target="_blank"
                  rel="noopener noreferrer"
                  className={styles.vendorUrl}
                >
                  {vendor.primary_domain}
                  <ExternalLink size={12} />
                </a>
                <span className={styles.metaSep}>·</span>
                <span>Tier {vendor.tier}</span>
                {vendor.tags.length > 0 && (
                  <>
                    <span className={styles.metaSep}>·</span>
                    {vendor.tags.map((tag) => (
                      <span key={tag} className={styles.tag}>
                        {tag}
                      </span>
                    ))}
                  </>
                )}
              </div>
            </>
          ) : (
            <div className={styles.skeletonHeader} />
          )}
        </div>

        <div className={styles.scoreBlock}>
          <div className={styles.scoreLabel}>Risk Score</div>
          <RiskScoreBadge score={score?.score} size="lg" />
          {score && (
            <div className={styles.scoreSeverity}>{scoreToSeverityLabel(score.score)}</div>
          )}
        </div>
      </header>

      {/* ── Sub-scores ─────────────────────────────────────────────── */}
      {score && (
        <>
          <div className={styles.subScores}>
            <SubScoreCard label="CVE" value={score.cve_score} detail={`${score.critical_cve_count} critical`} />
            <SubScoreCard label="SSL" value={score.ssl_score} detail={`${score.open_ssl_issues} issues`} />
            <SubScoreCard label="DNS" value={score.dns_score} detail={`${score.dns_changes_24h} changes`} />
            <SubScoreCard label="Breach" value={score.breach_score} detail="recent disclosures" />
          </div>
          <div className={styles.radarWrapper}>
            <ScoreBreakdownChart score={score} />
          </div>
        </>
      )}

      {/* ── Score History Chart ────────────────────────────────────── */}
      <section className={styles.chartSection}>
        <h2 className={styles.sectionTitle}>Score History (30 days)</h2>
        {historyQuery.isLoading ? (
          <div className={styles.chartPlaceholder} />
        ) : history && history.points.length > 0 ? (
          <div className={styles.chartWrapper}>
            <ResponsiveContainer width="100%" height={280}>
              <LineChart data={history.points} margin={{ top: 5, right: 20, left: 0, bottom: 5 }}>
                <CartesianGrid strokeDasharray="3 3" stroke="rgba(255,255,255,0.05)" />
                <XAxis
                  dataKey="t"
                  tickFormatter={(val: string) => format(parseISO(val), 'MMM d')}
                  tick={{ fill: '#8892a4', fontSize: 11 }}
                  axisLine={false}
                  tickLine={false}
                />
                <YAxis
                  domain={[0, 100]}
                  tick={{ fill: '#8892a4', fontSize: 11 }}
                  axisLine={false}
                  tickLine={false}
                  width={32}
                />
                <Tooltip
                  contentStyle={{
                    background: '#1a1d27',
                    border: '1px solid #2a2d3a',
                    borderRadius: 8,
                    fontSize: 12,
                  }}
                  labelFormatter={(label: string) =>
                    format(parseISO(label), 'MMM d, HH:mm')
                  }
                />
                <Legend wrapperStyle={{ fontSize: 12, color: '#8892a4' }} />
                <Line
                  type="monotone"
                  dataKey="score"
                  stroke="#3b82f6"
                  strokeWidth={2}
                  dot={false}
                  name="Composite"
                />
                <Line
                  type="monotone"
                  dataKey="cve_score"
                  stroke="#f87171"
                  strokeWidth={1.5}
                  dot={false}
                  name="CVE"
                  strokeDasharray="4 2"
                />
                <Line
                  type="monotone"
                  dataKey="ssl_score"
                  stroke="#fbbf24"
                  strokeWidth={1.5}
                  dot={false}
                  name="SSL"
                  strokeDasharray="4 2"
                />
              </LineChart>
            </ResponsiveContainer>
          </div>
        ) : (
          <p className={styles.noData}>No score history available yet.</p>
        )}
      </section>

      {/* ── Vendor Info ────────────────────────────────────────────── */}
      {vendor?.notes && (
        <section className={styles.notesSection}>
          <h2 className={styles.sectionTitle}>Notes</h2>
          <p className={styles.notes}>{vendor.notes}</p>
        </section>
      )}
    </div>
  )
}

function SubScoreCard({
  label,
  value,
  detail,
}: {
  label: string
  value: number
  detail: string
}) {
  return (
    <div className={styles.subScoreCard}>
      <div className={styles.subScoreLabel}>{label}</div>
      <div className={styles.subScoreValue}>{value.toFixed(1)}</div>
      <div className={styles.subScoreDetail}>{detail}</div>
    </div>
  )
}
