import { useState } from 'react'
import { Link } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { Search, TrendingUp, TrendingDown, Minus, AlertCircle, Plus } from 'lucide-react'
import { listVendors, type VendorWithScore, type VendorTier } from '@/api/client'
import { RiskScoreBadge } from '@/components/RiskScoreBadge'
import styles from './DashboardPage.module.css'

const TIER_LABELS: Record<VendorTier, string> = {
  1: 'Critical',
  2: 'Important',
  3: 'Standard',
}

/**
 * DashboardPage is the main view showing the vendor risk matrix.
 * It supports search filtering, tier filtering, and pagination.
 */
export function DashboardPage() {
  const [search, setSearch] = useState('')
  const [tierFilter, setTierFilter] = useState<VendorTier | undefined>(undefined)
  const [page, setPage] = useState(1)

  const { data, isLoading, isError, error } = useQuery({
    queryKey: ['vendors', { search, tier: tierFilter, page }],
    queryFn: () =>
      listVendors({
        q: search || undefined,
        tier: tierFilter,
        page,
        per_page: 25,
      }),
    placeholderData: (prev) => prev, // Keep previous data while fetching
  })

  function handleSearchChange(e: React.ChangeEvent<HTMLInputElement>) {
    setSearch(e.target.value)
    setPage(1) // Reset to first page on new search
  }

  function handleTierChange(tier: VendorTier | undefined) {
    setTierFilter(tier)
    setPage(1)
  }

  if (isError) {
    return (
      <div className={styles.errorState}>
        <AlertCircle size={40} />
        <p>Failed to load vendors</p>
        <p className={styles.errorDetail}>
          {error instanceof Error ? error.message : 'Unknown error'}
        </p>
      </div>
    )
  }

  const vendors = data?.data ?? []
  const pagination = data?.pagination

  return (
    <div className={styles.page}>
      <header className={styles.pageHeader}>
        <div>
          <h1 className={styles.title}>Vendor Risk Monitor</h1>
          <p className={styles.subtitle}>
            {pagination ? `${pagination.total} vendors tracked` : 'Loading…'}
          </p>
        </div>
        <button className={styles.addBtn}>
          <Plus size={16} />
          Add Vendor
        </button>
      </header>

      <div className={styles.filters}>
        <div className={styles.searchWrapper}>
          <Search size={14} className={styles.searchIcon} />
          <input
            className={styles.searchInput}
            type="search"
            placeholder="Search vendors…"
            value={search}
            onChange={handleSearchChange}
          />
        </div>

        <div className={styles.tierFilters}>
          <button
            className={`${styles.tierBtn} ${tierFilter === undefined ? styles.tierBtnActive : ''}`}
            onClick={() => handleTierChange(undefined)}
          >
            All
          </button>
          {([1, 2, 3] as VendorTier[]).map((tier) => (
            <button
              key={tier}
              className={`${styles.tierBtn} ${tierFilter === tier ? styles.tierBtnActive : ''}`}
              onClick={() => handleTierChange(tier)}
            >
              {TIER_LABELS[tier]}
            </button>
          ))}
        </div>
      </div>

      <div className={styles.tableWrapper}>
        <table className={styles.table}>
          <thead>
            <tr>
              <th>Vendor</th>
              <th>Domain</th>
              <th>Tier</th>
              <th>Risk Score</th>
              <th>Trend</th>
              <th>CVEs</th>
            </tr>
          </thead>
          <tbody>
            {isLoading && vendors.length === 0
              ? Array.from({ length: 8 }).map((_, i) => (
                  <tr key={i} className={styles.skeletonRow}>
                    <td colSpan={6}>
                      <div className={styles.skeleton} />
                    </td>
                  </tr>
                ))
              : vendors.map((vendor) => (
                  <VendorRow key={vendor.id} vendor={vendor} />
                ))}
          </tbody>
        </table>

        {!isLoading && vendors.length === 0 && (
          <div className={styles.emptyState}>
            <p>No vendors found.</p>
            {search && (
              <p className={styles.emptyDetail}>
                Try clearing the search filter.
              </p>
            )}
          </div>
        )}
      </div>

      {pagination && pagination.total_pages > 1 && (
        <div className={styles.pagination}>
          <button
            className={styles.pageBtn}
            disabled={page <= 1}
            onClick={() => setPage((p) => p - 1)}
          >
            Previous
          </button>
          <span className={styles.pageInfo}>
            Page {page} of {pagination.total_pages}
          </span>
          <button
            className={styles.pageBtn}
            disabled={page >= pagination.total_pages}
            onClick={() => setPage((p) => p + 1)}
          >
            Next
          </button>
        </div>
      )}
    </div>
  )
}

function VendorRow({ vendor }: { vendor: VendorWithScore }) {
  return (
    <tr className={styles.vendorRow}>
      <td>
        <Link to={`/vendors/${vendor.id}`} className={styles.vendorLink}>
          <div className={styles.vendorName}>{vendor.name}</div>
          <div className={styles.vendorSlug}>{vendor.slug}</div>
        </Link>
      </td>
      <td>
        <span className={styles.domain}>{vendor.primary_domain}</span>
      </td>
      <td>
        <TierBadge tier={vendor.tier} />
      </td>
      <td>
        <RiskScoreBadge score={vendor.current_score} />
      </td>
      <td>
        <TrendIcon trend={vendor.score_trend} />
      </td>
      <td>
        <span className={styles.cveCount}>—</span>
      </td>
    </tr>
  )
}

function TierBadge({ tier }: { tier: VendorTier }) {
  const tierStyles: Record<VendorTier, string> = {
    1: styles.tierCritical,
    2: styles.tierImportant,
    3: styles.tierStandard,
  }

  return (
    <span className={`${styles.tierTag} ${tierStyles[tier]}`}>{TIER_LABELS[tier]}</span>
  )
}

function TrendIcon({ trend }: { trend: string }) {
  if (trend === 'worsening') {
    return <TrendingUp size={16} className={styles.trendWorse} />
  }
  if (trend === 'improving') {
    return <TrendingDown size={16} className={styles.trendBetter} />
  }
  return <Minus size={16} className={styles.trendStable} />
}
