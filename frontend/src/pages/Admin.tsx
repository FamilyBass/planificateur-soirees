import { useCallback, useEffect, useState, type FormEvent } from 'react'
import {
  api, fmtDateTime, fmtRange, isoToLocal, localToISO,
  type EventDetail, type EventItem, type Role, type User,
} from '../api'
import { useAuth } from '../auth'

type Tab = 'events' | 'pending' | 'users'

const errMsg = (e: unknown) => (e instanceof Error ? e.message : 'Erreur')

export default function Admin() {
  const [tab, setTab] = useState<Tab>('events')
  const [pendingCount, setPendingCount] = useState(0)

  useEffect(() => {
    api.users('pending').then((u) => setPendingCount(u.length)).catch(() => undefined)
  }, [tab])

  return (
    <>
      <h1>Administration</h1>
      <div className="tabs" role="tablist">
        <button className={tab === 'events' ? 'active' : ''} onClick={() => setTab('events')}>Soirées</button>
        <button className={tab === 'pending' ? 'active' : ''} onClick={() => setTab('pending')}>
          Demandes{pendingCount > 0 && <span className="badge red">{pendingCount}</span>}
        </button>
        <button className={tab === 'users' ? 'active' : ''} onClick={() => setTab('users')}>Utilisateurs</button>
      </div>
      {tab === 'events' && <EventsAdmin />}
      {tab === 'pending' && <PendingAdmin onChange={setPendingCount} />}
      {tab === 'users' && <UsersAdmin />}
    </>
  )
}

/* ---------------- Soirées / postes / créneaux ---------------- */

function EventsAdmin() {
  const [events, setEvents] = useState<EventItem[]>([])
  const [selected, setSelected] = useState<number | null>(null)
  const [creating, setCreating] = useState(false)
  const [error, setError] = useState('')

  const load = useCallback(() => api.events().then(setEvents).catch((e) => setError(errMsg(e))), [])
  useEffect(() => { load() }, [load])

  if (selected !== null) {
    return <EventEditor id={selected} onBack={() => { setSelected(null); load() }} />
  }
  return (
    <>
      {error && <p className="alert error">{error}</p>}
      <button className="btn primary" onClick={() => setCreating(!creating)}>{creating ? 'Annuler' : '+ Nouvelle soirée'}</button>
      {creating && <EventForm onSaved={(e) => { setCreating(false); setSelected(e.id) }} />}
      <ul className="list">
        {events.map((e) => (
          <li key={e.id}>
            <button className="card link-card wide" onClick={() => setSelected(e.id)}>
              <strong>{e.title}</strong>
              <span className={'badge' + (e.is_published ? ' green' : '')}>{e.is_published ? 'publiée' : 'brouillon'}</span>
              <span className="muted">{fmtDateTime(e.date_start)}</span>
            </button>
          </li>
        ))}
      </ul>
    </>
  )
}

function EventForm({ event, onSaved }: { event?: EventItem; onSaved: (e: EventItem) => void }) {
  const [f, setF] = useState({
    title: event?.title ?? '',
    date_start: event ? isoToLocal(event.date_start) : '',
    date_end: event ? isoToLocal(event.date_end) : '',
    location: event?.location ?? '',
    description: event?.description ?? '',
    is_published: event?.is_published ?? false,
  })
  const [error, setError] = useState('')

  async function submit(e: FormEvent) {
    e.preventDefault()
    setError('')
    const body = { ...f, date_start: localToISO(f.date_start), date_end: localToISO(f.date_end) }
    try {
      onSaved(event ? await api.updateEvent(event.id, body) : await api.createEvent(body))
    } catch (err) {
      setError(errMsg(err))
    }
  }

  return (
    <form className="card form" onSubmit={submit}>
      <label>Titre<input required value={f.title} onChange={(e) => setF({ ...f, title: e.target.value })} /></label>
      <label>Début<input required type="datetime-local" value={f.date_start} onChange={(e) => setF({ ...f, date_start: e.target.value })} /></label>
      <label>Fin<input required type="datetime-local" value={f.date_end} onChange={(e) => setF({ ...f, date_end: e.target.value })} /></label>
      <label>Lieu<input value={f.location} onChange={(e) => setF({ ...f, location: e.target.value })} /></label>
      <label>Description<textarea rows={3} value={f.description} onChange={(e) => setF({ ...f, description: e.target.value })} /></label>
      <label className="check"><input type="checkbox" checked={f.is_published} onChange={(e) => setF({ ...f, is_published: e.target.checked })} /> Publiée (visible des bénévoles)</label>
      {error && <p className="alert error">{error}</p>}
      <button className="btn primary">Enregistrer</button>
    </form>
  )
}

function EventEditor({ id, onBack }: { id: number; onBack: () => void }) {
  const [ev, setEv] = useState<EventDetail | null>(null)
  const [users, setUsers] = useState<User[]>([])
  const [editing, setEditing] = useState(false)
  const [error, setError] = useState('')
  const [postName, setPostName] = useState('')
  const [editingShift, setEditingShift] = useState<number | null>(null)

  const load = useCallback(() => api.event(id).then(setEv).catch((e) => setError(errMsg(e))), [id])
  useEffect(() => {
    load()
    api.users('active').then(setUsers).catch(() => undefined)
  }, [load])

  const run = async (fn: () => Promise<unknown>) => {
    setError('')
    try { await fn(); await load() } catch (e) { setError(errMsg(e)) }
  }

  if (!ev) return error ? <p className="alert error">{error}</p> : <p className="muted">Chargement…</p>
  const assignable = users.filter((u) => u.role !== 'viewer')

  return (
    <>
      <button className="btn ghost small" onClick={onBack}>← Retour</button>
      <h2>{ev.title}</h2>
      <div className="row">
        <button className="btn" onClick={() => setEditing(!editing)}>{editing ? 'Fermer' : 'Modifier'}</button>
        <button className="btn danger" onClick={async () => {
          if (confirm(`Supprimer « ${ev.title} » et tous ses postes/créneaux/inscriptions ?`)) {
            try { await api.deleteEvent(ev.id); onBack() } catch (e) { setError(errMsg(e)) }
          }
        }}>Supprimer</button>
      </div>
      {editing && <EventForm event={ev} onSaved={() => { setEditing(false); load() }} />}
      {error && <p className="alert error">{error}</p>}

      <form className="row" onSubmit={(e) => { e.preventDefault(); run(async () => { await api.createPost(ev.id, { name: postName, description: '' }); setPostName('') }) }}>
        <input required placeholder="Nouveau poste (Bar, Caisse, Accueil…)" value={postName} onChange={(e) => setPostName(e.target.value)} list="post-suggestions" />
        <datalist id="post-suggestions">
          {['Bar', 'Caisse', 'Accueil', 'Montage', 'Démontage', 'Régie/Son', 'Sécurité'].map((n) => <option key={n} value={n} />)}
        </datalist>
        <button className="btn primary">Ajouter</button>
      </form>

      {ev.posts.map((p) => (
        <section key={p.id} className="card post">
          <div className="row between">
            <h3>{p.name}</h3>
            <button className="btn danger small" onClick={() => confirm(`Supprimer le poste « ${p.name} » ?`) && run(() => api.deletePost(p.id))}>Supprimer le poste</button>
          </div>
          {p.shifts.map((s) => editingShift === s.id ? (
            <div key={s.id} className="shift">
              <ShiftForm
                initial={s}
                submitLabel="Enregistrer"
                onCancel={() => setEditingShift(null)}
                onAdd={(v) => run(async () => { await api.updateShift(s.id, v); setEditingShift(null) })}
              />
            </div>
          ) : (
            <div key={s.id} className="shift">
              <div className="shift-info">
                <strong>{fmtRange(s.start_time, s.end_time)}</strong> <span className="count">{s.volunteers.length}/{s.max_volunteers}</span>
                <div className="chips">
                  {s.volunteers.map((v) => (
                    <span key={v.user_id} className="chip">{v.pseudo}
                      <button aria-label={`Retirer ${v.pseudo}`} onClick={() => run(() => api.adminUnassign(s.id, v.user_id))}>×</button>
                    </span>
                  ))}
                </div>
                <select defaultValue="" onChange={(e) => { const uid = Number(e.target.value); e.target.value = ''; if (uid) run(() => api.adminAssign(s.id, uid)) }}>
                  <option value="">+ Affecter un bénévole…</option>
                  {assignable.filter((u) => !s.volunteers.some((v) => v.user_id === u.id)).map((u) => <option key={u.id} value={u.id}>{u.pseudo}</option>)}
                </select>
              </div>
              <button className="btn small" onClick={() => setEditingShift(s.id)}>Modifier</button>
              <button className="btn danger small" onClick={() => confirm('Supprimer ce créneau ?') && run(() => api.deleteShift(s.id))}>Supprimer</button>
            </div>
          ))}
          <ShiftForm defaultStart={ev.date_start} onAdd={(s) => run(() => api.createShift(p.id, s))} />
        </section>
      ))}
    </>
  )
}

function ShiftForm({ defaultStart, initial, submitLabel = '+ Créneau', onCancel, onAdd }: {
  defaultStart?: string
  initial?: { start_time: string; end_time: string; max_volunteers: number }
  submitLabel?: string
  onCancel?: () => void
  onAdd: (s: { start_time: string; end_time: string; max_volunteers: number }) => void
}) {
  const [start, setStart] = useState(isoToLocal(initial?.start_time ?? defaultStart ?? ''))
  const [end, setEnd] = useState(initial ? isoToLocal(initial.end_time) : '')
  const [max, setMax] = useState(initial?.max_volunteers ?? 2)
  return (
    <form className="row wrap" onSubmit={(e) => { e.preventDefault(); onAdd({ start_time: localToISO(start), end_time: localToISO(end), max_volunteers: max }) }}>
      <label className="inline">Début<input required type="datetime-local" value={start} onChange={(e) => setStart(e.target.value)} /></label>
      <label className="inline">Fin<input required type="datetime-local" value={end} onChange={(e) => setEnd(e.target.value)} /></label>
      <label className="inline">Places<input required type="number" min={1} value={max} onChange={(e) => setMax(Number(e.target.value))} /></label>
      <button className="btn">{submitLabel}</button>
      {onCancel && <button type="button" className="btn ghost" onClick={onCancel}>Annuler</button>}
    </form>
  )
}

/* ---------------- Demandes de compte ---------------- */

function PendingAdmin({ onChange }: { onChange: (n: number) => void }) {
  const [list, setList] = useState<User[]>([])
  const [roles, setRoles] = useState<Record<number, Role>>({})
  const [error, setError] = useState('')

  const load = useCallback(() => api.users('pending').then((u) => { setList(u); onChange(u.length) }).catch((e) => setError(errMsg(e))), [onChange])
  useEffect(() => { load() }, [load])

  const act = async (fn: () => Promise<unknown>) => {
    setError('')
    try { await fn(); await load() } catch (e) { setError(errMsg(e)) }
  }

  return (
    <>
      {error && <p className="alert error">{error}</p>}
      {list.length === 0 && <p className="muted">Aucune demande en attente.</p>}
      <ul className="list">
        {list.map((u) => (
          <li key={u.id} className="card">
            <strong>{u.pseudo}</strong> <span className="muted">{u.email}{u.phone && ` · ${u.phone}`}</span>
            <div className="row wrap">
              <select value={roles[u.id] ?? 'volunteer'} onChange={(e) => setRoles({ ...roles, [u.id]: e.target.value as Role })}>
                <option value="volunteer">Bénévole</option>
                <option value="viewer">Lecteur</option>
                <option value="admin">Admin</option>
              </select>
              <button className="btn primary" onClick={() => act(() => api.approve(u.id, roles[u.id] ?? 'volunteer'))}>Accepter</button>
              <button className="btn danger" onClick={() => act(() => api.reject(u.id))}>Refuser</button>
            </div>
          </li>
        ))}
      </ul>
    </>
  )
}

/* ---------------- Utilisateurs ---------------- */

function UsersAdmin() {
  const { user: me } = useAuth()
  const [list, setList] = useState<User[]>([])
  const [error, setError] = useState('')
  const [info, setInfo] = useState('')

  const load = useCallback(() => api.users('active').then(setList).catch((e) => setError(errMsg(e))), [])
  useEffect(() => { load() }, [load])

  const act = async (fn: () => Promise<unknown>) => {
    setError('')
    setInfo('')
    try { await fn(); await load() } catch (e) { setError(errMsg(e)) }
  }

  return (
    <>
      {error && <p className="alert error">{error}</p>}
      {info && <p className="alert ok">{info}</p>}
      <ul className="list">
        {list.map((u) => (
          <li key={u.id} className="card row between wrap">
            <div><strong>{u.pseudo}</strong>{u.id === me?.id && <span className="badge">moi</span>}<div className="muted small">{u.email}</div></div>
            <div className="row">
              <select value={u.role} onChange={(e) => act(() => api.setRole(u.id, e.target.value as Role))}>
                <option value="viewer">Lecteur</option>
                <option value="volunteer">Bénévole</option>
                <option value="admin">Admin</option>
              </select>
              <button className="btn danger small" onClick={() => confirm(`Supprimer le profil de ${u.pseudo} et ses inscriptions ?`) && act(() => api.deleteUser(u.id))}>Supprimer</button>
            </div>
          </li>
        ))}
      </ul>
      <div className="card">
        <h3>Nettoyage après les soirées</h3>
        <p className="muted small">Supprime tous les comptes actifs « bénévole » et « lecteur » (et leurs inscriptions). Les admins sont conservés.</p>
        <button className="btn danger" onClick={() => confirm('Supprimer TOUS les bénévoles et lecteurs ? Action irréversible.') &&
          act(async () => { const r = await api.purge(['volunteer', 'viewer']); setInfo(`${r.deleted} profil(s) supprimé(s).`) })}>
          Supprimer tous les bénévoles et lecteurs
        </button>
      </div>
    </>
  )
}
