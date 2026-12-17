import { useEffect, useState } from 'react'
import { api } from '../api.ts'
import type { Settings } from '../types.ts'

export default function SettingsPage() {
  const [s, setS] = useState<Settings | null>(null)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    api<Settings>('/api/v1/settings').then(setS).catch((e) => setError(e.message))
  }, [])

  if (error) return <div className="alert error">{error}</div>
  if (!s) return <p className="muted">Loading…</p>

  const rows: [string, React.ReactNode][] = [
    ['Signed in as', s.user],
    ['GitHub login', s.auth_enabled ? 'on' : 'off (everyone is "local")'],
    ['Repository', <a href={s.repo_url} target="_blank" rel="noreferrer">{s.repo}</a>],
    ['Branch', s.branch],
    ['Argo CD', <a href={s.argocd_url} target="_blank" rel="noreferrer">{s.argocd_url}</a>],
    ['Image registry', <code>{s.image_registry}</code>],
    ['Service addresses', <code>http://&lt;name&gt;.{s.domain}</code>],
    ['Argo CD check every', s.poll_interval],
  ]

  return (
    <>
      <header className="page-header">
        <h1>Settings</h1>
        <p className="muted">Read from the portal's environment variables (see .env.example). Secrets are not shown.</p>
      </header>
      <dl className="panel settings">
        {rows.map(([k, v]) => (
          <div key={k}>
            <dt className="muted">{k}</dt>
            <dd>{v}</dd>
          </div>
        ))}
      </dl>
    </>
  )
}
