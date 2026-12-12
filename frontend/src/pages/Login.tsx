import { useState, type FormEvent } from 'react'
import { api } from '../api'
import { useAuth } from '../auth'

export default function Login() {
  const { login } = useAuth()
  const [mode, setMode] = useState<'login' | 'register'>('login')
  const [f, setF] = useState({ pseudo: '', email: '', phone: '', password: '' })
  const [error, setError] = useState('')
  const [info, setInfo] = useState('')
  const [busy, setBusy] = useState(false)

  const set = (k: keyof typeof f) => (e: React.ChangeEvent<HTMLInputElement>) => setF({ ...f, [k]: e.target.value })

  async function submit(e: FormEvent) {
    e.preventDefault()
    setError('')
    setInfo('')
    setBusy(true)
    try {
      if (mode === 'login') {
        await login(f.email, f.password)
      } else {
        await api.register(f)
        setInfo('Demande envoyée ! Un organisateur doit valider ton compte avant que tu puisses te connecter.')
        setMode('login')
        setF({ ...f, password: '' })
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Erreur')
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="login">
      <img src="/logo-family-bass.jpeg" alt="Family Bass" className="login-logo" />
      <h1>Family Planning</h1>
      <p className="muted">Planning des bénévoles du soundsystem</p>
      <form onSubmit={submit} className="card form">
        {mode === 'register' && (
          <>
            <label>Pseudo<input required value={f.pseudo} onChange={set('pseudo')} autoComplete="nickname" /></label>
            <label>Téléphone (optionnel)<input type="tel" value={f.phone} onChange={set('phone')} autoComplete="tel" /></label>
          </>
        )}
        <label>Email<input required type="email" value={f.email} onChange={set('email')} autoComplete="email" /></label>
        <label>Mot de passe<input required type="password" minLength={mode === 'register' ? 8 : undefined} value={f.password} onChange={set('password')} autoComplete={mode === 'login' ? 'current-password' : 'new-password'} /></label>
        {error && <p className="alert error" role="alert">{error}</p>}
        {info && <p className="alert ok">{info}</p>}
        <button className="btn primary" disabled={busy}>{mode === 'login' ? 'Se connecter' : 'Demander un compte'}</button>
        <button type="button" className="btn ghost" onClick={() => { setMode(mode === 'login' ? 'register' : 'login'); setError(''); setInfo('') }}>
          {mode === 'login' ? 'Pas de compte ? Faire une demande' : 'J’ai déjà un compte'}
        </button>
      </form>
    </div>
  )
}
