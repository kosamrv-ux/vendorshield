import styles from './RiskScoreBadge.module.css'

interface RiskScoreBadgeProps {
  /** Numeric score 0–100, or null if not yet computed */
  score: number | null | undefined
  /** Whether to show a large prominent version of the badge */
  size?: 'sm' | 'lg'
}

/**
 * RiskScoreBadge displays a vendor's composite risk score as a color-coded badge.
 *
 * Score interpretation:
 *  0–25   → Low (green)
 *  26–50  → Medium (amber)
 *  51–75  → High (orange)
 *  76–100 → Critical (red)
 */
export function RiskScoreBadge({ score, size = 'sm' }: RiskScoreBadgeProps) {
  if (score == null) {
    return (
      <span
        className={`${styles.badge} ${styles.unknown} ${size === 'lg' ? styles.large : ''}`}
        title="Not yet scored"
      >
        Unscored
      </span>
    )
  }

  const { label, colorClass } = getSeverityInfo(score)

  return (
    <span
      className={`${styles.badge} ${styles[colorClass]} ${size === 'lg' ? styles.large : ''}`}
      title={`Risk score: ${score.toFixed(1)} (${label})`}
    >
      {score.toFixed(1)}
    </span>
  )
}

function getSeverityInfo(score: number): { label: string; colorClass: string } {
  if (score <= 25) return { label: 'Low', colorClass: 'low' }
  if (score <= 50) return { label: 'Medium', colorClass: 'medium' }
  if (score <= 75) return { label: 'High', colorClass: 'high' }
  return { label: 'Critical', colorClass: 'critical' }
}

export function scoreToSeverityLabel(score: number | null | undefined): string {
  if (score == null) return 'Unknown'
  const { label } = getSeverityInfo(score)
  return label
}
