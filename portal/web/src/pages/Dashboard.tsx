import { useEffect, useState } from 'react'
import { api, timeAgo } from '../api.ts'
import type { PortalEvent, Stats } from '../types.ts'

const days = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun']

export default function Dashboard() {
  const [stats, setStats] = useState<Stats | null>(null)
  const [events, setEvents] = useState<PortalEvent[]>([])
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    const load = () =>
      Promise.all([api<Stats>('/api/v1/services/dashboard/stats'), api<PortalEvent[]>('/api/v1/events')])
        .then(([s, e]) => {
          setStats(s)
          setEvents(e.slice(0, 8))
          setError(null)
        })
        .catch((e) => setError(e.message))
    load()
    const t = setInterval(load, 15000)
    return () => clearInterval(t)
  }, [])

  if (error) return <div className="alert error">{error}</div>
  if (!stats) return <p className="muted">Loading…</p>

  const max = Math.max(1, ...stats.deploys_this_week)
  const ttfd = stats.time_to_first_deploy_minutes

  return (
    <>
      <header className="page-header">
        <h1>Dashboard</h1>
        <p className="muted">How the platform is doing.</p>
      </header>
      {!stats.argocd_available && (
        <div className="alert warn">Argo CD is not reachable, so health numbers are missing.</div>
      )}
      <div className="cards">
        <Card title="Total services" value={stats.total_services} hint="Created through the Golden Path" />
        <Card title="Healthy services" value={stats.healthy_services} hint="Reported Healthy by Argo CD" />
        <Card title="Events" value={stats.total_events} hint="Everything the portal recorded" />
        <Card
          title="Time to first deploy"
          value={ttfd === null ? '—' : `${Math.round(ttfd)} min`}
          hint="Average from creation to Healthy"
        />
      </div>

      <section className="panel">
        <h2>Deploys this week</h2>
        <div className="bars">
          {stats.deploys_this_week.map((n, i) => (
            <div className="bar-col" key={days[i]}>
              <span className="bar-value">{n}</span>
              <div className="bar" style={{ height: `${(n / max) * 120}px` }} />
              <span className="muted">{days[i]}</span>
            </div>
          ))}
        </div>
      </section>

      <section className="panel">
        <h2>Recent events</h2>
        {events.length === 0 ? (
          <p className="muted">Nothing yet. Create your first service.</p>
        ) : (
          <ul className="events">
            {events.map((e) => (
              <li key={e.id}>
                <span className={`dot ${e.type}`} />
                <b>{e.service_name}</b> {e.message}
                <span className="muted">
                  {' '}
                  · {e.actor} · {timeAgo(e.created_at)}
                </span>
              </li>
            ))}
          </ul>
        )}
      </section>
    </>
  )
}

function Card({ title, value, hint }: { title: string; value: number | string; hint: string }) {
  return (
    <div className="card">
      <span className="muted">{title}</span>
      <strong>{value}</strong>
      <span className="muted small">{hint}</span>
    </div>
  )
}
