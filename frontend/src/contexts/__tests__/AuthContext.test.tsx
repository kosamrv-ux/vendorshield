import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, act, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { AuthProvider, useAuth } from '../AuthContext'
import * as apiClient from '@/api/client'

// Mock the API client module
vi.mock('@/api/client', () => ({
  login: vi.fn(),
  logout: vi.fn(),
  getStoredToken: vi.fn(() => null),
}))

// Minimal test component that exercises the AuthContext
function TestConsumer() {
  const { user, isAuthenticated, login, logout } = useAuth()

  return (
    <div>
      <div data-testid="auth-status">{isAuthenticated ? 'authenticated' : 'guest'}</div>
      <div data-testid="user-email">{user?.email ?? 'none'}</div>
      <div data-testid="user-role">{user?.role ?? 'none'}</div>
      <button onClick={() => login('test@example.com', 'password123')}>Login</button>
      <button onClick={() => logout()}>Logout</button>
    </div>
  )
}

function renderWithAuth() {
  return render(
    <AuthProvider>
      <TestConsumer />
    </AuthProvider>
  )
}

describe('AuthContext', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.mocked(apiClient.getStoredToken).mockReturnValue(null)
    localStorage.clear()
  })

  it('starts unauthenticated when no token is stored', () => {
    renderWithAuth()
    expect(screen.getByTestId('auth-status')).toHaveTextContent('guest')
    expect(screen.getByTestId('user-email')).toHaveTextContent('none')
  })

  it('authenticates user after successful login', async () => {
    // A minimal valid JWT payload: sub, email, role
    const payload = { sub: '123e4567-e89b-12d3-a456-426614174000', email: 'test@example.com', role: 'analyst' }
    const fakeToken = `header.${btoa(JSON.stringify(payload))}.sig`

    vi.mocked(apiClient.login).mockResolvedValue({ access_token: fakeToken, expires_in: 3600, token_type: 'Bearer', user: {} as never })

    renderWithAuth()

    await act(async () => {
      await userEvent.click(screen.getByText('Login'))
    })

    await waitFor(() => {
      expect(screen.getByTestId('auth-status')).toHaveTextContent('authenticated')
      expect(screen.getByTestId('user-email')).toHaveTextContent('test@example.com')
      expect(screen.getByTestId('user-role')).toHaveTextContent('analyst')
    })
  })

  it('clears user after logout', async () => {
    const payload = { sub: '123e4567-e89b-12d3-a456-426614174000', email: 'test@example.com', role: 'viewer' }
    const fakeToken = `header.${btoa(JSON.stringify(payload))}.sig`

    vi.mocked(apiClient.login).mockResolvedValue({ access_token: fakeToken, expires_in: 3600, token_type: 'Bearer', user: {} as never })
    vi.mocked(apiClient.logout).mockResolvedValue(undefined)

    renderWithAuth()

    // Login first
    await act(async () => { await userEvent.click(screen.getByText('Login')) })
    await waitFor(() => expect(screen.getByTestId('auth-status')).toHaveTextContent('authenticated'))

    // Then logout
    await act(async () => { await userEvent.click(screen.getByText('Logout')) })
    await waitFor(() => expect(screen.getByTestId('auth-status')).toHaveTextContent('guest'))
  })

  it('throws when useAuth is used outside AuthProvider', () => {
    // Suppress the expected React error boundary console noise
    const spy = vi.spyOn(console, 'error').mockImplementation(() => {})
    expect(() => render(<TestConsumer />)).toThrow('useAuth must be used within an AuthProvider')
    spy.mockRestore()
  })
})
