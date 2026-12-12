import { NavLink, Navigate, Route, Routes } from 'react-router-dom'
import { useAuth } from './auth'
import Login from './pages/Login'
import Events from './pages/Events'
import EventPage from './pages/EventPage'
import MyPlanning from './pages/MyPlanning'
import Admin from './pages/Admin'

const LOGO = '/logo-family-bass.jpeg'

export default function App() {
  const { user, loading, logout } = useAuth()

  if (loading) return <div className="center muted">Chargement…</div>
  if (!user) return <Login />

  return (
    <>
      <header className="header">
        <img src={LOGO} alt="Family Bass" className="header-logo" />
        <nav className="nav">
          <NavLink to="/" end>Soirées</NavLink>
          {user.role !== 'viewer' && <NavLink to="/mon-planning">Mon planning</NavLink>}
          {user.role === 'admin' && <NavLink to="/admin">Admin</NavLink>}
        </nav>
        <div className="header-user">
          <span className="muted small">{user.pseudo} · {user.role}</span>
          <button className="btn ghost small" onClick={logout}>Quitter</button>
        </div>
      </header>
      <main className="container">
        <Routes>
          <Route path="/" element={<Events />} />
          <Route path="/soirees/:id" element={<EventPage />} />
          <Route path="/mon-planning" element={user.role === 'viewer' ? <Navigate to="/" /> : <MyPlanning />} />
          <Route path="/admin" element={user.role === 'admin' ? <Admin /> : <Navigate to="/" />} />
          <Route path="*" element={<Navigate to="/" />} />
        </Routes>
      </main>
    </>
  )
}
