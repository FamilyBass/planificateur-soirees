import { useCallback, useEffect, useState, type FormEvent } from 'react'
import {
  api, fmtDateTime, fmtRange, fmtTime, isoToLocal, localToISO, postBody,
  type EventDetail, type EventItem, type GenerateReport, type Preferences, type PostView, type Role, type ShiftView, type User,
} from '../api'
import { useAuth } from '../auth'
import CalendarView from './CalendarView'
import PreferencesForm from './PreferencesForm'
import { SlotPicker, defaultSlot, slotFromISO, slotToISO, type Slot } from '../slots'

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

/** Affecte un bénévole : réutilise le créneau identique du poste, sinon le crée. */
async function assignToSlot(userId: number, post: PostView, slot: Slot) {
  const { start_time, end_time } = slotToISO(slot)
  const t0 = new Date(start_time).getTime()
  const t1 = new Date(end_time).getTime()
  const existing = post.shifts.find((s) => new Date(s.start_time).getTime() === t0 && new Date(s.end_time).getTime() === t1)
  if (existing) {
    if (existing.volunteers.some((v) => v.user_id === userId)) throw new Error('Ce bénévole est déjà affecté à ce créneau')
    const grow = existing.volunteers.length >= existing.max_volunteers
    if (grow) await api.updateShift(existing.id, { start_time, end_time, max_volunteers: existing.max_volunteers + 1 })
    try {
      await api.adminAssign(existing.id, userId)
    } catch (e) {
      if (grow) await api.updateShift(existing.id, { start_time, end_time, max_volunteers: existing.max_volunteers }).catch(() => undefined)
      throw e
    }
    return
  }
  const sh = (await api.createShift(post.id, { start_time, end_time, max_volunteers: 1 })) as { id: number }
  try {
    await api.adminAssign(sh.id, userId)
  } catch (e) {
    await api.deleteShift(sh.id).catch(() => undefined)
    throw e
  }
}

function AssignForm({ users, posts, fixedUserId, defaultSlot: ds, submitLabel, onCancel, onSubmit }: {
  users: User[]
  posts: PostView[]
  fixedUserId?: number
  defaultSlot: Slot
  submitLabel: string
  onCancel?: () => void
  onSubmit: (userId: number, post: PostView, slot: Slot) => void
}) {
  const [userId, setUserId] = useState<number>(fixedUserId ?? 0)
  const [postId, setPostId] = useState<number>(posts[0]?.id ?? 0)
  const [slot, setSlot] = useState<Slot>(ds)
  const post = posts.find((p) => p.id === postId) ?? posts[0]
  return (
    <form className="form assign-form" onSubmit={(e) => {
      e.preventDefault()
      if (post && (fixedUserId ?? userId)) onSubmit(fixedUserId ?? userId, post, slot)
    }}>
      {fixedUserId === undefined && (
        <label>Bénévole
          <select required value={userId || ''} onChange={(e) => setUserId(Number(e.target.value))}>
            <option value="">Choisir…</option>
            {users.map((u) => <option key={u.id} value={u.id}>{u.pseudo}</option>)}
          </select>
        </label>
      )}
      <label>Poste
        <select required value={post?.id ?? ''} onChange={(e) => setPostId(Number(e.target.value))}>
          {posts.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
        </select>
      </label>
      <SlotPicker value={slot} onChange={setSlot} />
      <div className="row">
        <button className="btn primary">{submitLabel}</button>
        {onCancel && <button type="button" className="btn ghost" onClick={onCancel}>Annuler</button>}
      </div>
    </form>
  )
}

function EventEditor({ id, onBack }: { id: number; onBack: () => void }) {
  const [ev, setEv] = useState<EventDetail | null>(null)
  const [users, setUsers] = useState<User[]>([])
  const [editing, setEditing] = useState(false)
  const [error, setError] = useState('')
  const [info, setInfo] = useState('')
  const [postName, setPostName] = useState('')
  const [postRestricted, setPostRestricted] = useState(false)
  const [editingShift, setEditingShift] = useState<number | null>(null)
  const [view, setView] = useState<'volunteer' | 'post' | 'calendar'>('volunteer')
  const [addingFor, setAddingFor] = useState<number | null>(null)

  const load = useCallback(() => api.event(id).then(setEv).catch((e) => setError(errMsg(e))), [id])
  const loadUsers = useCallback(() => api.users('active').then(setUsers).catch(() => undefined), [])
  useEffect(() => {
    load()
    loadUsers()
  }, [load, loadUsers])

  const run = async (fn: () => Promise<unknown>, ok = '') => {
    setError('')
    setInfo('')
    try { await fn(); await load(); setInfo(ok) } catch (e) { setError(errMsg(e)) }
  }

  if (!ev) return error ? <p className="alert error">{error}</p> : <p className="muted">Chargement…</p>
  const assignable = users.filter((u) => u.role !== 'viewer')
  const slot0 = defaultSlot(ev.date_start)

  const assign = (uid: number, post: PostView, slot: Slot) =>
    run(async () => { await assignToSlot(uid, post, slot); setAddingFor(null) },
      `Affecté : ${assignable.find((u) => u.id === uid)?.pseudo ?? ''} · ${post.name}`)

  // créneaux par bénévole
  const byUser = new Map<number, { shift: ShiftView; post: PostView }[]>()
  for (const p of ev.posts) for (const s of p.shifts) for (const v of s.volunteers) {
    byUser.set(v.user_id, [...(byUser.get(v.user_id) ?? []), { shift: s, post: p }])
  }
  for (const l of byUser.values()) l.sort((a, b) => a.shift.start_time.localeCompare(b.shift.start_time))
  const sortedUsers = [...assignable].sort((a, b) =>
    (byUser.has(a.id) ? 1 : 0) - (byUser.has(b.id) ? 1 : 0) || a.pseudo.localeCompare(b.pseudo))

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
      {info && <p className="alert ok">{info}</p>}

      <form className="row" onSubmit={(e) => { e.preventDefault(); run(async () => { await api.createPost(ev.id, { name: postName, description: '', restricted: postRestricted }); setPostName(''); setPostRestricted(false) }) }}>
        <input required placeholder="Nouveau poste (Bar, Caisse, Accueil…)" value={postName} onChange={(e) => setPostName(e.target.value)} list="post-suggestions" />
        <datalist id="post-suggestions">
          {['Bar', 'Caisse', 'Accueil', 'Montage', 'Démontage', 'Régie/Son', 'Sécurité'].map((n) => <option key={n} value={n} />)}
        </datalist>
        <label className="check" title="Seuls les bénévoles qui cochent ce poste y sont affectés automatiquement">
          <input type="checkbox" checked={postRestricted} onChange={(e) => setPostRestricted(e.target.checked)} />
          Sur sélection uniquement
        </label>
        <button className="btn primary">Ajouter</button>
      </form>

      {ev.posts.length === 0 ? (
        <p className="alert info">Commence par créer au moins un poste (Bar, Caisse…).</p>
      ) : (
        <>
          <section className="card">
            <h3>Affecter rapidement</h3>
            <p className="muted small">Le créneau est créé automatiquement s’il n’existe pas encore sur ce poste.</p>
            <AssignForm users={assignable} posts={ev.posts} defaultSlot={slot0} submitLabel="Affecter" onSubmit={assign} />
          </section>

          <VolunteerPrefs ev={ev} volunteers={assignable} reloadUsers={loadUsers} run={run} />

          <AutoPlan ev={ev} run={run} />

          <div className="gantt-toolbar">
            <div className="seg" role="tablist">
              <button className={view === 'volunteer' ? 'active' : ''} onClick={() => setView('volunteer')}>Par bénévole</button>
              <button className={view === 'post' ? 'active' : ''} onClick={() => setView('post')}>Par poste</button>
              <button className={view === 'calendar' ? 'active' : ''} onClick={() => setView('calendar')}>Calendrier</button>
            </div>
          </div>
        </>
      )}

      {view === 'calendar' && ev.posts.length > 0 && <CalendarView ev={ev} users={assignable} run={run} />}

      {view === 'volunteer' && ev.posts.length > 0 && (
        <>
          {assignable.length === 0 && <p className="muted">Aucun bénévole actif à affecter.</p>}
          {sortedUsers.map((u) => {
            const list = byUser.get(u.id) ?? []
            return (
              <section key={u.id} className="card post">
                <div className="row between">
                  <h3>{u.pseudo} <span className="count">{list.length}</span></h3>
                  <button className="btn small" onClick={() => setAddingFor(addingFor === u.id ? null : u.id)}>{addingFor === u.id ? 'Fermer' : '+ Créneau'}</button>
                </div>
                {list.length === 0 && addingFor !== u.id && <p className="muted small">Aucun créneau pour cette soirée.</p>}
                {list.map(({ shift, post }) => (
                  <div key={`${shift.id}`} className="shift">
                    <div className="shift-info">
                      <strong>{post.name}</strong>
                      <span className="muted small">{fmtDateTime(shift.start_time)} → {fmtRange(shift.start_time, shift.end_time)}</span>
                    </div>
                    <button className="btn danger small" onClick={() => run(() => api.adminUnassign(shift.id, u.id))}>Retirer</button>
                  </div>
                ))}
                {addingFor === u.id && (
                  <AssignForm users={assignable} posts={ev.posts} fixedUserId={u.id} defaultSlot={slot0}
                    submitLabel="Affecter" onCancel={() => setAddingFor(null)} onSubmit={assign} />
                )}
              </section>
            )
          })}
        </>
      )}

      {view === 'post' && ev.posts.map((p) => (
        <section key={p.id} className="card post">
          <div className="row between">
            <h3>{p.name}</h3>
            <label className="check small" title="Seuls les bénévoles qui cochent ce poste y sont affectés automatiquement">
              <input type="checkbox" checked={p.restricted}
                onChange={(e) => run(() => api.updatePost(p.id, postBody(p, { restricted: e.target.checked })))} />
              Sur sélection uniquement
            </label>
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
                <div><strong>{fmtDateTime(s.start_time)} → {fmtTime(s.end_time)}</strong> <span className="count">{s.volunteers.length}/{s.max_volunteers}</span></div>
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
              <div className="row wrap">
                <button className="btn small" onClick={() => setEditingShift(s.id)}>Modifier</button>
                <button className="btn small ghost" title="Crée un créneau de même durée juste après" onClick={() => {
                  const len = new Date(s.end_time).getTime() - new Date(s.start_time).getTime()
                  run(() => api.createShift(p.id, { start_time: s.end_time, end_time: new Date(new Date(s.end_time).getTime() + len).toISOString(), max_volunteers: s.max_volunteers }))
                }}>Dupliquer à la suite</button>
                <button className="btn danger small" onClick={() => confirm('Supprimer ce créneau ?') && run(() => api.deleteShift(s.id))}>Supprimer</button>
              </div>
            </div>
          ))}
          <ShiftForm defaultSlot={slot0} onAdd={(s) => run(() => api.createShift(p.id, s))} />
        </section>
      ))}
    </>
  )
}

/** Préférences de chaque bénévole, modifiables par l'admin (pour ceux qui n'utilisent pas l'application). */
function VolunteerPrefs({ ev, volunteers, reloadUsers, run }: {
  ev: EventDetail
  volunteers: User[]
  reloadUsers: () => void
  run: (fn: () => Promise<unknown>, ok?: string) => Promise<void>
}) {
  const [open, setOpen] = useState(false)
  const [prefs, setPrefs] = useState<Record<string, Preferences>>({})
  const [editing, setEditing] = useState<number | null>(null)
  const [pseudo, setPseudo] = useState('')
  const [phone, setPhone] = useState('')

  const loadPrefs = useCallback(() => api.allPreferences(ev.id).then(setPrefs).catch(() => undefined), [ev.id])
  useEffect(() => { if (open) loadPrefs() }, [open, loadPrefs])

  const postName = (id: number) => ev.posts.find((p) => p.id === id)?.name ?? '?'
  const sorted = [...volunteers].sort((a, b) => a.pseudo.localeCompare(b.pseudo))
  const filled = sorted.filter((u) => prefs[String(u.id)] && (prefs[String(u.id)].post_ids.length > 0 || prefs[String(u.id)].unavailabilities.length > 0)).length

  return (
    <section className="card">
      <div className="row between">
        <h3>Préférences des bénévoles</h3>
        <button className="btn small" onClick={() => setOpen(!open)}>{open ? 'Fermer' : 'Voir / modifier'}</button>
      </div>
      <p className="muted small">
        Saisis à leur place les postes et indisponibilités de ceux qui n’utilisent pas l’application.
        Un bénévole sans poste coché peut tenir tous les postes, sauf ceux « sur sélection ».
      </p>
      {open && (
        <>
          <p className="muted small">{filled}/{sorted.length} bénévole{sorted.length > 1 ? 's' : ''} avec des préférences saisies.</p>
          <ul className="list">
            {sorted.map((u) => {
              const pr = prefs[String(u.id)]
              const noLogin = u.email.endsWith('@sans-compte.invalid')
              return (
                <li key={u.id} className="card">
                  <div className="row between wrap">
                    <div>
                      <strong>{u.pseudo}</strong>{noLogin && <span className="badge">sans compte</span>}
                      <div className="muted small">
                        {pr && pr.post_ids.length > 0 ? `Postes : ${pr.post_ids.map(postName).join(', ')}` : 'Tous les postes'}
                        {pr && pr.unavailabilities.length > 0 && ` · ${pr.unavailabilities.length} indisponibilité${pr.unavailabilities.length > 1 ? 's' : ''}`}
                      </div>
                    </div>
                    <button className="btn small" onClick={() => setEditing(editing === u.id ? null : u.id)}>{editing === u.id ? 'Fermer' : 'Modifier'}</button>
                  </div>
                  {editing === u.id && <PreferencesForm ev={ev} forUser={u} onSaved={loadPrefs} />}
                </li>
              )
            })}
          </ul>
          <form className="row wrap" onSubmit={(e) => {
            e.preventDefault()
            run(async () => { await api.createVolunteer(pseudo.trim(), phone.trim()); setPseudo(''); setPhone(''); reloadUsers() },
              'Bénévole ajouté (sans compte de connexion).')
          }}>
            <input required placeholder="Nouveau bénévole sans compte (pseudo)" value={pseudo} onChange={(e) => setPseudo(e.target.value)} />
            <input placeholder="Téléphone (facultatif)" value={phone} onChange={(e) => setPhone(e.target.value)} />
            <button className="btn">+ Ajouter</button>
          </form>
        </>
      )}
    </section>
  )
}

/** Génération automatique du planning à partir des préférences des bénévoles. */
function AutoPlan({ ev, run }: { ev: EventDetail; run: (fn: () => Promise<unknown>, ok?: string) => Promise<void> }) {
  const [replace, setReplace] = useState(false)
  const [busy, setBusy] = useState(false)
  const [report, setReport] = useState<GenerateReport | null>(null)
  const configured = ev.posts.filter((p) => p.staff > 0).length
  const [showSettings, setShowSettings] = useState(configured === 0)

  async function go() {
    if (replace && !confirm(configured > 0
      ? 'Effacer toutes les inscriptions actuelles de cette soirée et recréer les créneaux des postes réglés ci-dessus ?'
      : 'Effacer toutes les inscriptions actuelles de cette soirée avant de générer ?')) return
    setBusy(true)
    setReport(null)
    await run(async () => { setReport(await api.generate(ev.id, replace)) })
    setBusy(false)
  }

  const shiftLabel = (id: number) => {
    for (const p of ev.posts) {
      const s = p.shifts.find((x) => x.id === id)
      if (s) return `${p.name} · ${fmtDateTime(s.start_time)} – ${fmtTime(s.end_time)}`
    }
    return `Créneau ${id}`
  }

  return (
    <section className="card">
      <h3>Générer le planning automatiquement</h3>
      <p className="muted small">
        Crée d’abord les créneaux de chaque poste réglé ci-dessous (plage à couvrir, nombre de personnes, durée max avant de changer de personne),
        puis les remplit avec les bénévoles actifs en respectant leurs indisponibilités et leurs postes (les postes « sur sélection » ne vont qu’à ceux qui les ont cochés),
        sans chevauchement, en répartissant les heures équitablement. Tu peux ensuite tout modifier à la main.
      </p>
      <div className="row between wrap">
        <strong className="small">Réglages des postes <span className="muted">({configured}/{ev.posts.length} réglé{configured > 1 ? 's' : ''})</span></strong>
        <button className="btn small" onClick={() => setShowSettings(!showSettings)}>{showSettings ? 'Masquer' : 'Régler les postes'}</button>
      </div>
      {showSettings && (
        <>
          <p className="muted small">
            Un poste à 0 personne n’est pas généré (seuls ses créneaux déjà créés à la main sont remplis).
            Une même personne n’enchaîne pas deux créneaux d’un poste qui a une durée max.
          </p>
          {ev.posts.map((p) => <PostAutoRow key={p.id} ev={ev} post={p} run={run} />)}
        </>
      )}
      <label className="check">
        <input type="checkbox" checked={replace} onChange={(e) => setReplace(e.target.checked)} />
        Repartir de zéro (efface les inscriptions et recrée les créneaux des postes réglés)
      </label>
      <p className="muted small">Sinon, les créneaux et inscriptions existants sont conservés : seuls les trous de la plage à couvrir et les places libres sont complétés.</p>
      <button className="btn primary" disabled={busy} onClick={go}>{busy ? 'Génération…' : '⚡ Générer le planning'}</button>
      {report && report.total_shifts === 0 && (
        <p className="alert info">
          Aucun créneau à planifier : règle au moins un poste ci-dessus (nombre de personnes ≥ 1), ou crée des créneaux à la main, puis relance.
        </p>
      )}
      {report && report.total_shifts > 0 && (
        <div className="alert ok">
          {report.created_shifts > 0 && <><strong>{report.created_shifts}</strong> créneau{report.created_shifts > 1 ? 'x' : ''} créé{report.created_shifts > 1 ? 's' : ''}, </>}
          <strong>{report.assigned}</strong> inscription{report.assigned > 1 ? 's' : ''} créée{report.assigned > 1 ? 's' : ''} pour {report.volunteers} bénévole{report.volunteers > 1 ? 's' : ''}
          {' '}({report.with_preferences} ayant saisi leurs préférences).
          {report.unfilled_shifts === 0
            ? (report.assigned === 0 && report.created_shifts === 0 ? ' Rien à ajouter : tous les créneaux sont déjà complets.' : ' Tous les créneaux sont complets 🎉')
            : ` ${report.unfilled_shifts} créneau${report.unfilled_shifts > 1 ? 'x' : ''} incomplet${report.unfilled_shifts > 1 ? 's' : ''} (${report.missing_seats} place${report.missing_seats > 1 ? 's' : ''} manquante${report.missing_seats > 1 ? 's' : ''}) :`}
          {report.gaps.length > 0 && (
            <ul>
              {report.gaps.map((g) => <li key={g.shift_id}>{shiftLabel(g.shift_id)} — il manque {g.missing}</li>)}
            </ul>
          )}
        </div>
      )}
    </section>
  )
}

const MAX_LENGTHS: [number, string][] = [
  [0, 'Sans limite'], [30, '30 min'], [60, '1 h'], [90, '1 h 30'], [120, '2 h'], [180, '3 h'], [240, '4 h'],
]

/** Réglages de génération d'un poste : plage à couvrir, personnes en même temps, durée max d'un créneau. */
function PostAutoRow({ ev, post, run }: {
  ev: EventDetail
  post: PostView
  run: (fn: () => Promise<unknown>, ok?: string) => Promise<void>
}) {
  const initial = () => ({
    staff: post.staff,
    max: post.max_shift_minutes,
    start: isoToLocal(post.cover_start || ev.date_start),
    end: isoToLocal(post.cover_end || ev.date_end),
  })
  const [f, setF] = useState(initial)
  const [saved, setSaved] = useState(initial)
  const dirty = JSON.stringify(f) !== JSON.stringify(saved)
  const set = (c: Partial<typeof f>) => setF({ ...f, ...c })

  const save = () => run(async () => {
    const s = localToISO(f.start)
    const e = localToISO(f.end)
    // plage identique à la soirée : on n'enregistre rien (elle suivra la soirée si elle change)
    const whole = s === new Date(ev.date_start).toISOString() && e === new Date(ev.date_end).toISOString()
    await api.updatePost(post.id, postBody(post, {
      staff: f.staff, max_shift_minutes: f.max, cover_start: whole ? '' : s, cover_end: whole ? '' : e,
    }))
    setSaved(f)
  }, `Réglages de « ${post.name} » enregistrés.`)

  // La durée max n'est pas dans la liste (valeur saisie ailleurs) : on l'affiche quand même.
  const lengths = MAX_LENGTHS.some(([m]) => m === f.max) ? MAX_LENGTHS : [...MAX_LENGTHS, [f.max, `${f.max} min`] as [number, string]]

  return (
    <div className="card">
      <div className="row between wrap">
        <strong>{post.name}</strong>
        {post.staff > 0 && !dirty && <span className="badge green">généré</span>}
      </div>
      <div className="row wrap">
        <label className="inline short">Personnes en même temps
          <input type="number" min={0} max={50} value={f.staff} onChange={(e) => set({ staff: Math.max(0, Number(e.target.value) || 0) })} />
        </label>
        <label className="inline short">Durée max d’un créneau
          <select value={f.max} onChange={(e) => set({ max: Number(e.target.value) })}>
            {lengths.map(([m, l]) => <option key={m} value={m}>{l}</option>)}
          </select>
        </label>
      </div>
      <div className="row wrap">
        <label className="inline">Plage à couvrir : de
          <input type="datetime-local" value={f.start} onChange={(e) => set({ start: e.target.value })} />
        </label>
        <label className="inline">à
          <input type="datetime-local" value={f.end} onChange={(e) => set({ end: e.target.value })} />
        </label>
      </div>
      <div className="row wrap">
        <button className="btn small primary" disabled={!dirty || !f.start || !f.end || f.end <= f.start} onClick={save}>Enregistrer</button>
        {f.end <= f.start && <span className="muted small">La fin doit être après le début.</span>}
      </div>
    </div>
  )
}

function ShiftForm({ defaultSlot: ds, initial, submitLabel = '+ Créneau', onCancel, onAdd }: {
  defaultSlot?: Slot
  initial?: { start_time: string; end_time: string; max_volunteers: number }
  submitLabel?: string
  onCancel?: () => void
  onAdd: (s: { start_time: string; end_time: string; max_volunteers: number }) => void
}) {
  const [slot, setSlot] = useState<Slot>(initial ? slotFromISO(initial.start_time, initial.end_time) : ds!)
  const [max, setMax] = useState(initial?.max_volunteers ?? 2)
  return (
    <form className="form" onSubmit={(e) => { e.preventDefault(); onAdd({ ...slotToISO(slot), max_volunteers: max }) }}>
      <SlotPicker value={slot} onChange={setSlot} />
      <div className="row wrap">
        <label className="inline short">Places<input required type="number" min={1} value={max} onChange={(e) => setMax(Number(e.target.value))} /></label>
        <button className="btn">{submitLabel}</button>
        {onCancel && <button type="button" className="btn ghost" onClick={onCancel}>Annuler</button>}
      </div>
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
            <div><strong>{u.pseudo}</strong>{u.id === me?.id && <span className="badge">moi</span>}<div className="muted small">{u.email.endsWith('@sans-compte.invalid') ? 'Sans compte de connexion' : u.email}</div></div>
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
