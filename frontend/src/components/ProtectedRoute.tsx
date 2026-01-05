import { Navigate, useLocation } from 'react-router-dom'
import { useAuth } from '@/contexts/AuthContext'

interface ProtectedRouteProps {
  children: React.ReactNode
  /** Minimum role required to access this route */
  requiredRole?: 'viewer' | 'analyst' | 'admin'
}

const roleRank: Record<string, number> = {
  viewer: 1,
  analyst: 2,
  admin: 3,
}

/**
 * ProtectedRoute redirects unauthenticated users to /login.
 * Optionally enforces a minimum role; insufficient roles see a 403 page.
 */
export function ProtectedRoute({ children, requiredRole }: ProtectedRouteProps) {
  const { isAuthenticated, user } = useAuth()
  const location = useLocation()

  if (!isAuthenticated) {
    return <Navigate to="/login" state={{ from: location }} replace />
  }

  if (requiredRole && user) {
    const userRank = roleRank[user.role] ?? 0
    const required = roleRank[requiredRole] ?? 0
    if (userRank < required) {
      return (
        <div style={{ padding: '2rem', textAlign: 'center' }}>
          <h2>Access Denied</h2>
          <p>You need the <strong>{requiredRole}</strong> role to view this page.</p>
        </div>
      )
    }
  }

  return <>{children}</>
}
