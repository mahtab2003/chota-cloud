import { useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { Flame } from 'lucide-react'
import { api, setToken } from '../api'
import { useApp } from '../app/AppContext'
import { Field } from '../app/ui'

/** Login + register (redesign): separate routes, one shared form.
 * The session token lands in localStorage via api.setToken, then the
 * AppProvider refresh restores the account and the route guard lets
 * the user in. */
function AuthForm({ mode }: { mode: 'login' | 'register' }) {
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  const { refresh } = useApp()
  const navigate = useNavigate()

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setErr('')
    try {
      const r = mode === 'register' ? await api.register(username, password) : await api.login(username, password)
      setToken(r.token)
      await refresh()
      navigate('/', { replace: true })
    } catch (ex) {
      setErr(ex instanceof Error ? ex.message : 'failed')
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="auth-wrap">
      <form className="auth-card" onSubmit={submit}>
        {/* ChotaCloud design system: one restrained ASCII-flame
            motif, auth screen only (DESIGN5-REPORT.md). Static —
            no animation, so reduced-motion needs nothing here. */}
        <pre className="ascii-flame" aria-hidden="true">{'    )\n   ((\n  (  )\n ( \\/ )\n  \\__/'}</pre>
        <span className="brand">
          <span className="brand-mark">
            <Flame size={17} aria-hidden="true" />
          </span>
          <span style={{ color: 'var(--text)' }}>ChotaCloud</span>
        </span>
        <h1>{mode === 'register' ? 'Create your account' : 'Welcome back'}</h1>
        <p className="lede">
          One account, one pool, every workload. New accounts start with 1 core CPU · 1 GB RAM · 10 GB disk.
        </p>
        <Field label="Username">
          <input
            className="input"
            value={username}
            onChange={(e) => setUsername(e.target.value)}
            autoComplete="username"
            required
          />
        </Field>
        <Field label="Password">
          <input
            className="input"
            type="password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            autoComplete={mode === 'register' ? 'new-password' : 'current-password'}
            required
          />
        </Field>
        {err && (
          <div className="error" role="alert" style={{ marginBottom: 12 }}>
            {err}
          </div>
        )}
        <button type="submit" className="btn btn-primary btn-block" disabled={busy}>
          {busy ? 'Please wait…' : mode === 'register' ? 'Create account' : 'Log in'}
        </button>
        <p className="auth-alt">
          {mode === 'register' ? (
            <>
              Already have an account? <Link to="/login">Log in</Link>
            </>
          ) : (
            <>
              New here? <Link to="/register">Create an account</Link>
            </>
          )}
        </p>
        <div className="footer-links" style={{ justifyContent: 'center', marginTop: 16 }}>
          <Link to="/status">Service status</Link>
          <Link to="/terms">Terms</Link>
          <Link to="/privacy">Privacy</Link>
          <Link to="/aup">Acceptable use</Link>
        </div>
      </form>
    </div>
  )
}

export function LoginPage() {
  return <AuthForm mode="login" />
}

export function RegisterPage() {
  return <AuthForm mode="register" />
}
