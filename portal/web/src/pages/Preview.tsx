import { useEffect, useState } from 'react'
import { api, post } from '../api.ts'
import type { Image } from '../types.ts'

export default function Preview() {
  const [images, setImages] = useState<Image[] | null>(null)
  const [chosen, setChosen] = useState<Record<string, string>>({})
  const [busy, setBusy] = useState<string | null>(null)
  const [message, setMessage] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)

  const load = () =>
    api<Image[]>('/api/v1/preview/images')
      .then((list) => {
        setImages(list)
        setChosen(Object.fromEntries(list.map((i) => [i.service, i.current_tag])))
      })
      .catch((e) => setError(e.message))

  useEffect(() => {
    load()
  }, [])

  const deploy = async (service: string) => {
    setBusy(service)
    setMessage(null)
    setError(null)
    try {
      const res = await post<{ message: string }>('/api/v1/preview/deploy', { service, tag: chosen[service] })
      setMessage(res.message)
      load()
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setBusy(null)
    }
  }

  return (
    <>
      <header className="page-header">
        <h1>Preview Builds</h1>
        <p className="muted">
          Run any image version in the registry. A pinned service keeps that version until you pin another one;
          new CI builds do not replace it.
        </p>
      </header>
      {message && <div className="alert success">{message}</div>}
      {error && <div className="alert error">{error}</div>}
      {!images ? (
        <p className="muted">Loading…</p>
      ) : images.length === 0 ? (
        <div className="panel empty">No services yet.</div>
      ) : (
        <table className="table">
          <thead>
            <tr>
              <th>Service</th>
              <th>Running</th>
              <th>Deploy version</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {images.map((img) => (
              <tr key={img.service}>
                <td>
                  <b>{img.service}</b>
                </td>
                <td>
                  <code>{img.current_tag}</code>
                  {img.pinned && <span className="badge amber pin">pinned</span>}
                </td>
                <td>
                  {img.error ? (
                    <span className="badge red">{img.error}</span>
                  ) : img.tags.length === 0 ? (
                    <span className="muted small">
                      No images yet — Jenkins builds it after the next push
                    </span>
                  ) : (
                    <select
                      value={chosen[img.service] ?? ''}
                      onChange={(e) => setChosen({ ...chosen, [img.service]: e.target.value })}
                    >
                      {!img.tags.includes(chosen[img.service]) && <option value="">choose…</option>}
                      {img.tags.map((t) => (
                        <option key={t}>{t}</option>
                      ))}
                    </select>
                  )}
                </td>
                <td className="actions">
                  <button
                    className="button"
                    disabled={busy !== null || !img.tags.includes(chosen[img.service]) || chosen[img.service] === img.current_tag}
                    onClick={() => deploy(img.service)}
                  >
                    {busy === img.service ? 'Deploying…' : 'Deploy'}
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </>
  )
}
