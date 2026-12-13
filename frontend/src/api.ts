export type Role = 'viewer' | 'volunteer' | 'admin'

export interface User {
  id: number
  pseudo: string
  email: string
  phone: string
  role: Role
  status: 'pending' | 'active'
  created_at: string
}

export interface EventItem {
  id: number
  title: string
  date_start: string
  date_end: string
  location: string
  description: string
  is_published: boolean
}

export interface Volunteer {
  user_id: number
  pseudo: string
}

export interface ShiftView {
  id: number
  post_id: number
  start_time: string
  end_time: string
  max_volunteers: number
  volunteers: Volunteer[]
}

export interface PostView {
  id: number
  event_id: number
  name: string
  description: string
  restricted: boolean
  /** Réglages de génération automatique. */
  staff: number
  max_shift_minutes: number
  cover_start: string
  cover_end: string
  shifts: ShiftView[]
}

export interface EventDetail extends EventItem {
  posts: PostView[]
}

export interface MyAssignment {
  assignment_id: number
  shift_id: number
  start_time: string
  end_time: string
  post_name: string
  event_id: number
  event_title: string
  location: string
}

export interface TimeRange {
  start_time: string
  end_time: string
}

export interface Preferences {
  post_ids: number[]
  unavailabilities: TimeRange[]
}

export interface GenerateReport {
  created_shifts: number
  total_shifts: number
  assigned: number
  volunteers: number
  with_preferences: number
  unfilled_shifts: number
  missing_seats: number
  gaps: { shift_id: number; missing: number }[]
}

export interface PostBody {
  name: string
  description: string
  restricted: boolean
  staff: number
  max_shift_minutes: number
  cover_start: string
  cover_end: string
}

/** Corps complet d'une mise à jour de poste, avec d'éventuelles modifications. */
export const postBody = (p: PostView, changes: Partial<PostBody> = {}): PostBody => ({
  name: p.name, description: p.description, restricted: p.restricted,
  staff: p.staff, max_shift_minutes: p.max_shift_minutes, cover_start: p.cover_start, cover_end: p.cover_end,
  ...changes,
})

export class ApiError extends Error {
  status: number
  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch('/api' + path, {
    method,
    credentials: 'same-origin',
    headers: body !== undefined ? { 'Content-Type': 'application/json' } : undefined,
    body: body !== undefined ? JSON.stringify(body) : undefined,
  })
  if (res.status === 204) return undefined as T
  const data = await res.json().catch(() => ({}))
  if (!res.ok) throw new ApiError(res.status, data.error ?? 'Erreur inattendue')
  return data as T
}

export const api = {
  me: () => request<User>('GET', '/auth/me'),
  login: (email: string, password: string) => request<User>('POST', '/auth/login', { email, password }),
  logout: () => request<void>('POST', '/auth/logout'),
  register: (d: { pseudo: string; email: string; phone: string; password: string }) =>
    request<{ status: string }>('POST', '/auth/register', d),

  events: () => request<EventItem[]>('GET', '/events'),
  event: (id: number) => request<EventDetail>('GET', `/events/${id}`),
  preferences: (eventId: number) => request<Preferences>('GET', `/events/${eventId}/preferences`),
  savePreferences: (eventId: number, p: Preferences) => request<Preferences>('PUT', `/events/${eventId}/preferences`, p),
  userPreferences: (eventId: number, userId: number) =>
    request<Preferences>('GET', `/admin/events/${eventId}/preferences/${userId}`),
  saveUserPreferences: (eventId: number, userId: number, p: Preferences) =>
    request<Preferences>('PUT', `/admin/events/${eventId}/preferences/${userId}`, p),
  allPreferences: (eventId: number) => request<Record<string, Preferences>>('GET', `/admin/events/${eventId}/preferences`),
  createVolunteer: (pseudo: string, phone: string) => request<User>('POST', '/admin/users', { pseudo, phone }),
  generate: (eventId: number, replace: boolean) => request<GenerateReport>('POST', `/events/${eventId}/generate`, { replace }),
  myAssignments: () => request<MyAssignment[]>('GET', '/me/assignments'),
  signup: (shiftId: number) => request<unknown>('POST', `/shifts/${shiftId}/signup`),
  unsignup: (shiftId: number) => request<void>('DELETE', `/shifts/${shiftId}/signup`),

  createEvent: (e: Omit<EventItem, 'id'>) => request<EventItem>('POST', '/events', e),
  updateEvent: (id: number, e: Omit<EventItem, 'id'>) => request<EventItem>('PUT', `/events/${id}`, e),
  deleteEvent: (id: number) => request<void>('DELETE', `/events/${id}`),
  createPost: (eventId: number, p: { name: string; description: string; restricted?: boolean }) =>
    request<unknown>('POST', `/events/${eventId}/posts`, p),
  /** Remplace tous les champs du poste : toujours renvoyer l'objet complet (voir postBody). */
  updatePost: (id: number, p: PostBody) => request<unknown>('PUT', `/posts/${id}`, p),
  deletePost: (id: number) => request<void>('DELETE', `/posts/${id}`),
  createShift: (postId: number, s: { start_time: string; end_time: string; max_volunteers: number }) =>
    request<unknown>('POST', `/posts/${postId}/shifts`, s),
  updateShift: (id: number, s: { start_time: string; end_time: string; max_volunteers: number }) =>
    request<unknown>('PUT', `/shifts/${id}`, s),
  deleteShift: (id: number) => request<void>('DELETE', `/shifts/${id}`),
  adminAssign: (shiftId: number, userId: number) =>
    request<unknown>('POST', `/shifts/${shiftId}/assignments`, { user_id: userId }),
  adminUnassign: (shiftId: number, userId: number) =>
    request<void>('DELETE', `/shifts/${shiftId}/assignments/${userId}`),

  users: (status?: string) => request<User[]>('GET', '/admin/users' + (status ? `?status=${status}` : '')),
  approve: (id: number, role: Role) => request<unknown>('POST', `/admin/users/${id}/approve`, { role }),
  reject: (id: number) => request<void>('POST', `/admin/users/${id}/reject`),
  setRole: (id: number, role: Role) => request<void>('PUT', `/admin/users/${id}/role`, { role }),
  deleteUser: (id: number) => request<void>('DELETE', `/admin/users/${id}`),
  purge: (roles: Role[]) => request<{ deleted: number }>('POST', '/admin/users/purge', { roles }),
}

const dtf = new Intl.DateTimeFormat('fr-FR', { weekday: 'short', day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' })
const tf = new Intl.DateTimeFormat('fr-FR', { hour: '2-digit', minute: '2-digit' })
export const fmtDateTime = (s: string) => dtf.format(new Date(s))
export const fmtTime = (s: string) => tf.format(new Date(s))
export const fmtRange = (a: string, b: string) => `${fmtTime(a)} – ${fmtTime(b)}`

/** Valeur d'un <input type="datetime-local"> -> ISO UTC. */
export const localToISO = (v: string) => new Date(v).toISOString()
/** ISO UTC -> valeur d'un <input type="datetime-local"> en heure locale. */
export const isoToLocal = (s: string) => {
  const d = new Date(s)
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`
}
