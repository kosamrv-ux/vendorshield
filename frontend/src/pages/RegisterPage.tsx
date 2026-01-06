import { useState, type FormEvent } from 'react'
import { useNavigate, Link } from 'react-router-dom'
import { Shield, CheckCircle, XCircle } from 'lucide-react'
import styles from './LoginPage.module.css'

interface PasswordRequirement {
  label: string
  test: (pw: string) => boolean
}

const requirements: PasswordRequirement[] = [
  { label: 'At least 12 characters', test: (pw) => pw.length >= 12 },
  { label: 'Contains uppercase letter', test: (pw) => /[A-Z]/.test(pw) },
  { label: 'Contains lowercase letter', test: (pw) => /[a-z]/.test(pw) },
  { label: 'Contains a number', test: (pw) => /\d/.test(pw) },
  { label: 'Contains a special character', test: (pw) => /[^a-zA-Z0-9]/.test(pw) },
]

/**
 * RegisterPage — admin-only user creation form.
 * Validates password strength client-side before submitting.
 */
export function RegisterPage() {
  const navigate = useNavigate()
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [confirm, setConfirm] = useState('')
  const [role, setRole] = useState<'viewer' | 'analyst' | 'admin'>('viewer')
  const [error, setError] = useState<string | null>(null)
  const [isLoading, setIsLoading] = useState(false)

  const passwordMeetsAll = requirements.every((r) => r.test(password))
  const passwordsMatch = password === confirm && confirm.length > 0

  async function handleSubmit(e: FormEvent) {
    e.preventDefault()
    if (!passwordMeetsAll || !passwordsMatch) return
    setError(null)
    setIsLoading(true)

    try {
      const token = localStorage.getItem('vs_access_token')
      const res = await fetch('/api/v1/auth/register', {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          ...(token ? { Authorization: `Bearer ${token}` } : {}),
        },
        body: JSON.stringify({ email, password, role }),
      })

      if (!res.ok) {
        const body = await res.json().catch(() => ({}))
        throw new Error(body?.error?.message ?? `HTTP ${res.status}`)
      }

      navigate('/admin/users', { replace: true })
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Registration failed')
    } finally {
      setIsLoading(false)
    }
  }

  return (
    <div className={styles.page}>
      <div className={styles.card} style={{ maxWidth: 480 }}>
        <div className={styles.header}>
          <Shield size={32} className={styles.icon} />
          <h1 className={styles.title}>Create User</h1>
          <p className={styles.subtitle}>Add a new VendorShield account</p>
        </div>

        <form className={styles.form} onSubmit={handleSubmit} noValidate>
          <div className={styles.field}>
            <label htmlFor="email" className={styles.label}>Email address</label>
            <input
              id="email"
              type="email"
              className={styles.input}
              value={email}
              onChange={(e) => setEmail(e.target.value)}
              placeholder="analyst@company.com"
              autoComplete="email"
              required
              disabled={isLoading}
            />
          </div>

          <div className={styles.field}>
            <label htmlFor="role" className={styles.label}>Role</label>
            <select
              id="role"
              className={styles.input}
              value={role}
              onChange={(e) => setRole(e.target.value as typeof role)}
              disabled={isLoading}
            >
              <option value="viewer">Viewer — read-only access</option>
              <option value="analyst">Analyst — can acknowledge alerts, edit vendors</option>
              <option value="admin">Admin — full access including user management</option>
            </select>
          </div>

          <div className={styles.field}>
            <label htmlFor="password" className={styles.label}>Password</label>
            <input
              id="password"
              type="password"
              className={styles.input}
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              placeholder="Minimum 12 characters"
              autoComplete="new-password"
              required
              disabled={isLoading}
            />
            <ul style={{ margin: '0.5rem 0 0', padding: 0, listStyle: 'none', fontSize: '0.8125rem' }}>
              {requirements.map((req) => {
                const met = req.test(password)
                return (
                  <li key={req.label} style={{ display: 'flex', alignItems: 'center', gap: 6,
                    color: met ? 'var(--color-success, #16a34a)' : 'var(--color-muted, #6b7280)',
                    marginBottom: 2 }}>
                    {met ? <CheckCircle size={13} /> : <XCircle size={13} />}
                    {req.label}
                  </li>
                )
              })}
            </ul>
          </div>

          <div className={styles.field}>
            <label htmlFor="confirm" className={styles.label}>Confirm password</label>
            <input
              id="confirm"
              type="password"
              className={styles.input}
              value={confirm}
              onChange={(e) => setConfirm(e.target.value)}
              placeholder="Re-enter password"
              autoComplete="new-password"
              required
              disabled={isLoading}
            />
            {confirm.length > 0 && !passwordsMatch && (
              <span style={{ color: 'var(--color-danger, #dc2626)', fontSize: '0.8125rem' }}>
                Passwords do not match
              </span>
            )}
          </div>

          {error && (
            <div className={styles.errorBanner} role="alert">{error}</div>
          )}

          <button
            type="submit"
            className={styles.submitBtn}
            disabled={isLoading || !email || !passwordMeetsAll || !passwordsMatch}
          >
            {isLoading ? 'Creating…' : 'Create account'}
          </button>

          <p style={{ textAlign: 'center', fontSize: '0.875rem', marginTop: '1rem' }}>
            <Link to="/login">Back to sign in</Link>
          </p>
        </form>
      </div>
    </div>
  )
}
