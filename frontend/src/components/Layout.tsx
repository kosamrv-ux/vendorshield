import { Outlet, NavLink, useNavigate } from 'react-router-dom'
import { Shield, LayoutDashboard, LogOut } from 'lucide-react'
import { logout } from '@/api/client'
import styles from './Layout.module.css'

/**
 * Layout wraps all authenticated pages with a sidebar navigation and top bar.
 * The <Outlet /> renders the active child route.
 */
export function Layout() {
  const navigate = useNavigate()

  function handleLogout() {
    logout()
    navigate('/login')
  }

  return (
    <div className={styles.shell}>
      <aside className={styles.sidebar}>
        <div className={styles.brand}>
          <Shield size={22} className={styles.brandIcon} />
          <span className={styles.brandName}>VendorShield</span>
        </div>

        <nav className={styles.nav}>
          <NavLink
            to="/vendors"
            className={({ isActive }) =>
              `${styles.navItem} ${isActive ? styles.navItemActive : ''}`
            }
          >
            <LayoutDashboard size={16} />
            Vendors
          </NavLink>
        </nav>

        <button className={styles.logoutBtn} onClick={handleLogout}>
          <LogOut size={16} />
          Sign out
        </button>
      </aside>

      <main className={styles.main}>
        <Outlet />
      </main>
    </div>
  )
}
