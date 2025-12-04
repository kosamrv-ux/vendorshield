import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { apiClient, type PaginatedResponse } from '@/api/client'

// ── Types ─────────────────────────────────────────────────────────────────────

export interface Alert {
  id: string
  vendor_id: string
  policy_id: string
  severity: 'critical' | 'high' | 'medium' | 'low'
  status: 'open' | 'acknowledged' | 'resolved'
  title: string
  message: string
  trigger_value?: number
  acknowledged_at?: string
  acknowledged_by?: string
  ack_note?: string
  resolved_at?: string
  created_at: string
}

export interface AlertListParams {
  vendor_id?: string
  status?: Alert['status']
  severity?: Alert['severity']
  page?: number
  per_page?: number
}

async function listAlerts(params: AlertListParams): Promise<PaginatedResponse<Alert>> {
  const { data } = await apiClient.get<PaginatedResponse<Alert>>('/alerts', { params })
  return data
}

async function acknowledgeAlert(alertId: string, note?: string): Promise<Alert> {
  const { data } = await apiClient.put<Alert>(`/alerts/${alertId}/ack`, { note })
  return data
}

// ── Hooks ─────────────────────────────────────────────────────────────────────

export const alertKeys = {
  all: ['alerts'] as const,
  lists: () => [...alertKeys.all, 'list'] as const,
  list: (params: AlertListParams) => [...alertKeys.lists(), params] as const,
}

export function useAlertList(params: AlertListParams = {}) {
  return useQuery({
    queryKey: alertKeys.list(params),
    queryFn: () => listAlerts(params),
    staleTime: 15_000, // Alerts are more time-sensitive than vendor data
    refetchInterval: 60_000, // Poll every minute for new alerts
  })
}

export function useAcknowledgeAlert() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: ({ alertId, note }: { alertId: string; note?: string }) =>
      acknowledgeAlert(alertId, note),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: alertKeys.lists() })
    },
  })
}

/**
 * Returns the count of open alerts, useful for displaying a badge
 * in the navigation sidebar.
 */
export function useOpenAlertCount() {
  const { data } = useAlertList({ status: 'open', per_page: 1 })
  return data?.pagination.total ?? 0
}
