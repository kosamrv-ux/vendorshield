import { BrowserRouter, Routes, Route, Navigate } from 'react-router-dom'

import { getStoredToken } from '@/api/client'
import { LoginPage } from '@/pages/LoginPage'
import { DashboardPage } from '@/pages/DashboardPage'
import { VendorDetailPage } from '@/pages/VendorDetailPage'
import { AlertsPage } from '@/pages/AlertsPage'
import { Layout } from '@/components/Layout'

/**
 * PrivateRoute wraps protected routes.
 * Redirects to /login if no access token is present.
 * The API client's 401 interceptor handles token expiry at runtime.
 */
function PrivateRoute({ children }: { children: React.ReactNode }) {
  const token = getStoredToken()
  if (!token) {
    return <Navigate to="/login" replace />
  }
  return <>{children}</>
}

export default function App() {
  return (
    <BrowserRouter>
      <Routes>
        <Route path="/login" element={<LoginPage />} />

        <Route
          path="/"
          element={
            <PrivateRoute>
              <Layout />
            </PrivateRoute>
          }
        >
          <Route index element={<Navigate to="/vendors" replace />} />
          <Route path="vendors" element={<DashboardPage />} />
          <Route path="vendors/:id" element={<VendorDetailPage />} />
          <Route path="alerts" element={<AlertsPage />} />
        </Route>

        {/* Catch-all: redirect unknown routes to dashboard */}
        <Route path="*" element={<Navigate to="/vendors" replace />} />
      </Routes>
    </BrowserRouter>
  )
}
