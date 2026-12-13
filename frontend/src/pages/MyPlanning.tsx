import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { api, fmtDateTime, fmtRange, type MyAssignment } from '../api'

export default function MyPlanning() {
  const [items, setItems] = useState<MyAssignment[] | null>(null)
  const [error, setError] = useState('')

  const load = () => api.myAssignments().then(setItems).catch((e) => setError(e.message))
  useEffect(() => { load() }, [])

  async function leave(shiftId: number) {
    try {
      await api.unsignup(shiftId)
      await load()
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Erreur')
    }
  }

  if (!items) return error ? <p className="alert error">{error}</p> : <p className="muted">Chargement…</p>

  return (
    <>
      <h1>Mon planning</h1>
      {items.length > 0 && (
        <p>
          <a className="btn" href="/api/me/calendar.ics">📅 Tout ajouter à mon agenda</a>
        </p>
      )}
      {error && <p className="alert error">{error}</p>}
      {items.length === 0 && <p className="muted">Tu n’es inscrit sur aucun créneau. <Link to="/">Voir les soirées</Link></p>}
      <ul className="list">
        {items.map((a) => (
          <li key={a.assignment_id} className="card shift">
            <div className="shift-info">
              <strong>{a.post_name}</strong> · {fmtRange(a.start_time, a.end_time)}
              <div className="muted small">
                <Link to={`/soirees/${a.event_id}`}>{a.event_title}</Link> · {fmtDateTime(a.start_time)}
                {a.location && ` · 📍 ${a.location}`}
              </div>
            </div>
            <div className="row">
              <a className="btn ghost" href={`/api/me/shifts/${a.shift_id}/calendar.ics`}>📅 Agenda</a>
              <button className="btn ghost" onClick={() => leave(a.shift_id)}>Me désinscrire</button>
            </div>
          </li>
        ))}
      </ul>
    </>
  )
}
