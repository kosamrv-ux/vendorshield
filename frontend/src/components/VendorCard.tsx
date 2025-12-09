import { Link } from 'react-router-dom'
import { ExternalLink, TrendingUp, TrendingDown, Minus } from 'lucide-react'
import type { VendorWithScore } from '@/api/client'
import { RiskScoreBadge } from './RiskScoreBadge'
import styles from './VendorCard.module.css'

interface VendorCardProps {
  vendor: VendorWithScore
}

/**
 * VendorCard renders a compact card for use in grid-view layouts.
 * Shows the vendor name, domain, current risk score, and score trend.
 */
export function VendorCard({ vendor }: VendorCardProps) {
  return (
    <Link to={`/vendors/${vendor.id}`} className={styles.card}>
      <div className={styles.header}>
        <div className={styles.name}>{vendor.name}</div>
        <RiskScoreBadge score={vendor.current_score} />
      </div>

      <div className={styles.domain}>
        <ExternalLink size={11} />
        {vendor.primary_domain}
      </div>

      <div className={styles.footer}>
        <span className={`${styles.tierBadge} ${styles[`tier${vendor.tier}`]}`}>
          Tier {vendor.tier}
        </span>

        <span className={styles.trend}>
          {vendor.score_trend === 'worsening' && <TrendingUp size={14} className={styles.trendWorse} />}
          {vendor.score_trend === 'improving' && <TrendingDown size={14} className={styles.trendBetter} />}
          {(vendor.score_trend === 'stable' || vendor.score_trend === 'unknown') && (
            <Minus size={14} className={styles.trendStable} />
          )}
          <span className={styles.trendLabel}>{vendor.score_trend}</span>
        </span>
      </div>
    </Link>
  )
}
