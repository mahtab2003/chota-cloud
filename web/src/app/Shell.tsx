import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { Link, NavLink, Outlet, useLocation, useNavigate } from 'react-router-dom'
import {
  Activity, Boxes, Cloud, Cog, Gift, KeyRound, LayoutDashboard, LayoutTemplate, Menu, Plug, Scale, Search, Server, Settings,
  ShieldAlert, ShieldCheck, SlidersHorizontal, Star, Store, Ticket, Wallet, X, type LucideIcon,
} from 'lucide-react'
import { useApp } from './AppContext'
import PoolMeters from '../components/PoolMeters'

interface NavEntry {
  to: string
  label: string
  icon: LucideIcon
  end?: boolean
  badge?: number
}

function useCountdown(endsAt: string | null): string {
  const [, setTick] = useState(0)
  useEffect(() => {
    if (!endsAt) return
    const t = setInterval(() => setTick((x) => x + 1), 1000)
    return () => clearInterval(t)
  }, [endsAt])
  if (!endsAt) return ''
  const ms = new Date(endsAt).getTime() - Date.now()
  if (ms <= 0) return 'ending…'
  const s = Math.floor(ms / 1000)
  return `${Math.floor(s / 60)}m ${String(s % 60).padStart(2, '0')}s remaining`
}

const TITLES: [string, string][] = [
  ['/workloads', 'Workloads'],
  ['/wallet', 'Wallet'],
  ['/membership', 'Membership'],
  ['/store', 'Resource Store'],
  ['/claims', 'Claim Centre'],
  ['/tickets', 'Support tickets'],
  ['/standing', 'Standing'],
  ['/activity', 'Activity'],
  ['/admin/audit', 'Audit log'],
  ['/admin/nodes', 'Nodes'],
  ['/admin/settings', 'Platform settings'],
  ['/admin/providers', 'Providers'],
  ['/admin/roles', 'Roles & permissions'],
  ['/admin/templates', 'Templates'],
  ['/admin/store-items', 'Store items'],
  ['/admin/fraud', 'Fraud review'],
  ['/admin', 'Admin console'],
  ['/settings', 'Settings'],
  ['/status', 'Service status'],
  ['/terms', 'Terms of Service'],
  ['/privacy', 'Privacy Policy'],
  ['/aup', 'Acceptable Use Policy'],
  ['/', 'Dashboard'],
]

function titleFor(pathname: string): string {
  for (const [prefix, title] of TITLES) {
    if (prefix === '/' ? pathname === '/' : pathname.startsWith(prefix)) return title
  }
  return 'SingleCloud'
}

interface CmdResult {
  key: string
  group: string
  label: string
  sub?: string
  icon: LucideIcon
  to: string
}

/** Command-bar quick jump (desktop topbar): filters the nav
 * destinations and the account's own workloads from context data —
 * no extra API calls. Ctrl/Cmd+K focuses it; arrows + Enter drive
 * the menu; Escape closes. */
function CmdSearch({ pages }: { pages: NavEntry[] }) {
  const { workloads } = useApp()
  const navigate = useNavigate()
  const [q, setQ] = useState('')
  const [open, setOpen] = useState(false)
  const [hot, setHot] = useState(0)
  const inputRef = useRef<HTMLInputElement | null>(null)
  const rootRef = useRef<HTMLDivElement | null>(null)

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault()
        inputRef.current?.focus()
        setOpen(true)
      }
    }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [])

  useEffect(() => {
    if (!open) return
    const onDoc = (e: MouseEvent) => {
      if (rootRef.current && !rootRef.current.contains(e.target as Node)) setOpen(false)
    }
    document.addEventListener('mousedown', onDoc)
    return () => document.removeEventListener('mousedown', onDoc)
  }, [open ])

  const results = useMemo<CmdResult[]>(() => {
    const needle = q.trim().toLowerCase()
    const pageHits: CmdResult[] = pages
      .filter((p) => !needle || p.label.toLowerCase().includes(needle))
      .map((p) => ({ key: `page:${p.to}`, group: 'Go to', label: p.label, icon: p.icon, to: p.to }))
    const wlHits: CmdResult[] = (workloads ?? [])
      .filter((w) => !needle || w.name.toLowerCase().includes(needle))
      .slice(0, 6)
      .map((w) => ({
        key: `wl:${w.id}`,
        group: 'Workloads',
        label: w.name,
        sub: `${w.kind} · ${w.state}`,
        icon: Boxes,
        to: `/workloads/${w.id}`,
      }))
    return [...pageHits, ...wlHits].slice(0, 12)
  }, [q, pages, workloads])

  useEffect(() => setHot(0), [q])

  const go = (r: CmdResult) => {
    setOpen(false)
    setQ('')
    inputRef.current?.blur()
    navigate(r.to)
  }

  let lastGroup = ''
  return (
    <div className="cmd" ref={rootRef}>
      <Search size={15} aria-hidden="true" />
      <input
        ref={inputRef}
        className="cmd-input"
        type="text"
        role="combobox"
        aria-expanded={open}
        aria-label="Quick jump to a page or workload"
        placeholder="Jump to…"
        value={q}
        onChange={(e) => {
          setQ(e.target.value)
          setOpen(true)
        }}
        onFocus={() => setOpen(true)}
        onKeyDown={(e) => {
          if (e.key === 'Escape') {
            setOpen(false)
            inputRef.current?.blur()
          } else if (e.key === 'ArrowDown') {
            e.preventDefault()
            setHot((h) => Math.min(h + 1, results.length - 1))
          } else if (e.key === 'ArrowUp') {
            e.preventDefault()
            setHot((h) => Math.max(h - 1, 0))
          } else if (e.key === 'Enter' && results[hot]) {
            e.preventDefault()
            go(results[hot])
          }
        }}
      />
      {!open && <span className="cmd-kbd">Ctrl K</span>}
      {open && (
        <div className="cmd-menu" role="listbox" aria-label="Quick jump results">
          {results.length === 0 && <div className="cmd-empty">No matches for “{q}”.</div>}
          {results.map((r, i) => {
            const head = r.group !== lastGroup ? r.group : null
            lastGroup = r.group
            return (
              <span key={r.key}>
                {head && <div className="cmd-group">{head}</div>}
                <button
                  type="button"
                  role="option"
                  aria-selected={i === hot}
                  className={`cmd-item ${i === hot ? 'hot' : ''}`}
                  onMouseEnter={() => setHot(i)}
                  onClick={() => go(r)}
                >
                  <r.icon size={15} aria-hidden="true" /> {r.label}
                  {r.sub && <span className="cmd-sub">{r.sub}</span>}
                </button>
              </span>
            )
          })}
        </div>
      )}
    </div>
  )
}

/** App shell (redesign): desktop sidebar + mobile offcanvas drawer
 * sharing ONE sidebar render, topbar, suspension banners, mobile
 * bottom nav. The drawer keeps the behaviour the icon pass shipped:
 * backdrop / Escape / close-button dismissal, focus in on open and
 * back to the trigger on close, body scroll locked while open.
 * Design4: the ONLY drawer trigger is the bottom nav's Menu tab —
 * there is no hamburger in the top bar — and the theme control
 * lives on the Settings page, not in the chrome. */
export default function Shell({ children }: { children?: ReactNode }) {
  const { account, pool, runtime, suspension, balances, ticketUnread, logout } = useApp()
  const location = useLocation()
  const [drawerOpen, setDrawerOpen] = useState(false)
  const menuTabRef = useRef<HTMLButtonElement | null>(null)
  const drawerRef = useRef<HTMLElement | null>(null)
  const closeDrawer = useCallback(() => setDrawerOpen(false), [])
  const countdown = useCountdown(suspension?.ends_at ?? null)

  useEffect(() => {
    setDrawerOpen(false)
  }, [location.pathname])

  useEffect(() => {
    if (!drawerOpen) return
    const prevOverflow = document.body.style.overflow
    document.body.style.overflow = 'hidden'
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setDrawerOpen(false)
    }
    document.addEventListener('keydown', onKey)
    drawerRef.current
      ?.querySelector<HTMLElement>('button, [href], input, select, textarea, [tabindex]:not([tabindex="-1"])')
      ?.focus()
    return () => {
      document.body.style.overflow = prevOverflow
      document.removeEventListener('keydown', onKey)
      menuTabRef.current?.focus()
    }
  }, [drawerOpen])

  if (!account) return null

  const mainNav: NavEntry[] = [
    { to: '/', label: 'Dashboard', icon: LayoutDashboard, end: true },
    { to: '/workloads', label: 'Workloads', icon: Boxes },
    { to: '/wallet', label: 'Wallet', icon: Wallet },
    { to: '/membership', label: 'Membership', icon: Star },
    { to: '/store', label: 'Store', icon: Store },
    { to: '/claims', label: 'Claim Centre', icon: Gift },
    { to: '/tickets', label: 'Tickets', icon: Ticket, badge: ticketUnread },
    { to: '/standing', label: 'Standing', icon: Scale },
    { to: '/activity', label: 'Activity', icon: Activity },
  ]
  const adminNav: NavEntry[] = [
    { to: '/admin', label: 'Admin', icon: Settings, end: true, badge: ticketUnread },
    { to: '/admin/audit', label: 'Audit log', icon: ShieldAlert },
    { to: '/admin/nodes', label: 'Nodes', icon: Server },
    { to: '/admin/settings', label: 'Settings', icon: SlidersHorizontal },
    { to: '/admin/providers', label: 'Providers', icon: Plug },
    { to: '/admin/roles', label: 'Roles', icon: KeyRound },
    { to: '/admin/templates', label: 'Templates', icon: LayoutTemplate },
    { to: '/admin/store-items', label: 'Store items', icon: Store },
    { to: '/admin/fraud', label: 'Fraud', icon: ShieldCheck },
  ]
  // Mobile bottom bar: EXACTLY five tabs (owner spec) — Home,
  // Workloads, Claims, Wallet, and Menu, which opens the offcanvas
  // drawer carrying everything else (admin included).
  const bottomNav: NavEntry[] = [
    { to: '/', label: 'Home', icon: LayoutDashboard, end: true },
    { to: '/workloads', label: 'Workloads', icon: Boxes },
    { to: '/claims', label: 'Claims', icon: Gift },
    { to: '/wallet', label: 'Wallet', icon: Wallet },
  ]

  const navList = (entries: NavEntry[], onNavigate?: () => void) => (
    <>
      {entries.map((n) => (
        <NavLink
          key={n.to}
          to={n.to}
          end={n.end}
          className={({ isActive }) => `nav-item ${isActive ? 'active' : ''}`}
          onClick={onNavigate}
        >
          <n.icon size={18} strokeWidth={2} aria-hidden="true" /> {n.label}
          {n.badge !== undefined && n.badge > 0 && (
            <span className="nav-badge" aria-label={`${n.badge} unread ticket messages`}>
              {n.badge}
            </span>
          )}
        </NavLink>
      ))}
    </>
  )

  const sidebarContent = (onNavigate?: () => void): ReactNode => (
    <>
      <Link to="/" className="brand" onClick={onNavigate}>
        <span className="brand-mark">
          <Cloud size={17} aria-hidden="true" />
        </span>
        {/* Fix pass: one-colour wordmark — the orange lives in the
            brand-mark tile only. */}
        <span>SingleCloud</span>
      </Link>
      {/* Fix pass: the nav column is the sidebar's only scroll
          region; brand, pool box and footer stay pinned in flow. */}
      <div className="sidebar-nav">
        <div className="nav-section">Platform</div>
        {navList(mainNav, onNavigate)}
        {account.role === 'admin' && (
          <>
            <div className="nav-section">Administration</div>
            {navList(adminNav, onNavigate)}
          </>
        )}
      </div>
      {pool && <PoolMeters pool={pool} balances={balances} runtime={runtime} />}
      <div className="footer-links">
        <Link to="/settings" onClick={onNavigate}>Settings</Link>
        <Link to="/status">Status</Link>
        <Link to="/terms">Terms</Link>
        <Link to="/privacy">Privacy</Link>
        <Link to="/aup">AUP</Link>
      </div>
      {onNavigate && (
        <div className="drawer-user">
          <span className="user-chip">
            <span className="avatar" aria-hidden="true">{account.username.slice(0, 2)}</span>
            <span className="who">
              {account.username} · {account.role} · {account.tier ?? 'free'}
            </span>
          </span>
          <span className="row-actions">
            <Link to="/settings" className="btn btn-sm" onClick={onNavigate} aria-label="Settings">
              <Cog size={16} aria-hidden="true" /> Settings
            </Link>
            <button
              type="button"
              className="btn btn-sm"
              onClick={async () => {
                onNavigate()
                await logout()
              }}
            >
              Log out
            </button>
          </span>
        </div>
      )}
    </>
  )

  return (
    <div className="shell">
      <a className="skip-link" href="#main-content">
        Skip to content
      </a>
      <aside className="sidebar">{sidebarContent()}</aside>

      {drawerOpen && (
        <div className="drawer-root">
          <div className="drawer-backdrop" data-testid="drawer-backdrop" onClick={closeDrawer} />
          <aside
            className="sidebar offcanvas"
            id="mobile-drawer"
            role="dialog"
            aria-modal="true"
            aria-label="Navigation menu"
            ref={drawerRef}
          >
            <button type="button" className="drawer-close" aria-label="Close menu" onClick={closeDrawer}>
              <X size={20} aria-hidden="true" />
            </button>
            {sidebarContent(closeDrawer)}
          </aside>
        </div>
      )}

      <div className="main">
        <header className="topbar">
          <span className="crumb">{titleFor(location.pathname)}</span>
          <CmdSearch pages={account.role === 'admin' ? [...mainNav, ...adminNav] : mainNav} />
          <div className="spacer" />
          <Link to="/settings" className="icon-btn" aria-label="Settings" title="Settings">
            <Cog size={18} aria-hidden="true" />
          </Link>
          <span className="user-chip">
            <span className="avatar" aria-hidden="true">{account.username.slice(0, 2)}</span>
            <span className="who">
              {account.username} · {account.role} · {account.tier ?? 'free'}
              {account.review_state === 'review' ? ' · under review' : ''}
              {account.discord_linked ? ` · Discord: ${account.discord_username}` : ''}
            </span>
          </span>
          <button type="button" className="btn btn-sm btn-logout" onClick={logout}>
            Log out
          </button>
        </header>

        <main className="content" id="main-content" key={location.pathname}>
          {suspension && (
            <div className="banner" role="alert">
              <h3>Account suspended{suspension.level ? ` — level ${suspension.level}` : ''}</h3>
              <p>
                {suspension.reason} — workloads are suspended. Automatic restore at{' '}
                {new Date(suspension.ends_at).toLocaleTimeString()} ({countdown}).
                {suspension.level && suspension.level >= 3
                  ? ' This suspension is part of an account review and ends only when the review resolves.'
                  : ' Think this is wrong? See the Standing page for how appeals work.'}
              </p>
            </div>
          )}
          {account.review_state === 'review' && !suspension && (
            <div className="banner warn" role="alert">
              <h3>Account under review</h3>
              <p>Your account is in the review state of the enforcement ladder. See the Standing page for details and how to appeal.</p>
            </div>
          )}
          {children ?? <Outlet />}
        </main>
      </div>

      <nav className="bottom-nav" aria-label="Mobile" data-testid="bottom-nav">
        {bottomNav.map((n) => (
          <NavLink key={n.to} to={n.to} end={n.end} className={({ isActive }) => (isActive ? 'active' : '')}>
            <span className="tab-icon">
              <n.icon size={21} strokeWidth={2} aria-hidden="true" />
            </span>
            {n.label}
          </NavLink>
        ))}
        <button
          type="button"
          ref={menuTabRef}
          className="bottom-nav-menu"
          aria-label="Menu"
          aria-expanded={drawerOpen}
          aria-controls="mobile-drawer"
          onClick={() => setDrawerOpen(true)}
        >
          <span className="tab-icon">
            <Menu size={21} strokeWidth={2} aria-hidden="true" />
          </span>
          Menu
        </button>
      </nav>
    </div>
  )
}
