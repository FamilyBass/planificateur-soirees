import { useEffect, useState } from 'react'
import { api, fmtDateTime, type EventDetail, type TimeRange } from '../api'
import { SlotPicker, defaultSlot, slotToISO, type Slot } from '../slots'

const fmtRangeFull = (r: TimeRange) => `${fmtDateTime(r.start_time)} → ${fmtDateTime(r.end_time)}`

/** Préférences du bénévole : plages où il n'est pas disponible + postes qu'il souhaite tenir. */
export default function PreferencesForm({ ev, forUser, onSaved }: {
  ev: EventDetail
  /** Si fourni, l'admin saisit les préférences de ce bénévole à sa place. */
  forUser?: { id: number; pseudo: string }
  onSaved?: () => void
}) {
  const [posts, setPosts] = useState<number[]>([])
  const [unavail, setUnavail] = useState<TimeRange[]>([])
  const [slot, setSlot] = useState<Slot>(() => defaultSlot(ev.date_start))
  const [loaded, setLoaded] = useState(false)
  const [dirty, setDirty] = useState(false)
  const [saving, setSaving] = useState(false)
  const [msg, setMsg] = useState('')
  const [error, setError] = useState('')

  useEffect(() => {
    ;(forUser ? api.userPreferences(ev.id, forUser.id) : api.preferences(ev.id))
      .then((p) => { setPosts(p.post_ids); setUnavail(p.unavailabilities); setLoaded(true) })
      .catch((e) => setError(e.message))
  }, [ev.id, forUser?.id])

  const change = <T,>(set: (v: T) => void) => (v: T) => { set(v); setDirty(true); setMsg('') }

  function addUnavail() {
    const r = slotToISO(slot)
    if (new Date(r.end_time) <= new Date(r.start_time)) return
    change(setUnavail)([...unavail, r].sort((a, b) => a.start_time.localeCompare(b.start_time)))
  }

  async function save() {
    setSaving(true)
    setError('')
    try {
      const body = { post_ids: posts, unavailabilities: unavail }
      const p = forUser ? await api.saveUserPreferences(ev.id, forUser.id, body) : await api.savePreferences(ev.id, body)
      setPosts(p.post_ids)
      setUnavail(p.unavailabilities)
      setDirty(false)
      setMsg(forUser ? `Préférences de ${forUser.pseudo} enregistrées.` : 'Préférences enregistrées. L’organisateur en tient compte pour générer le planning.')
      onSaved?.()
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Erreur')
    } finally {
      setSaving(false)
    }
  }

  if (!loaded) return error ? <p className="alert error">{error}</p> : <p className="muted">Chargement…</p>

  return (
    <>
      {!forUser && (
        <p className="muted small">
          Indique quand tu n’es pas disponible et sur quels postes tu aimerais être. L’organisateur peut ensuite
          générer le planning automatiquement en tenant compte de tes choix (tu pourras toujours le modifier).
        </p>
      )}
      {error && <p className="alert error" role="alert">{error}</p>}
      {msg && <p className="alert ok">{msg}</p>}

      <section className="card">
        <h2>Postes souhaités</h2>
        <p className="muted small">
          {forUser ? 'Aucun poste coché = tous les postes conviennent' : 'Aucun poste coché = tous les postes me conviennent'}
          {ev.posts.some((p) => p.restricted) && ' (sauf les postes « sur sélection », réservés à ceux qui les cochent)'}.
          {forUser ? ' Dès qu’un poste est coché, il n’est placé que sur les postes cochés.' : ' Dès qu’un poste est coché, je ne serai placé que sur les postes cochés.'}
        </p>
        <div className="checks">
          {ev.posts.map((p) => (
            <label key={p.id} className="check">
              <input
                type="checkbox"
                checked={posts.includes(p.id)}
                onChange={(e) => change(setPosts)(e.target.checked ? [...posts, p.id] : posts.filter((x) => x !== p.id))}
              />
              {p.name}{p.restricted && <span className="badge">sur sélection</span>}
            </label>
          ))}
        </div>
      </section>

      <section className="card">
        <h2>{forUser ? 'Indisponibilités' : 'Quand je ne suis pas disponible'}</h2>
        <p className="muted small">{forUser ? 'Pas d’affectation' : 'Je ne serai pas affecté'} sur ces plages horaires.</p>
        {unavail.length === 0 && <p className="muted small">{forUser ? 'Aucune indisponibilité : disponible toute la soirée.' : 'Aucune indisponibilité : je suis dispo toute la soirée.'}</p>}
        <ul className="list">
          {unavail.map((r, i) => (
            <li key={i} className="row between">
              <span>🚫 {fmtRangeFull(r)}</span>
              <button className="btn ghost small" onClick={() => change(setUnavail)(unavail.filter((_, j) => j !== i))}>Retirer</button>
            </li>
          ))}
        </ul>
        <SlotPicker value={slot} onChange={setSlot} />
        <button type="button" className="btn" onClick={addUnavail}>+ Ajouter cette plage</button>
      </section>

      <button className="btn primary" disabled={saving || !dirty} onClick={save}>
        {saving ? 'Enregistrement…' : dirty ? 'Enregistrer mes préférences' : 'Enregistré'}
      </button>
    </>
  )
}
