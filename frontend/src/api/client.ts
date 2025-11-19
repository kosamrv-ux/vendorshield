/**
 * VendorShield API client.
 *
 * All API calls go through this module. It configures a typed Axios instance
 * with base URL, auth header injection, and centralized error handling.
 * Consumers call the exported typed functions rather than using Axios directly.
 */
import axios, { AxiosError, type AxiosInstance } from 'axios'

// ── Types ─────────────────────────────────────────────────────────────────────

export type VendorTier = 1 | 2 | 3

export type ScoreTrend = 'improving' | 'stable' | 'worsening' | 'unknown'

export interface Vendor {
  id: string
  name: string
  slug: string
  website_url: string
  primary_domain: string
  product_names: string[]
  tier: VendorTier
  tags: string[]
  notes?: string
  is_active: boolean
  created_at: string
  updated_at: string
}

export interface VendorWithScore extends Vendor {
  current_score?: number
  score_trend: ScoreTrend
}

export interface RiskScore {
  vendor_id: string
  score: number
  cve_score: number
  dns_score: number
  ssl_score: number
  breach_score: number
  critical_cve_count: number
  high_cve_count: number
  open_ssl_issues: number
  dns_changes_24h: number
  computed_at: string
  score_version: number
}

export interface ScoreHistoryPoint {
  t: string
  score: number
  cve_score: number
  ssl_score: number
  dns_score: number
  breach_score: number
}

export interface ScoreHistory {
  vendor_id: string
  from: string
  to: string
  interval: string
  points: ScoreHistoryPoint[]
}

export interface Pagination {
  page: number
  per_page: number
  total: number
  total_pages: number
}

export interface PaginatedResponse<T> {
  data: T[]
  pagination: Pagination
}

export interface ApiError {
  error: {
    code: string
    message: string
    request_id?: string
  }
}

export interface CreateVendorInput {
  name: string
  slug?: string
  website_url: string
  primary_domain: string
  product_names?: string[]
  tier?: VendorTier
  tags?: string[]
  notes?: string
}

export interface UpdateVendorInput {
  name?: string
  website_url?: string
  primary_domain?: string
  product_names?: string[]
  tier?: VendorTier
  tags?: string[]
  notes?: string
  is_active?: boolean
}

export interface VendorListParams {
  page?: number
  per_page?: number
  tier?: VendorTier
  is_active?: boolean
  q?: string
}

export interface LoginResponse {
  access_token: string
  expires_in: number
  token_type: string
  user: {
    id: string
    email: string
    role: string
  }
}

// ── Token storage ─────────────────────────────────────────────────────────────

const TOKEN_KEY = 'vs:access_token'

export function getStoredToken(): string | null {
  return localStorage.getItem(TOKEN_KEY)
}

export function storeToken(token: string): void {
  localStorage.setItem(TOKEN_KEY, token)
}

export function clearToken(): void {
  localStorage.removeItem(TOKEN_KEY)
}

// ── Axios instance ─────────────────────────────────────────────────────────────

function createApiClient(): AxiosInstance {
  const baseURL = import.meta.env['VITE_API_BASE_URL'] ?? '/api/v1'

  const client = axios.create({
    baseURL,
    timeout: 30_000,
    headers: {
      'Content-Type': 'application/json',
    },
  })

  // Inject Bearer token from localStorage on every request
  client.interceptors.request.use((config) => {
    const token = getStoredToken()
    if (token) {
      config.headers['Authorization'] = `Bearer ${token}`
    }
    return config
  })

  // Handle 401 globally — clear the token and redirect to login
  client.interceptors.response.use(
    (response) => response,
    (error: AxiosError<ApiError>) => {
      if (error.response?.status === 401) {
        clearToken()
        // Avoid redirect loop if already on login page
        if (!window.location.pathname.startsWith('/login')) {
          window.location.href = '/login'
        }
      }
      return Promise.reject(error)
    }
  )

  return client
}

export const apiClient = createApiClient()

// ── Auth API ──────────────────────────────────────────────────────────────────

export async function login(email: string, password: string): Promise<LoginResponse> {
  const { data } = await apiClient.post<LoginResponse>('/auth/login', { email, password })
  storeToken(data.access_token)
  return data
}

export function logout(): void {
  clearToken()
  window.location.href = '/login'
}

// ── Vendor API ────────────────────────────────────────────────────────────────

export async function listVendors(
  params: VendorListParams = {}
): Promise<PaginatedResponse<VendorWithScore>> {
  const { data } = await apiClient.get<PaginatedResponse<VendorWithScore>>('/vendors', { params })
  return data
}

export async function getVendor(id: string): Promise<VendorWithScore> {
  const { data } = await apiClient.get<VendorWithScore>(`/vendors/${id}`)
  return data
}

export async function createVendor(input: CreateVendorInput): Promise<Vendor> {
  const { data } = await apiClient.post<Vendor>('/vendors', input)
  return data
}

export async function updateVendor(id: string, input: UpdateVendorInput): Promise<Vendor> {
  const { data } = await apiClient.put<Vendor>(`/vendors/${id}`, input)
  return data
}

export async function deleteVendor(id: string): Promise<void> {
  await apiClient.delete(`/vendors/${id}`)
}

// ── Score API ─────────────────────────────────────────────────────────────────

export async function getVendorScore(vendorId: string): Promise<RiskScore> {
  const { data } = await apiClient.get<RiskScore>(`/vendors/${vendorId}/score`)
  return data
}

export async function getVendorScoreHistory(
  vendorId: string,
  params: { from?: string; to?: string; interval?: '15m' | '1h' | '1d' } = {}
): Promise<ScoreHistory> {
  const { data } = await apiClient.get<ScoreHistory>(`/vendors/${vendorId}/history`, { params })
  return data
}

// ── Error helpers ─────────────────────────────────────────────────────────────

export function isApiError(error: unknown): error is AxiosError<ApiError> {
  return axios.isAxiosError(error) && error.response?.data?.error != null
}

export function getApiErrorMessage(error: unknown): string {
  if (isApiError(error)) {
    return error.response?.data.error.message ?? 'An unexpected error occurred'
  }
  if (error instanceof Error) {
    return error.message
  }
  return 'An unexpected error occurred'
}
