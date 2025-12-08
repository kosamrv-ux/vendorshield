import { useState } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { format, parseISO } from 'date-fns'
import { AlertCircle, CheckCircle, Clock, Bell } from 'lucide-react'
import { apiClient, type PaginatedResponse } from '@/api/client'
import type { Alert } from '@/hooks/useAlerts'
import styles from './AlertsPage.module.css'

type AlertStatus = 'open' | 'acknowledged' | 'resolved'

async function listAlerts(params: {
  status?: AlertStatus
  page?: number
  per_page?: number
}): Promise<PaginatedResponse<Alert>> {
  const { data } = await apiClient.get<PaginatedResponse<Alert>>('/alerts', { params })
  return data
}

async function acknowledgeAlert(alertId: string, note?: string): Promise<Alert> {
  const { data } = await apiClient.put<Alert>(`/alerts/${alertId}/ack`, { note })
  return data
}

/**
 * AlertsPage displays open and recent alerts across all monitored vendors.
 * Analysts can acknowledge alerts and add notes.
 */
export function AlertsPage() {
  const [statusFilter, setStatusFilter] = useState<AlertStatus | undefined>('open')
  const [page, setPage] = useState(1)
  const queryClient = useQueryClient()

  const { data, isLoading, isError } = useQuery({
    queryKey: ['alerts', { status: statusFilter, page }],
    queryFn: () => listAlerts({ status: statusFilter, page, per_page: 25 }),
    placeholderData: (prev) => prev,
    refetchInterval: 30_000,
  })

  const ackMutation = useMutation({
    mutationFn: ({ alertId, note }: { alertId: string; note?: string }) =>
      acknowledgeAlert(alertId, note),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['alerts'] })
    },
  })

  const STATUS_FILTERS: { value: AlertStatus | undefined; label: string }[] = [
    { value: 'open', label: 'Open' },
    { value: 'acknowledged', label: 'Acknowledged' },
    { value: 'resolved', label: 'Resolved' },
    { value: undefined, label: 'All' },
  ]

  const alerts = data?.data ?? []
  const pagination = data?.pagination

  return (
    <div className={styles.page}>
      <header className={styles.pageHeader}>
        <div>
          <h1 className={styles.title}>Alerts</h1>
          <p className={styles.subtitle}>
            {pagination
              ? `${pagination.total} alert${pagination.total !== 1 ? 's' : ''}`
              : 'Loading…'}
          </p>
        </div>
      </header>

      <div className={styles.filters}>
        {STATUS_FILTERS.map(({ value, label }) => (
          <button
            key={label}
            className={`${styles.filterBtn} ${statusFilter === value ? styles.filterBtnActive : ''}`}
            onClick={() => {
              setStatusFilter(value)
              setPage(1)
            }}
          >
            {label}
          </button>
        ))}
      </div>

      {isError && (
        <div className={styles.errorState}>
          <AlertCircle size={20} />
          Failed to load alerts.
        </div>
      )}

      <div className={styles.alertList}>
        {isLoading && alerts.length === 0
          ? Array.from({ length: 5 }).map((_, i) => (
              <div key={i} className={styles.skeletonCard} />
            ))
          : alerts.map((alert) => (
              <AlertCard
                key={alert.id}
                alert={alert}
                onAcknowledge={(note) =>
                  ackMutation.mutate({ alertId: alert.id, note })
                }
                isAcknowledging={
                  ackMutation.isPending && ackMutation.variables?.alertId === alert.id
                }
              />
            ))}

        {!isLoading && alerts.length === 0 && (
          <div className={styles.emptyState}>
            <Bell size={32} />
            <p>No {statusFilter ?? ''} alerts.</p>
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
            {page} / {pagination.total_pages}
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

function AlertCard({
  alert,
  onAcknowledge,
  isAcknowledging,
}: {
  alert: Alert
  onAcknowledge: (note?: string) => void
  isAcknowledging: boolean
}) {
  const severityIcon = {
    critical: <AlertCircle size={16} className={styles.critical} />,
    high: <AlertCircle size={16} className={styles.high} />,
    medium: <AlertCircle size={16} className={styles.medium} />,
    low: <AlertCircle size={16} className={styles.low} />,
  }[alert.severity]

  const statusIcon = {
    open: <Clock size={14} className={styles.statusOpen} />,
    acknowledged: <CheckCircle size={14} className={styles.statusAck} />,
    resolved: <CheckCircle size={14} className={styles.statusResolved} />,
  }[alert.status]

  return (
    <div className={`${styles.alertCard} ${styles[`severity_${alert.severity}`]}`}>
      <div className={styles.alertHeader}>
        <div className={styles.alertMeta}>
          {severityIcon}
          <span className={styles.alertTitle}>{alert.title}</span>
        </div>
        <div className={styles.alertStatus}>
          {statusIcon}
          <span>{alert.status}</span>
        </div>
      </div>

      <p className={styles.alertMessage}>{alert.message}</p>

      <div className={styles.alertFooter}>
        <span className={styles.alertTime}>
          {format(parseISO(alert.created_at), 'MMM d, yyyy HH:mm')}
        </span>

        {alert.status === 'open' && (
          <button
            className={styles.ackBtn}
            onClick={() => onAcknowledge()}
            disabled={isAcknowledging}
          >
            {isAcknowledging ? 'Acknowledging…' : 'Acknowledge'}
          </button>
        )}

        {alert.ack_note && (
          <span className={styles.ackNote}>Note: {alert.ack_note}</span>
        )}
      </div>
    </div>
  )
}
