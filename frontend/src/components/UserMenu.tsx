import { useState, useRef, useEffect } from 'react'
import { LogOut, User, ChevronDown, Shield } from 'lucide-react'
import { useAuth } from '@/contexts/AuthContext'

const roleColor: Record<string, string> = {
  admin: '#7c3aed',
  analyst: '#1d4ed8',
  viewer: '#374151',
}

const roleLabel: Record<string, string> = {
  admin: 'Admin',
  analyst: 'Analyst',
  viewer: 'Viewer',
}

/**
 * UserMenu renders a clickable avatar that opens a dropdown with
 * the user's email, role badge, and a logout action.
 */
export function UserMenu() {
  const { user, logout, isLoading } = useAuth()
  const [open, setOpen] = useState(false)
  const ref = useRef<HTMLDivElement>(null)

  // Close on outside click
  useEffect(() => {
    function handleClick(e: MouseEvent) {
      if (ref.current && !ref.current.contains(e.target as Node)) {
        setOpen(false)
      }
    }
    document.addEventListener('mousedown', handleClick)
    return () => document.removeEventListener('mousedown', handleClick)
  }, [])

  if (!user) return null

  const color = roleColor[user.role] ?? '#374151'
  const label = roleLabel[user.role] ?? user.role

  async function handleLogout() {
    setOpen(false)
    await logout()
  }

  return (
    <div ref={ref} style={{ position: 'relative' }}>
      <button
        onClick={() => setOpen(!open)}
        aria-expanded={open}
        aria-haspopup="true"
        style={{
          display: 'flex', alignItems: 'center', gap: 8,
          background: 'none', border: '1px solid #e5e7eb',
          borderRadius: 8, padding: '0.375rem 0.75rem',
          cursor: 'pointer', fontSize: '0.875rem',
        }}
      >
        <div style={{
          width: 28, height: 28, borderRadius: '50%',
          background: color + '22', color,
          display: 'flex', alignItems: 'center', justifyContent: 'center',
        }}>
          <User size={14} />
        </div>
        <span style={{ fontWeight: 500, maxWidth: 140, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
          {user.email}
        </span>
        <ChevronDown size={14} style={{ color: '#6b7280' }} />
      </button>

      {open && (
        <div style={{
          position: 'absolute', top: 'calc(100% + 4px)', right: 0,
          background: 'white', border: '1px solid #e5e7eb',
          borderRadius: 10, boxShadow: '0 4px 12px rgba(0,0,0,0.08)',
          minWidth: 220, zIndex: 100,
        }}>
          <div style={{ padding: '0.875rem 1rem', borderBottom: '1px solid #f3f4f6' }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 6, marginBottom: 4 }}>
              <Shield size={14} color={color} />
              <span style={{
                background: color + '18', color,
                borderRadius: 4, padding: '0.1rem 0.5rem',
                fontSize: '0.75rem', fontWeight: 700,
              }}>
                {label}
              </span>
            </div>
            <div style={{ fontSize: '0.875rem', color: '#374151', fontWeight: 500 }}>{user.email}</div>
            <div style={{ fontSize: '0.75rem', color: '#9ca3af', marginTop: 2 }}>User ID: {user.id.slice(0, 8)}…</div>
          </div>

          <div style={{ padding: '0.5rem' }}>
            <button
              onClick={handleLogout}
              disabled={isLoading}
              style={{
                width: '100%', display: 'flex', alignItems: 'center', gap: 8,
                background: 'none', border: 'none', borderRadius: 6,
                padding: '0.5rem 0.75rem', cursor: 'pointer',
                color: '#dc2626', fontSize: '0.875rem', fontWeight: 500,
              }}
            >
              <LogOut size={14} />
              {isLoading ? 'Signing out…' : 'Sign out'}
            </button>
          </div>
        </div>
      )}
    </div>
  )
}
