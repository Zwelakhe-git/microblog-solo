import { Fragment, useCallback, useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { api, timeAgo } from '../api.ts'
import type { PortalEvent, Service } from '../types.ts'
import StatusBadge from './StatusBadge.tsx'

export default function Catalog() {
  const [services, setServices] = useState<Service[] | null>(null)
  const [open, setOpen] = useState<string | null>(null)
  const [events, setEvents] = useState<PortalEvent[]>([])
  const [error, setError] = useState<string | null>(null)
  const [deleting, setDeleting] = useState<string | null>(null)

  const load = useCallback(() => {
    api<Service[]>('/api/v1/services')
      .then((s) => {
        setServices(s)
        setError(null)
      })
      .catch((e) => setError(e.message))
  }, [])

  useEffect(() => {
    load()
    const t = setInterval(load, 10000)
    return () => clearInterval(t)
  }, [load])

  const toggle = (name: string) => {
    if (open === name) return setOpen(null)
    setOpen(name)
    setEvents([])
    api<PortalEvent[]>(`/api/v1/services/${name}/events`).then(setEvents).catch(() => {})
  }

  const remove = async (name: string) => {
    if (!window.confirm(`Delete ${name}? Its code, chart values and Argo CD app are removed from the repo.`)) return
    setDeleting(name)
    try {
      await api(`/api/v1/services/${name}`, { method: 'DELETE' })
      load()
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setDeleting(null)
    }
  }

  return (
    <>
      <header className="page-header row">
        <div>
          <h1>Service Catalog</h1>
          <p className="muted">Every service created through the Golden Path, with its Argo CD status.</p>
        </div>
        <Link className="button" to="/create">
          New service
        </Link>
      </header>
      {error && <div className="alert error">{error}</div>}
      {!services ? (
        <p className="muted">Loading…</p>
      ) : services.length === 0 ? (
        <div className="panel empty">
          No services yet. <Link to="/create">Create the first one</Link>.
        </div>
      ) : (
        <table className="table">
          <thead>
            <tr>
              <th>Service</th>
              <th>Author</th>
              <th>Status</th>
              <th>Created</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {services.map((s) => (
              <Fragment key={s.service_name}>
                <tr className="clickable" onClick={() => toggle(s.service_name)}>
                  <td>
                    <b>{s.service_name}</b>
                  </td>
                  <td>{s.author}</td>
                  <td>
                    <StatusBadge health={s.health_status} sync={s.sync_status} />
                  </td>
                  <td className="muted">{timeAgo(s.created_at)}</td>
                  <td className="actions" onClick={(e) => e.stopPropagation()}>
                    <a href={s.argocd_url} target="_blank" rel="noreferrer">
                      Argo CD
                    </a>
                    <a href={s.repo_url} target="_blank" rel="noreferrer">
                      Code
                    </a>
                    <button className="danger" disabled={deleting !== null} onClick={() => remove(s.service_name)}>
                      {deleting === s.service_name ? 'Deleting…' : 'Delete'}
                    </button>
                  </td>
                </tr>
                {open === s.service_name && (
                  <tr className="details">
                    <td colSpan={5}>
                      <div className="detail-grid">
                        <div>
                          <p>
                            <span className="muted">Address: </span>
                            <a href={s.url} target="_blank" rel="noreferrer">
                              {s.url}
                            </a>
                          </p>
                          <p>
                            <span className="muted">Image: </span>
                            <code>{s.images.join(', ') || 'none deployed yet'}</code>
                          </p>
                          <p>
                            <span className="muted">First Healthy: </span>
                            {s.deployed_at ? new Date(s.deployed_at).toLocaleString() : 'not yet'}
                          </p>
                          {s.health_status !== 'Healthy' && (
                            <p className="muted small">
                              No image yet? Jenkins builds it within a few minutes of a push (or run{' '}
                              <code>./platform/build.sh {s.service_name}</code>).
                            </p>
                          )}
                        </div>
                        <ul className="events">
                          {events.map((e) => (
                            <li key={e.id}>
                              <span className={`dot ${e.type}`} />
                              {e.message}
                              <span className="muted">
                                {' '}
                                · {e.actor} · {timeAgo(e.created_at)}
                              </span>
                            </li>
                          ))}
                        </ul>
                      </div>
                    </td>
                  </tr>
                )}
              </Fragment>
            ))}
          </tbody>
        </table>
      )}
    </>
  )
}
