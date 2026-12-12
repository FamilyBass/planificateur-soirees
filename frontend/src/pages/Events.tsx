import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { api, fmtDateTime, type EventItem } from '../api'

export default function Events() {
  const [events, setEvents] = useState<EventItem[] | null>(null)
  const [error, setError] = useState('')

  useEffect(() => {
    api.events().then(setEvents).catch((e) => setError(e.message))
  }, [])

  if (error) return <p className="alert error">{error}</p>
  if (!events) return <p className="muted">Chargement…</p>

  return (
    <>
      <h1>Soirées</h1>
      {events.length === 0 && <p className="muted">Aucune soirée publiée pour le moment.</p>}
      <ul className="list">
        {events.map((e) => (
          <li key={e.id}>
            <Link to={`/soirees/${e.id}`} className="card link-card">
              <strong>{e.title}</strong>
              {!e.is_published && <span className="badge">brouillon</span>}
              <span className="muted">{fmtDateTime(e.date_start)} → {fmtDateTime(e.date_end)}</span>
              {e.location && <span className="muted">📍 {e.location}</span>}
            </Link>
          </li>
        ))}
      </ul>
    </>
  )
}
