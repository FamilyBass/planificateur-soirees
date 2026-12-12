import { useCallback, useEffect, useState } from 'react'
import { Link, useParams } from 'react-router-dom'
import { api, fmtDateTime, fmtRange, type EventDetail, type ShiftView } from '../api'
import { useAuth } from '../auth'

export default function EventPage() {
  const { id } = useParams()
  const { user } = useAuth()
  const [ev, setEv] = useState<EventDetail | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState<number | null>(null)

  const load = useCallback(() => api.event(Number(id)).then(setEv).catch((e) => setError(e.message)), [id])
  useEffect(() => { load() }, [load])

  async function toggle(s: ShiftView, mine: boolean) {
    setBusy(s.id)
    setError('')
    try {
      await (mine ? api.unsignup(s.id) : api.signup(s.id))
      await load()
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Erreur')
    } finally {
      setBusy(null)
    }
  }

  if (!ev) return error ? <p className="alert error">{error}</p> : <p className="muted">Chargement…</p>
  const canSignup = user?.role === 'volunteer'

  return (
    <>
      <Link to="/" className="muted small">← Soirées</Link>
      <h1>{ev.title}</h1>
      <p className="muted">{fmtDateTime(ev.date_start)} → {fmtDateTime(ev.date_end)}{ev.location && ` · 📍 ${ev.location}`}</p>
      {ev.description && <p>{ev.description}</p>}
      {user?.role === 'viewer' && <p className="alert info">Lecture seule : ton profil ne permet pas de t’inscrire.</p>}
      {error && <p className="alert error" role="alert">{error}</p>}
      {ev.posts.length === 0 && <p className="muted">Aucun poste défini pour cette soirée.</p>}

      {ev.posts.map((p) => (
        <section key={p.id} className="card post">
          <h2>{p.name}</h2>
          {p.description && <p className="muted small">{p.description}</p>}
          {p.shifts.length === 0 && <p className="muted small">Aucun créneau.</p>}
          {p.shifts.map((s) => {
            const mine = s.volunteers.some((v) => v.user_id === user?.id)
            const full = s.volunteers.length >= s.max_volunteers
            return (
              <div key={s.id} className={'shift' + (mine ? ' mine' : '')}>
                <div className="shift-info">
                  <strong>{fmtRange(s.start_time, s.end_time)}</strong>
                  <span className={'count' + (full ? ' full' : '')}>{s.volunteers.length}/{s.max_volunteers}</span>
                  <div className="muted small">{s.volunteers.map((v) => v.pseudo).join(', ') || 'Personne pour l’instant'}</div>
                </div>
                {canSignup && (
                  <button
                    className={'btn ' + (mine ? 'ghost' : 'primary')}
                    disabled={busy === s.id || (!mine && full)}
                    onClick={() => toggle(s, mine)}
                  >
                    {mine ? 'Me désinscrire' : full ? 'Complet' : 'M’inscrire'}
                  </button>
                )}
              </div>
            )
          })}
        </section>
      ))}
    </>
  )
}
