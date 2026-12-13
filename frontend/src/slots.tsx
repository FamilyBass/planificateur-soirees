import { isoToLocal } from './api'

/* ----- Saisie de créneau : date + heures séparées, durées rapides ----- */

export interface Slot { date: string; start: string; end: string }

export const pad = (n: number) => String(n).padStart(2, '0')
export const addMinutes = (hhmm: string, min: number) => {
  const [h, m] = hhmm.split(':').map(Number)
  const t = (((h * 60 + m + min) % 1440) + 1440) % 1440
  return `${pad(Math.floor(t / 60))}:${pad(t % 60)}`
}
export const minutesOf = (hhmm: string) => { const [h, m] = hhmm.split(':').map(Number); return h * 60 + m }

/** Slot (heure locale) -> ISO UTC ; si la fin <= début, elle tombe le lendemain. */
export function slotToISO(s: Slot) {
  const st = new Date(`${s.date}T${s.start}`)
  const en = new Date(`${s.date}T${s.end}`)
  if (en <= st) en.setDate(en.getDate() + 1)
  return { start_time: st.toISOString(), end_time: en.toISOString() }
}
export function slotFromISO(start: string, end: string): Slot {
  const a = isoToLocal(start)
  return { date: a.slice(0, 10), start: a.slice(11, 16), end: isoToLocal(end).slice(11, 16) }
}
export function defaultSlot(eventStart: string): Slot {
  const s = slotFromISO(eventStart, eventStart)
  return { ...s, end: addMinutes(s.start, 60) }
}

const DURATIONS: [string, number][] = [['30 min', 30], ['1 h', 60], ['2 h', 120], ['3 h', 180]]

export function SlotPicker({ value, onChange }: { value: Slot; onChange: (s: Slot) => void }) {
  const dur = (minutesOf(value.end) - minutesOf(value.start) + 1440) % 1440 || 1440
  return (
    <div className="slot-picker">
      <div className="row wrap">
        <label className="inline">Jour<input required type="date" value={value.date} onChange={(e) => onChange({ ...value, date: e.target.value })} /></label>
        <label className="inline short">De<input required type="time" step={300} value={value.start} onChange={(e) => onChange({ ...value, start: e.target.value })} /></label>
        <label className="inline short">À<input required type="time" step={300} value={value.end} onChange={(e) => onChange({ ...value, end: e.target.value })} /></label>
      </div>
      <div className="row wrap">
        <span className="muted small">Durée :</span>
        {DURATIONS.map(([label, m]) => (
          <button key={m} type="button" className={'btn small' + (dur === m ? ' primary' : ' ghost')} onClick={() => onChange({ ...value, end: addMinutes(value.start, m) })}>{label}</button>
        ))}
        {minutesOf(value.end) <= minutesOf(value.start) && <span className="muted small">(finit le lendemain)</span>}
      </div>
    </div>
  )
}

