import { useState } from 'react'
import { Link } from 'react-router-dom'
import { post } from '../api.ts'
import type { Service } from '../types.ts'

const nameRe = /^[a-z][a-z0-9-]{1,38}[a-z0-9]$/

export default function CreateService() {
  const [name, setName] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [created, setCreated] = useState<Service | null>(null)

  const valid = nameRe.test(name) && !name.includes('--')

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!valid) return
    setBusy(true)
    setError(null)
    setCreated(null)
    try {
      setCreated(await post<Service>('/api/v1/services', { service_name: name }))
      setName('')
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <>
      <header className="page-header">
        <h1>Create Service</h1>
        <p className="muted">A new Go microservice through the Golden Path.</p>
      </header>

      <form className="panel form" onSubmit={submit}>
        <label htmlFor="name">Service name</label>
        <input
          id="name"
          value={name}
          onChange={(e) => setName(e.target.value.toLowerCase())}
          placeholder="e.g. feed-service"
          autoComplete="off"
        />
        <p className="muted small">Lowercase letters, digits and dashes; 3–40 characters; starts with a letter.</p>
        <button className="button" disabled={!valid || busy}>
          {busy ? 'Creating…' : 'Create service'}
        </button>
      </form>

      {error && <div className="alert error">{error}</div>}
      {created && (
        <div className="alert success">
          <b>{created.service_name}</b> was committed to Git. From here it is automatic:
          <ol>
            <li>Jenkins notices the commit (within a minute) and builds the image.</li>
            <li>Its bot commits the new image tag to <code>deploy/values/{created.service_name}.yaml</code>.</li>
            <li>
              Argo CD deploys it. Watch it turn Healthy in the <Link to="/services">Service Catalog</Link>, then open{' '}
              <a href={created.url} target="_blank" rel="noreferrer">
                {created.url}
              </a>
            </li>
            <li>
              To edit the code: <code>git pull</code>, change <code>services/{created.service_name}/</code>, push.
            </li>
          </ol>
        </div>
      )}

      <section className="panel">
        <h2>What the Golden Path creates</h2>
        <ul className="files">
          <li>
            <code>services/&lt;name&gt;/</code> — Go code with <code>/health</code> and <code>/ready</code>, a test, a
            Dockerfile
          </li>
          <li>
            <code>deploy/values/&lt;name&gt;.yaml</code> — image and address for the shared Helm chart{' '}
            <code>charts/service</code>
          </li>
          <li>
            <code>deploy/apps/&lt;name&gt;.yaml</code> — the Argo CD Application that deploys it
          </li>
        </ul>
      </section>
    </>
  )
}
