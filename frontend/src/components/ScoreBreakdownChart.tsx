import {
  RadarChart,
  PolarGrid,
  PolarAngleAxis,
  Radar,
  ResponsiveContainer,
  Tooltip,
} from 'recharts'
import type { RiskScore } from '@/api/client'
import styles from './ScoreBreakdownChart.module.css'

interface ScoreBreakdownChartProps {
  score: RiskScore
}

/**
 * ScoreBreakdownChart renders a radar/spider chart showing the four
 * risk sub-score dimensions: CVE, SSL, DNS, and Breach.
 * Uses Recharts RadarChart for a compact visual representation.
 */
export function ScoreBreakdownChart({ score }: ScoreBreakdownChartProps) {
  const data = [
    { subject: 'CVE', value: score.cve_score, fullMark: 100 },
    { subject: 'SSL', value: score.ssl_score, fullMark: 100 },
    { subject: 'DNS', value: score.dns_score, fullMark: 100 },
    { subject: 'Breach', value: score.breach_score, fullMark: 100 },
  ]

  return (
    <div className={styles.wrapper}>
      <ResponsiveContainer width="100%" height={220}>
        <RadarChart data={data} margin={{ top: 10, right: 20, bottom: 10, left: 20 }}>
          <PolarGrid stroke="rgba(255,255,255,0.08)" />
          <PolarAngleAxis
            dataKey="subject"
            tick={{ fill: '#8892a4', fontSize: 12 }}
          />
          <Radar
            name="Risk Score"
            dataKey="value"
            stroke="#3b82f6"
            fill="#3b82f6"
            fillOpacity={0.25}
            strokeWidth={2}
          />
          <Tooltip
            contentStyle={{
              background: '#1a1d27',
              border: '1px solid #2a2d3a',
              borderRadius: 8,
              fontSize: 12,
            }}
            formatter={(value: number) => [`${value.toFixed(1)}`, 'Score']}
          />
        </RadarChart>
      </ResponsiveContainer>
    </div>
  )
}
