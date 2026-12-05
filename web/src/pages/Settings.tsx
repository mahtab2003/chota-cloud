import { Link } from 'react-router-dom'
import { Cog, Monitor, Moon, Sun } from 'lucide-react'
import { useApp } from '../app/AppContext'
import { PageHeader } from '../app/ui'
import { useThemeMode, type ThemeMode } from '../app/theme'

/** Settings (Design4): the user's own page — profile facts from
 * the account record, the APPEARANCE control (the theme lives
 * here now, not in the app chrome), and preferences. The only
 * preference today is the theme itself; it persists in this
 * browser (localStorage `scp_theme`) and the page says so —
 * nothing here pretends to be server-side state. */
const THEME_OPTIONS: { mode: ThemeMode; label: string; icon: typeof Sun }[] = [
  { mode: 'light', label: 'Light', icon: Sun },
  { mode: 'dark', label: 'Dark', icon: Moon },
  { mode: 'system', label: 'System', icon: Monitor },
]

export function ThemeControl() {
  const [mode, setMode] = useThemeMode()
  return (
    <div className="seg" role="group" aria-label="Theme" data-testid="theme-control">
      {THEME_OPTIONS.map((o) => (
        <button
          key={o.mode}
          type="button"
          aria-pressed={mode === o.mode}
          data-theme-option={o.mode}
          onClick={() => setMode(o.mode)}
        >
          <o.icon size={16} aria-hidden="true" /> {o.label}
        </button>
      ))}
    </div>
  )
}

export default function SettingsPage() {
  const { account } = useApp()
  if (!account) return null
  return (
    <>
      <PageHeader
        title="Settings"
        sub="Your profile and how the panel looks on this device."
        crumbs={[{ label: 'Dashboard', to: '/' }, { label: 'Settings' }]}
      />

      <section className="card" aria-labelledby="settings-profile">
        <div className="card-head">
          <div className="ch-main">
            <h3 id="settings-profile">Profile</h3>
            <div className="sub">From your account record — ask an admin to change these.</div>
          </div>
          <Cog size={20} aria-hidden="true" style={{ color: 'var(--faint)' }} />
        </div>
        <div className="kv-rows">
          <div className="kv-row">
            <span className="kv-k">Username</span>
            <span className="kv-v">{account.username}</span>
          </div>
          <div className="kv-row">
            <span className="kv-k">Role</span>
            <span className="kv-v">{account.role}</span>
          </div>
          <div className="kv-row">
            <span className="kv-k">Membership</span>
            <span className="kv-v">
              {account.tier ?? 'free'}
              {account.membership_source ? ` · via ${account.membership_source}` : ''}
            </span>
          </div>
          <div className="kv-row">
            <span className="kv-k">Discord</span>
            <span className="kv-v">
              {account.discord_linked ? (
                <>Linked{account.discord_username ? ` as ${account.discord_username}` : ''} — the +1 GB RAM pool bonus applies while linked.</>
              ) : (
                <>Not linked. <Link to="/claims">Link Discord from the Claim Centre</Link> for +1 GB RAM.</>
              )}
            </span>
          </div>
          <div className="kv-row">
            <span className="kv-k">Member since</span>
            <span className="kv-v">{new Date(account.created_at).toLocaleDateString()}</span>
          </div>
        </div>
      </section>

      <section className="card" aria-labelledby="settings-appearance">
        <div className="card-head">
          <div className="ch-main">
            <h3 id="settings-appearance">Appearance</h3>
            <div className="sub">System follows your device. Saved in this browser only — it does not follow you to other devices.</div>
          </div>
        </div>
        <div className="kv-rows">
          <div className="kv-row">
            <span className="kv-k">Theme</span>
            <span className="kv-v">
              <ThemeControl />
            </span>
          </div>
        </div>
      </section>

      <section className="card" aria-labelledby="settings-preferences">
        <div className="card-head">
          <div className="ch-main">
            <h3 id="settings-preferences">Preferences</h3>
            <div className="sub">Stored in this browser (localStorage), never sent to the server.</div>
          </div>
        </div>
        <p className="sub" style={{ margin: 0 }}>
          The theme above is the only preference right now. Anything added here will say exactly where it is stored —
          no setting on this page pretends to sync.
        </p>
      </section>
    </>
  )
}
