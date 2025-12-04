/**
 * Custom hooks for vendor data fetching and mutations.
 * These hooks wrap Tanstack Query patterns to provide consistent
 * loading states, error handling, and cache invalidation.
 */
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import {
  listVendors,
  getVendor,
  createVendor,
  updateVendor,
  deleteVendor,
  type VendorListParams,
  type CreateVendorInput,
  type UpdateVendorInput,
} from '@/api/client'

// ── Query keys ────────────────────────────────────────────────────────────────

export const vendorKeys = {
  all: ['vendors'] as const,
  lists: () => [...vendorKeys.all, 'list'] as const,
  list: (params: VendorListParams) => [...vendorKeys.lists(), params] as const,
  details: () => [...vendorKeys.all, 'detail'] as const,
  detail: (id: string) => [...vendorKeys.details(), id] as const,
}

// ── Queries ───────────────────────────────────────────────────────────────────

export function useVendorList(params: VendorListParams = {}) {
  return useQuery({
    queryKey: vendorKeys.list(params),
    queryFn: () => listVendors(params),
    staleTime: 30_000,
    placeholderData: (prev) => prev,
  })
}

export function useVendor(id: string) {
  return useQuery({
    queryKey: vendorKeys.detail(id),
    queryFn: () => getVendor(id),
    staleTime: 30_000,
    enabled: Boolean(id),
  })
}

// ── Mutations ─────────────────────────────────────────────────────────────────

export function useCreateVendor() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: (input: CreateVendorInput) => createVendor(input),
    onSuccess: () => {
      // Invalidate all vendor list queries so the new vendor appears
      queryClient.invalidateQueries({ queryKey: vendorKeys.lists() })
    },
  })
}

export function useUpdateVendor(id: string) {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: (input: UpdateVendorInput) => updateVendor(id, input),
    onSuccess: (updatedVendor) => {
      // Update the detail cache immediately (optimistic-ish)
      queryClient.setQueryData(vendorKeys.detail(id), updatedVendor)
      // Invalidate the list to reflect the change there too
      queryClient.invalidateQueries({ queryKey: vendorKeys.lists() })
    },
  })
}

export function useDeleteVendor() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: (id: string) => deleteVendor(id),
    onSuccess: (_, id) => {
      queryClient.removeQueries({ queryKey: vendorKeys.detail(id) })
      queryClient.invalidateQueries({ queryKey: vendorKeys.lists() })
    },
  })
}
