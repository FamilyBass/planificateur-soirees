import { useState } from 'react'
import { api, fmtDateTime, fmtRange, type EventDetail, type PostView, type ShiftView, type User } from '../api'
import { SlotPicker, slotFromISO, slotToISO, type Slot } from '../slots'

const COLORS = ['#e11d2e', '#2563eb', '#16a34a', '#d97706', '#9333ea', '#0891b2', '#db2777', '#65a30d']
const HOUR_PX = 56
const SNAP_MIN = 30
const HOUR = 3600_000

type Sheet = { kind: 'new'; post: PostView; slot: Slot } | { kind: 'shift'; shiftId: number }

const hourLabel = (t: number) => new Date(t).toLocaleTimeString('fr-FR', { hour: '2-digit', minute: '2-digit' }).replace(':00', 'h').replace(':', 'h')
const dayLabel = (t: number) => new Date(t).toLocaleDateString('fr-FR', { weekday: 'short', day: 'numeric' })

/** Calendrier façon Teams : une colonne par poste, l'axe vertical est le temps. */
export default function CalendarView({ ev, users, run }: {
  ev: EventDetail
  users: User[]
  run: (fn: () => Promise<unknown>, ok?: string) => Promise<void>
}) {
  const [sheet, setSheet] = useState<Sheet | null>(null)
  const all = ev.posts.flatMap((p) => p.shifts)
  const times = [new Date(ev.date_start).getTime(), ...all.map((s) => new Date(s.start_time).getTime())]
  const ends = [new Date(ev.date_end).getTime(), ...all.map((s) => new Date(s.end_time).getTime())]
  const t0 = Math.floor(Math.min(...times) / HOUR) * HOUR
  const t1 = Math.max(Math.ceil(Math.max(...ends) / HOUR) * HOUR, t0 + 3 * HOUR)
  const hours = Math.min(Math.round((t1 - t0) / HOUR), 96)
  const height = hours * HOUR_PX
  const yOf = (t: number) => ((t - t0) / HOUR) * HOUR_PX

  const onColClick = (e: React.MouseEvent<HTMLDivElement>, post: PostView) => {
    if (e.target !== e.currentTarget) return
    const y = e.clientY - e.currentTarget.getBoundingClientRect().top
    const minutes = Math.floor(((y / HOUR_PX) * 60) / SNAP_MIN) * SNAP_MIN
    const start = new Date(t0 + minutes * 60_000)
    const end = new Date(start.getTime() + HOUR)
    setSheet({ kind: 'new', post, slot: slotFromISO(start.toISOString(), end.toISOString()) })
  }

  /** Répartit les créneaux qui se chevauchent côte à côte. */
  const layout = (shifts: ShiftView[]) => {
    const sorted = [...shifts].sort((a, b) => a.start_time.localeCompare(b.start_time))
    const laneEnds: number[] = []
    const out = sorted.map((s) => {
      const st = new Date(s.start_time).getTime()
      let lane = laneEnds.findIndex((e) => e <= st)
      if (lane < 0) lane = laneEnds.length
      laneEnds[lane] = new Date(s.end_time).getTime()
      return { s, lane }
    })
    return { out, lanes: Math.max(1, laneEnds.length) }
  }

  const ticks = Array.from({ length: hours }, (_, i) => t0 + i * HOUR)
  const current = sheet?.kind === 'shift'
    ? ev.posts.flatMap((p) => p.shifts.map((s) => ({ s, p }))).find((x) => x.s.id === sheet.shiftId)
    : undefined

  return (
    <>
      <p className="muted small">Touche un emplacement vide d’une colonne pour créer un créneau, ou un créneau pour le gérer.</p>
      <div className="cal">
        <div className="cal-head">
          <div className="cal-corner" />
          {ev.posts.map((p, i) => (
            <div key={p.id} className="cal-colhead"><span className="dot" style={{ background: COLORS[i % COLORS.length] }} /> {p.name}</div>
          ))}
        </div>
        <div className="cal-body" style={{ height }}>
          <div className="cal-times">
            {ticks.map((t) => (
              <div key={t} className="cal-time" style={{ top: yOf(t) }}>
                {(t === t0 || new Date(t).getHours() === 0) && <b>{dayLabel(t)}</b>}
                {hourLabel(t)}
              </div>
            ))}
          </div>
          {ev.posts.map((p, i) => {
            const { out, lanes } = layout(p.shifts)
            return (
              <div key={p.id} className="cal-col" style={{ height }} onClick={(e) => onColClick(e, p)}>
                {out.map(({ s, lane }) => {
                  const top = yOf(new Date(s.start_time).getTime())
                  const h = Math.max(yOf(new Date(s.end_time).getTime()) - top, 22)
                  const full = s.volunteers.length >= s.max_volunteers
                  return (
                    <button key={s.id} className={'cal-block' + (full ? ' full' : '')}
                      style={{ top, height: h - 2, left: `${(lane / lanes) * 100}%`, width: `calc(${100 / lanes}% - 3px)`, background: COLORS[i % COLORS.length] }}
                      onClick={() => setSheet({ kind: 'shift', shiftId: s.id })}>
                      <strong>{fmtRange(s.start_time, s.end_time)} · {s.volunteers.length}/{s.max_volunteers}</strong>
                      <span>{s.volunteers.map((v) => v.pseudo).join(', ') || 'libre'}</span>
                    </button>
                  )
                })}
              </div>
            )
          })}
        </div>
      </div>

      {sheet?.kind === 'new' && (
        <NewShiftSheet key={`${sheet.post.id}-${sheet.slot.date}-${sheet.slot.start}`} post={sheet.post} posts={ev.posts} slot={sheet.slot} users={users}
          onClose={() => setSheet(null)} run={run} />
      )}
      {sheet?.kind === 'shift' && current && (
        <ShiftSheet shift={current.s} post={current.p} users={users} onClose={() => setSheet(null)} run={run} />
      )}
    </>
  )
}

function Sheet({ title, onClose, children }: { title: string; onClose: () => void; children: React.ReactNode }) {
  return (
    <div className="sheet-backdrop" onClick={onClose}>
      <div className="sheet" role="dialog" aria-label={title} onClick={(e) => e.stopPropagation()}>
        <div className="row between">
          <h3>{title}</h3>
          <button className="btn ghost small" onClick={onClose} aria-label="Fermer">✕</button>
        </div>
        {children}
      </div>
    </div>
  )
}

function NewShiftSheet({ post, posts, slot: initial, users, onClose, run }: {
  post: PostView; posts: PostView[]; slot: Slot; users: User[]
  onClose: () => void
  run: (fn: () => Promise<unknown>, ok?: string) => Promise<void>
}) {
  const [postId, setPostId] = useState(post.id)
  const [slot, setSlot] = useState(initial)
  const [places, setPlaces] = useState(1)
  const [picked, setPicked] = useState<User[]>([])
  const free = users.filter((u) => !picked.some((x) => x.id === u.id))

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    await run(async () => {
      const sh = (await api.createShift(postId, { ...slotToISO(slot), max_volunteers: Math.max(places, picked.length, 1) })) as { id: number }
      try {
        for (const u of picked) await api.adminAssign(sh.id, u.id)
      } catch (err) {
        await api.deleteShift(sh.id).catch(() => undefined)
        throw err
      }
      onClose()
    }, 'Créneau créé')
  }

  return (
    <Sheet title="Nouveau créneau" onClose={onClose}>
      <form className="form" onSubmit={submit}>
        <label>Poste
          <select value={postId} onChange={(e) => setPostId(Number(e.target.value))}>
            {posts.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
          </select>
        </label>
        <SlotPicker value={slot} onChange={setSlot} />
        <label className="inline short">Places<input type="number" min={1} value={places} onChange={(e) => setPlaces(Number(e.target.value))} /></label>
        <div>
          <div className="muted small">Bénévoles (optionnel)</div>
          <div className="chips">
            {picked.map((u) => (
              <span key={u.id} className="chip">{u.pseudo}
                <button type="button" aria-label={`Retirer ${u.pseudo}`} onClick={() => setPicked(picked.filter((x) => x.id !== u.id))}>×</button>
              </span>
            ))}
          </div>
          <select value="" onChange={(e) => { const u = users.find((x) => x.id === Number(e.target.value)); if (u) setPicked([...picked, u]) }}>
            <option value="">+ Ajouter un bénévole…</option>
            {free.map((u) => <option key={u.id} value={u.id}>{u.pseudo}</option>)}
          </select>
        </div>
        <button className="btn primary">Créer le créneau</button>
      </form>
    </Sheet>
  )
}

function ShiftSheet({ shift, post, users, onClose, run }: {
  shift: ShiftView; post: PostView; users: User[]
  onClose: () => void
  run: (fn: () => Promise<unknown>, ok?: string) => Promise<void>
}) {
  const [slot, setSlot] = useState(slotFromISO(shift.start_time, shift.end_time))
  const [max, setMax] = useState(shift.max_volunteers)
  const free = users.filter((u) => !shift.volunteers.some((v) => v.user_id === u.id))

  return (
    <Sheet title={`${post.name} · ${fmtDateTime(shift.start_time)}`} onClose={onClose}>
      <div className="chips">
        {shift.volunteers.length === 0 && <span className="muted small">Aucun bénévole.</span>}
        {shift.volunteers.map((v) => (
          <span key={v.user_id} className="chip">{v.pseudo}
            <button aria-label={`Retirer ${v.pseudo}`} onClick={() => run(() => api.adminUnassign(shift.id, v.user_id))}>×</button>
          </span>
        ))}
      </div>
      <select value="" onChange={(e) => {
        const uid = Number(e.target.value)
        if (!uid) return
        run(async () => {
          if (shift.volunteers.length >= shift.max_volunteers)
            await api.updateShift(shift.id, { ...slotToISO(slot), max_volunteers: shift.max_volunteers + 1 })
          await api.adminAssign(shift.id, uid)
        })
      }}>
        <option value="">+ Affecter un bénévole…</option>
        {free.map((u) => <option key={u.id} value={u.id}>{u.pseudo}</option>)}
      </select>

      <form className="form" onSubmit={(e) => { e.preventDefault(); run(async () => { await api.updateShift(shift.id, { ...slotToISO(slot), max_volunteers: max }) }, 'Créneau modifié') }}>
        <SlotPicker value={slot} onChange={setSlot} />
        <div className="row wrap">
          <label className="inline short">Places<input type="number" min={Math.max(1, shift.volunteers.length)} value={max} onChange={(e) => setMax(Number(e.target.value))} /></label>
          <button className="btn">Enregistrer</button>
          <button type="button" className="btn danger" onClick={() => confirm('Supprimer ce créneau ?') && run(() => api.deleteShift(shift.id)).then(onClose)}>Supprimer</button>
        </div>
      </form>
    </Sheet>
  )
}
