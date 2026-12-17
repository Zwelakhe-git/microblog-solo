import { useEffect, useState } from 'react'
import { NavLink, Route, Routes } from 'react-router-dom'
import { api, post } from './api.ts'
import Dashboard from './pages/Dashboard.tsx'
import Catalog from './pages/Catalog.tsx'
import CreateService from './pages/CreateService.tsx'
import Preview from './pages/Preview.tsx'
import SettingsPage from './pages/Settings.tsx'

const nav = [
  { to: '/', label: 'Dashboard' },
  { to: '/services', label: 'Service Catalog' },
  { to: '/create', label: 'Create Service' },
  { to: '/preview', label: 'Preview Builds' },
  { to: '/settings', label: 'Settings' },
]

export default function App() {
  const [me, setMe] = useState<{ login: string; auth_enabled: boolean } | null>(null)

  useEffect(() => {
    api<{ login: string; auth_enabled: boolean }>('/api/v1/auth/me').then(setMe).catch(() => {})
  }, [])

  const logout = async () => {
    await post('/api/v1/auth/logout', {})
    window.location.href = '/api/v1/auth/login'
  }

  return (
    <div className="layout">
      <aside className="sidebar">
        <div className="brand">
          <span className="brand-mark">IDP</span>
          <span>Developer Portal</span>
        </div>
        <nav>
          {nav.map((n) => (
            <NavLink key={n.to} to={n.to} end={n.to === '/'} className={({ isActive }) => (isActive ? 'active' : '')}>
              {n.label}
            </NavLink>
          ))}
        </nav>
        <div className="sidebar-footer">
          {me && <span className="muted">Signed in as <b>{me.login}</b></span>}
          {me?.auth_enabled && (
            <button className="link" onClick={logout}>
              Sign out
            </button>
          )}
        </div>
      </aside>
      <main className="content">
        <Routes>
          <Route path="/" element={<Dashboard />} />
          <Route path="/services" element={<Catalog />} />
          <Route path="/create" element={<CreateService />} />
          <Route path="/preview" element={<Preview />} />
          <Route path="/settings" element={<SettingsPage />} />
          <Route path="*" element={<p>Page not found.</p>} />
        </Routes>
      </main>
    </div>
  )
}
