import { useCallback, useEffect, useState } from 'react'
import { Link, useParams } from 'react-router-dom'
import { api, fmtDateTime, fmtRange, type EventDetail, type ShiftView, type TimeRange } from '../api'
import { useAuth } from '../auth'
import { SlotPicker, defaultSlot, slotToISO, type Slot } from '../slots'

export default function EventPage() {
  const { id } = useParams()
  const { user } = useAuth()
  const [ev, setEv] = useState<EventDetail | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState<number | null>(null)
  const [tab, setTab] = useState<'signup' | 'prefs' | 'global'>('signup')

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

      <div className="tabs" role="tablist">
        <button role="tab" aria-selected={tab === 'signup'} className={tab === 'signup' ? 'active' : ''} onClick={() => setTab('signup')}>Inscriptions</button>
        {canSignup && <button role="tab" aria-selected={tab === 'prefs'} className={tab === 'prefs' ? 'active' : ''} onClick={() => setTab('prefs')}>Mes préférences</button>}
        <button role="tab" aria-selected={tab === 'global'} className={tab === 'global' ? 'active' : ''} onClick={() => setTab('global')}>Planning global</button>
      </div>

      {tab === 'prefs' && canSignup && <PreferencesForm ev={ev} />}

      {tab === 'global' && <GlobalPlanning ev={ev} meId={user?.id} />}

      {tab === 'signup' && ev.posts.map((p) => (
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

const HOUR_PX = 96
const HOUR_MS = 3600_000
const COLORS = ['#e11d2e', '#2563eb', '#16a34a', '#d97706', '#9333ea', '#0891b2', '#db2777', '#65a30d']

type Bar = { key: string; start: number; end: number; title: string; sub: string; color: string; mine: boolean; full?: boolean; lane: number }

/** Répartit les barres sur des "voies" pour éviter les chevauchements visuels. */
function assignLanes(bars: Omit<Bar, 'lane'>[]): { bars: Bar[]; lanes: number } {
  const ends: number[] = []
  const out = [...bars].sort((a, b) => a.start - b.start).map((b) => {
    let lane = ends.findIndex((e) => e <= b.start)
    if (lane === -1) { lane = ends.length; ends.push(0) }
    ends[lane] = b.end
    return { ...b, lane }
  })
  return { bars: out, lanes: Math.max(1, ends.length) }
}

function GlobalPlanning({ ev, meId }: { ev: EventDetail; meId?: number }) {
  const [mode, setMode] = useState<'post' | 'person'>('post')
  const shifts = ev.posts.flatMap((p, pi) => p.shifts.map((s) => ({ p, pi, s })))
  if (shifts.length === 0) return <p className="muted">Aucun créneau défini pour cette soirée.</p>

  const t = (iso: string) => new Date(iso).getTime()
  const min = Math.floor(Math.min(...shifts.map((x) => t(x.s.start_time))) / HOUR_MS) * HOUR_MS
  const max = Math.ceil(Math.max(...shifts.map((x) => t(x.s.end_time))) / HOUR_MS) * HOUR_MS
  const hours = Math.max(1, Math.round((max - min) / HOUR_MS))
  const x = (ms: number) => ((ms - min) / HOUR_MS) * HOUR_PX
  const width = hours * HOUR_PX

  type Row = { key: string; label: string; color: string; bars: Bar[]; lanes: number }
  let rows: Row[]
  if (mode === 'post') {
    rows = ev.posts.filter((p) => p.shifts.length > 0).map((p) => {
      const color = COLORS[ev.posts.indexOf(p) % COLORS.length]
      const { bars, lanes } = assignLanes(p.shifts.map((s) => ({
        key: String(s.id), start: t(s.start_time), end: t(s.end_time), color,
        title: `${s.volunteers.length}/${s.max_volunteers}`,
        sub: s.volunteers.map((v) => v.pseudo).join(', ') || '—',
        mine: s.volunteers.some((v) => v.user_id === meId),
        full: s.volunteers.length >= s.max_volunteers,
      })))
      return { key: 'p' + p.id, label: p.name, color, bars, lanes }
    })
  } else {
    const people = new Map<number, { pseudo: string; items: Omit<Bar, 'lane'>[] }>()
    for (const { p, pi, s } of shifts) {
      for (const v of s.volunteers) {
        if (!people.has(v.user_id)) people.set(v.user_id, { pseudo: v.pseudo, items: [] })
        people.get(v.user_id)!.items.push({
          key: `${s.id}-${v.user_id}`, start: t(s.start_time), end: t(s.end_time),
          color: COLORS[pi % COLORS.length], title: p.name, sub: fmtRange(s.start_time, s.end_time), mine: v.user_id === meId,
        })
      }
    }
    rows = [...people.entries()]
      .sort((a, b) => a[1].pseudo.localeCompare(b[1].pseudo))
      .map(([id, { pseudo, items }]) => {
        const { bars, lanes } = assignLanes(items)
        return { key: 'u' + id, label: pseudo, color: '', bars, lanes }
      })
  }
  const laneH = mode === 'post' ? 52 : 40

  const ticks = Array.from({ length: hours + 1 }, (_, i) => min + i * HOUR_MS)
  const dayFmt = new Intl.DateTimeFormat('fr-FR', { weekday: 'short', day: 'numeric' })

  return (
    <section className="gantt-wrap">
      <div className="gantt-toolbar">
        <div className="seg">
          <button className={mode === 'post' ? 'active' : ''} onClick={() => setMode('post')}>Par poste</button>
          <button className={mode === 'person' ? 'active' : ''} onClick={() => setMode('person')}>Par bénévole</button>
        </div>
        <a
          className="btn small ghost"
          href={`/api/events/${ev.id}/planning.pdf?tz=${encodeURIComponent(Intl.DateTimeFormat().resolvedOptions().timeZone)}`}
          download
        >
          📄 Exporter en PDF
        </a>
        <span className="muted small">Fais défiler horizontalement →</span>
      </div>
      <div className="gantt">
        <div className="gantt-head">
          <div className="gantt-label" />
          <div className="gantt-track" style={{ width }}>
            {ticks.map((tk, i) => {
              const d = new Date(tk)
              const first = i === 0 || d.getHours() === 0
              return (
                <div key={tk} className="gantt-tick" style={{ left: x(tk) }}>
                  {first && <span className="gantt-day">{dayFmt.format(d)}</span>}
                  {String(d.getHours()).padStart(2, '0')}h
                </div>
              )
            })}
          </div>
        </div>
        {rows.length === 0 && <p className="muted small" style={{ padding: '1rem' }}>Aucun bénévole inscrit pour l’instant.</p>}
        {rows.map((r) => (
          <div key={r.key} className="gantt-row">
            <div className="gantt-label" title={r.label}>
              {r.color && <span className="dot" style={{ background: r.color }} />}
              {r.label}
            </div>
            <div className="gantt-track" style={{ width, height: r.lanes * laneH + 8 }}>
              {ticks.map((tk) => <div key={tk} className="gantt-grid" style={{ left: x(tk) }} />)}
              {r.bars.map((b) => (
                <div
                  key={b.key}
                  className={'gantt-bar' + (b.mine ? ' mine' : '') + (b.full ? ' full' : '')}
                  style={{ left: x(b.start) + 1, width: x(b.end) - x(b.start) - 2, top: 4 + b.lane * laneH, height: laneH - 4, background: b.color }}
                  title={`${b.title} · ${b.sub}`}
                >
                  <strong>{b.title}</strong>
                  <span>{b.sub}</span>
                </div>
              ))}
            </div>
          </div>
        ))}
      </div>
    </section>
  )
}

const fmtRangeFull = (r: TimeRange) => `${fmtDateTime(r.start_time)} → ${fmtDateTime(r.end_time)}`

/** Préférences du bénévole : plages où il n'est pas disponible + postes qu'il souhaite tenir. */
function PreferencesForm({ ev }: { ev: EventDetail }) {
  const [posts, setPosts] = useState<number[]>([])
  const [unavail, setUnavail] = useState<TimeRange[]>([])
  const [slot, setSlot] = useState<Slot>(() => defaultSlot(ev.date_start))
  const [loaded, setLoaded] = useState(false)
  const [dirty, setDirty] = useState(false)
  const [saving, setSaving] = useState(false)
  const [msg, setMsg] = useState('')
  const [error, setError] = useState('')

  useEffect(() => {
    api.preferences(ev.id)
      .then((p) => { setPosts(p.post_ids); setUnavail(p.unavailabilities); setLoaded(true) })
      .catch((e) => setError(e.message))
  }, [ev.id])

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
      const p = await api.savePreferences(ev.id, { post_ids: posts, unavailabilities: unavail })
      setPosts(p.post_ids)
      setUnavail(p.unavailabilities)
      setDirty(false)
      setMsg('Préférences enregistrées. L’organisateur en tient compte pour générer le planning.')
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Erreur')
    } finally {
      setSaving(false)
    }
  }

  if (!loaded) return error ? <p className="alert error">{error}</p> : <p className="muted">Chargement…</p>

  return (
    <>
      <p className="muted small">
        Indique quand tu n’es pas disponible et sur quels postes tu aimerais être. L’organisateur peut ensuite
        générer le planning automatiquement en tenant compte de tes choix (tu pourras toujours le modifier).
      </p>
      {error && <p className="alert error" role="alert">{error}</p>}
      {msg && <p className="alert ok">{msg}</p>}

      <section className="card">
        <h2>Postes souhaités</h2>
        <p className="muted small">Aucun poste coché = tous les postes me conviennent.</p>
        <div className="checks">
          {ev.posts.map((p) => (
            <label key={p.id} className="check">
              <input
                type="checkbox"
                checked={posts.includes(p.id)}
                onChange={(e) => change(setPosts)(e.target.checked ? [...posts, p.id] : posts.filter((x) => x !== p.id))}
              />
              {p.name}
            </label>
          ))}
        </div>
      </section>

      <section className="card">
        <h2>Quand je ne suis pas disponible</h2>
        <p className="muted small">Je ne serai pas affecté sur ces plages horaires.</p>
        {unavail.length === 0 && <p className="muted small">Aucune indisponibilité : je suis dispo toute la soirée.</p>}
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
