import { useCallback, useEffect, useState } from 'react'
import { api, engineLabel, formatRuntime, getToken, paidPriceCents, setToken, type Account, type BackupInfo, type BannerSlot, type ClaimCentreState, type MembershipStatus, type MoneyConfig, type NodeInfo, type PaymentInfo, type Pool, type RuntimeStatus, type SnapshotInfo, type StandingEntry, type StoreItem, type StorePurchase, type Suspension, type TemplateInfo, type VMTemplateInfo, type Workload } from './api'
import PoolMeters, { Meter } from './components/PoolMeters'

type Page = 'dashboard' | 'workloads' | 'wallet' | 'membership' | 'store' | 'claims' | 'standing' | 'audit' | 'nodes'
const NAV: { id: Page; label: string; icon: string }[] = [
  { id: 'dashboard', label: 'Dashboard', icon: '▦' },
  { id: 'workloads', label: 'Workloads', icon: '⬢' },
  { id: 'wallet', label: 'Wallet', icon: '◈' },
  { id: 'membership', label: 'Membership', icon: '★' },
  { id: 'store', label: 'Store', icon: '✚' },
  { id: 'claims', label: 'Claim Centre', icon: '🎁' },
  { id: 'standing', label: 'Standing', icon: '⚖' },
  { id: 'audit', label: 'Activity', icon: '☰' },
]
const NODES_NAV: { id: Page; label: string; icon: string } = { id: 'nodes', label: 'Nodes', icon: '▤' }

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

export default function App() {
  const [account, setAccount] = useState<Account | null>(null)
  const [booted, setBooted] = useState(false)
  const [page, setPage] = useState<Page>('dashboard')
  const [pool, setPool] = useState<Pool | null>(null)
  const [runtime, setRuntime] = useState<RuntimeStatus | null>(null)
  const [suspension, setSuspension] = useState<Suspension | null>(null)
  const [balances, setBalances] = useState<Record<string, number>>({})
  const [workloads, setWorkloads] = useState<Workload[]>([])

  const refresh = useCallback(async () => {
    if (!getToken()) return
    try {
      const [me, p, w, wal] = await Promise.all([api.me(), api.pool(), api.workloads(), api.wallet()])
      setAccount(me)
      setPool(p.pool)
      setRuntime(p.runtime)
      setSuspension(p.suspension)
      setWorkloads(w.workloads)
      setBalances(wal.balances)
    } catch {
      setToken(null)
      setAccount(null)
    }
  }, [])

  useEffect(() => {
    refresh().finally(() => setBooted(true))
    const t = setInterval(refresh, 15000) // live pool meters
    return () => clearInterval(t)
  }, [refresh])

  const countdown = useCountdown(suspension?.ends_at ?? null)

  if (!booted) return <div className="auth-wrap">Loading…</div>
  if (!account) return <AuthScreen onAuth={refresh} />

  const nav = account.role === 'admin' ? [...NAV, NODES_NAV] : NAV

  return (
    <div className="shell">
      <aside className="sidebar">
        <div className="brand">Single<span>Cloud</span></div>
        {nav.map((n) => (
          <button key={n.id} className={`nav-item ${page === n.id ? 'active' : ''}`} onClick={() => setPage(n.id)}>
            <span aria-hidden>{n.icon}</span> {n.label}
          </button>
        ))}
        <div className="sidebar-spacer" />
        {pool && <PoolMeters pool={pool} balances={balances} runtime={runtime} />}
      </aside>

      <div className="main">
        <header className="topbar">
          <h1>{nav.find((n) => n.id === page)?.label}</h1>
          <div className="spacer" />
          <span className="user-chip">
            {account.username} · {account.role} · {account.tier ?? 'free'}
            {account.review_state === 'review' ? ' · under review' : ''}
            {account.discord_linked ? ` · Discord: ${account.discord_username}` : ''}
          </span>
          <button
            className="btn btn-sm"
            onClick={async () => {
              await api.logout().catch(() => {})
              setToken(null)
              setAccount(null)
            }}
          >
            Log out
          </button>
        </header>

        <main className="content">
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
            <div className="banner" role="alert">
              <h3>Account under review</h3>
              <p>Your account is in the review state of the enforcement ladder. See the Standing page for details and how to appeal.</p>
            </div>
          )}
          {page === 'dashboard' && (
            <Dashboard pool={pool} balances={balances} workloads={workloads} account={account} refresh={refresh} go={setPage} />
          )}
          {page === 'workloads' && <WorkloadsPage workloads={workloads} refresh={refresh} suspended={!!suspension} balances={balances} />}
          {page === 'wallet' && <WalletPage runtime={runtime} refresh={refresh} go={setPage} />}
          {page === 'membership' && <MembershipPage refresh={refresh} />}
          {page === 'store' && <StorePage refresh={refresh} />}
          {page === 'claims' && <ClaimsPage account={account} refresh={refresh} />}
          {page === 'standing' && <StandingPage account={account} />}
          {page === 'audit' && <AuditPage />}
          {page === 'nodes' && <NodesPage />}
        </main>
      </div>

      <nav className="bottom-nav" aria-label="Mobile">
        {nav.map((n) => (
          <button key={n.id} className={page === n.id ? 'active' : ''} onClick={() => setPage(n.id)}>
            <span aria-hidden style={{ fontSize: 17 }}>{n.icon}</span>
            {n.label}
          </button>
        ))}
      </nav>
    </div>
  )
}

function AuthScreen({ onAuth }: { onAuth: () => void }) {
  const [mode, setMode] = useState<'login' | 'register'>('register')
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setErr('')
    try {
      const r = mode === 'register' ? await api.register(username, password) : await api.login(username, password)
      setToken(r.token)
      onAuth()
    } catch (ex) {
      setErr(ex instanceof Error ? ex.message : 'failed')
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="auth-wrap">
      <form className="auth-card" onSubmit={submit}>
        <h1>SingleCloud</h1>
        <p>One account, one pool, every workload. New accounts start with 1 core CPU · 1 GB RAM · 10 GB disk.</p>
        <label className="field">
          Username
          <input className="input" value={username} onChange={(e) => setUsername(e.target.value)} autoComplete="username" required />
        </label>
        <label className="field">
          Password
          <input className="input" type="password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="current-password" required />
        </label>
        {err && <div className="error">{err}</div>}
        <button className="btn btn-primary" style={{ width: '100%' }} disabled={busy}>
          {mode === 'register' ? 'Create account' : 'Log in'}
        </button>
        <button
          type="button"
          className="btn"
          style={{ width: '100%', marginTop: 8 }}
          onClick={() => setMode(mode === 'register' ? 'login' : 'register')}
        >
          {mode === 'register' ? 'I already have an account' : 'Create a new account'}
        </button>
      </form>
    </div>
  )
}

/** Phase 6 ad-banner slots (Plan v2 §12): rendered from the panel
 * config the API serves; the creative provider is a FAKE house-ads
 * provider until the owner supplies a real ad network. Tiers see
 * different slots (Premium sees none). */
export function Banners({ slot }: { slot: string }) {
  const [slots, setSlots] = useState<BannerSlot[]>([])
  useEffect(() => {
    api.banners().then((r) => setSlots(r.banners.filter((b) => b.slot === slot))).catch(() => {})
  }, [slot])
  if (slots.length === 0) return null
  return (
    <>
      {slots.map((b) => (
        <div className="card banner-slot" key={b.slot} data-testid={`banner-${b.slot}`}>
          <p className="sub" style={{ marginBottom: 4 }}><span className="badge">{b.label}</span> · {b.provider}</p>
          <h3 style={{ marginTop: 0 }}>{b.headline}</h3>
          <p className="sub">{b.body}</p>
        </div>
      ))}
    </>
  )
}

function Dashboard({
  pool,
  balances,
  workloads,
  account,
  refresh,
  go,
}: {
  pool: Pool | null
  balances: Record<string, number>
  workloads: Workload[]
  account: Account
  refresh: () => void
  go: (p: Page) => void
}) {
  const [discord, setDiscord] = useState('')
  const [msg, setMsg] = useState('')
  const running = workloads.filter((w) => w.state === 'running').length
  return (
    <>
      <Banners slot="dashboard" />
      <div className="stat-grid">
        <div className="stat"><div className="k">Workloads</div><div className="v">{workloads.length}</div><div className="s">{running} running</div></div>
        <div className="stat"><div className="k">CPU free</div><div className="v">{pool?.free_cpu_percent ?? '–'}%</div><div className="s">of {pool?.total_cpu_percent ?? '–'}%</div></div>
        <div className="stat"><div className="k">Memory free</div><div className="v">{pool?.free_ram_mb ?? '–'} MB</div><div className="s">of {pool?.total_ram_mb ?? '–'} MB</div></div>
        <div className="stat"><div className="k">Tokens</div><div className="v">{balances.tokens ?? 0}</div><div className="s">Credits {balances.credits ?? 0} · Funds €{((balances.funds ?? 0) / 100).toFixed(2)}</div></div>
      </div>

      <div className="card">
        <h3>Discord link {account.discord_linked ? '— active (+1 GB RAM)' : ''}</h3>
        <p className="sub">
          Linking Discord adds +1 GB RAM to your pool. (Phase 1: simulated OAuth — no real Discord app exists yet; the pool effect is real.)
        </p>
        {!account.discord_linked ? (
          <div className="row-actions">
            <input className="input" style={{ maxWidth: 260 }} placeholder="Discord username" value={discord} onChange={(e) => setDiscord(e.target.value)} />
            <button
              className="btn btn-primary"
              onClick={async () => {
                try {
                  await api.linkDiscord(discord)
                  setMsg('Discord linked — +1 GB RAM added to your pool.')
                  refresh()
                } catch (ex) {
                  setMsg(ex instanceof Error ? ex.message : 'failed')
                }
              }}
            >
              Link Discord
            </button>
          </div>
        ) : (
          <div className="row-actions">
            <button
              className="btn"
              onClick={async () => {
                await api.unlinkDiscord()
                setMsg('Discord unlinked — RAM bonus removed.')
                refresh()
              }}
            >
              Unlink {account.discord_username}
            </button>
          </div>
        )}
        {msg && <p className="sub" style={{ marginTop: 8 }}>{msg}</p>}
      </div>

      <div className="card">
        <h3>Your workloads</h3>
        {workloads.length === 0 ? (
          <p className="sub">Nothing yet. Create your first workload — it spends from the same pool you see in the sidebar.</p>
        ) : (
          <p className="sub">{workloads.length} workload(s) — manage them on the Workloads page.</p>
        )}
        <div className="row-actions">
          <button className="btn btn-primary" onClick={() => go('workloads')}>Open workloads</button>
        </div>
      </div>
    </>
  )
}

export function WorkloadsPage({ workloads, refresh, suspended, balances }: { workloads: Workload[]; refresh: () => void; suspended: boolean; balances?: Record<string, number> }) {
  const [name, setName] = useState('')
  const [kind, setKind] = useState('container')
  const [driver, setDriver] = useState('auto')
  const [cpu, setCpu] = useState(25)
  const [ram, setRam] = useState(256)
  const [disk, setDisk] = useState(1024)
  const [err, setErr] = useState('')
  // Phase 7: paid dedicated builder (Plan v2 §12 rail 3). The price
  // is quoted live from the same formula the API charges with; the
  // API re-checks the Funds balance at create.
  const [paid, setPaid] = useState(false)
  const paidPrice = paidPriceCents(cpu, ram)
  const fundsBalance = balances?.funds ?? 0
  const paidAffordable = fundsBalance >= paidPrice
  const paidStorageOK = disk <= 102400
  // Phase 3: game/app template catalogue + picker.
  const [templates, setTemplates] = useState<TemplateInfo[]>([])
  const [templateId, setTemplateId] = useState('')
  useEffect(() => {
    api.templates().then((r) => setTemplates(r.templates)).catch(() => {})
  }, [])
  const template = templates.find((t) => t.id === templateId)
  const pickTemplate = (id: string) => {
    setTemplateId(id)
    const t = templates.find((x) => x.id === id)
    if (t) {
      setCpu(t.default_cpu_percent)
      setRam(t.default_ram_mb)
      setDisk(t.default_disk_mb)
    }
  }
  // Phase 4: VM (KVM) template catalogue + picker, cloud-init identity.
  const [vmTemplates, setVMTemplates] = useState<VMTemplateInfo[]>([])
  const [vmTemplateId, setVMTemplateId] = useState('')
  const [ciUser, setCIUser] = useState('')
  const [ciPassword, setCIPassword] = useState('')
  const [sshKeys, setSSHKeys] = useState('')
  useEffect(() => {
    api.vmTemplates().then((r) => setVMTemplates(r.vm_templates)).catch(() => {})
  }, [])
  const vmTemplate = vmTemplates.find((t) => t.id === vmTemplateId)
  const pickVMTemplate = (id: string) => {
    setVMTemplateId(id)
    const t = vmTemplates.find((x) => x.id === id)
    if (t) {
      setCpu(t.default_cpu_percent)
      setRam(t.default_ram_mb)
      setDisk(t.default_disk_mb)
    }
  }

  const act = async (fn: () => Promise<unknown>) => {
    setErr('')
    try {
      await fn()
      refresh()
    } catch (ex) {
      setErr(ex instanceof Error ? ex.message : 'failed')
    }
  }

  return (
    <>
      <Banners slot="start" />
      <div className="card">
        <h3>Create workload</h3>
        <p className="sub">Checked against your pool before anything is provisioned. VMs reserve at 2× — on a starter pool a small VM can use the whole pool.</p>
        <div className="form-grid" style={{ marginTop: 10 }}>
          <label className="field">Name<input className="input" value={name} onChange={(e) => setName(e.target.value)} placeholder="my-server" /></label>
          <label className="field">Kind
            <select className="select" value={kind} onChange={(e) => setKind(e.target.value)}>
              <option value="game">Game / app</option>
              <option value="container">Container (LXC)</option>
              <option value="vm">VM (KVM, 2×)</option>
            </select>
          </label>
          {kind === 'container' && (
            <label className="field">Engine
              <select className="select" value={driver} onChange={(e) => setDriver(e.target.value)}>
                <option value="auto">Auto — Proxmox LXC when a node is online, otherwise Mock</option>
                <option value="mock">Mock driver (dev)</option>
                <option value="proxmox">Proxmox LXC (needs an online node)</option>
              </select>
            </label>
          )}
          {kind === 'game' && (
            <>
              <label className="field">Template
                <select className="select" value={templateId} onChange={(e) => pickTemplate(e.target.value)} data-testid="template-picker">
                  <option value="">No template — custom size</option>
                  {templates.map((t) => (
                    <option key={t.id} value={t.id}>{t.name}</option>
                  ))}
                </select>
              </label>
              <label className="field">Engine
                <select className="select" value={driver} onChange={(e) => setDriver(e.target.value)}>
                  <option value="auto">Auto — Docker agent when a node is online, otherwise Mock</option>
                  <option value="mock">Mock driver (dev)</option>
                  <option value="agent">Docker agent (needs an online node)</option>
                </select>
              </label>
            </>
          )}
          {kind === 'vm' && (
            <>
              <label className="field">VM template
                <select className="select" value={vmTemplateId} onChange={(e) => pickVMTemplate(e.target.value)} data-testid="vm-template-picker">
                  <option value="">No template — direct create</option>
                  {vmTemplates.map((t) => (
                    <option key={t.id} value={t.id}>{t.name}</option>
                  ))}
                </select>
              </label>
              <label className="field">Engine
                <select className="select" value={driver} onChange={(e) => setDriver(e.target.value)}>
                  <option value="auto">Auto — Proxmox KVM when a node is online, otherwise Mock</option>
                  <option value="mock">Mock driver (dev)</option>
                  <option value="proxmox">Proxmox KVM (needs an online node)</option>
                </select>
              </label>
              <label className="field">Cloud-init user<input className="input" value={ciUser} onChange={(e) => setCIUser(e.target.value)} placeholder="debian" /></label>
              <label className="field">Cloud-init password<input className="input" type="password" value={ciPassword} onChange={(e) => setCIPassword(e.target.value)} placeholder="write-only, never stored" /></label>
              <label className="field">SSH public keys<textarea className="input" value={sshKeys} onChange={(e) => setSSHKeys(e.target.value)} placeholder="ssh-ed25519 AAAA…" rows={2} /></label>
            </>
          )}
          <label className="field">CPU %<input className="input" type="number" value={cpu} onChange={(e) => setCpu(Number(e.target.value))} /></label>
          <label className="field">RAM MB<input className="input" type="number" value={ram} onChange={(e) => setRam(Number(e.target.value))} /></label>
          <label className="field">Disk MB<input className="input" type="number" value={disk} onChange={(e) => setDisk(Number(e.target.value))} /></label>
          <label className="field">Billing
            <span className="row-actions" style={{ marginTop: 4 }}>
              <input type="checkbox" checked={paid} onChange={(e) => setPaid(e.target.checked)} data-testid="paid-toggle" aria-label="Paid dedicated workload" />
              Paid dedicated (Funds, monthly)
            </span>
          </label>
        </div>
        {paid && (
          <p className="sub" style={{ marginTop: 8 }} data-testid="paid-price">
            <b>€{(paidPrice / 100).toFixed(2)} / month</b> from Funds — €1 per CPU thread + €1 per GB RAM, from €2/month,
            100 GB storage included. Paid workloads use <b>no pool, no Runtime</b> and are never queued, parked by the
            idle policy, cut or suspended. First month is charged on creation; renewals are charged monthly — if a
            renewal can't be paid the workload stops and is deleted 3 days later. Your Funds balance is{' '}
            <b>€{(fundsBalance / 100).toFixed(2)}</b>.
            {!paidStorageOK && <> <b>Disk is above the included 100 GB — lower it to at most 102400 MB.</b></>}
            {paidStorageOK && !paidAffordable && <> <b>Not enough Funds for the first month — top up Funds on the Wallet page first.</b></>}
          </p>
        )}
        {kind === 'game' && template && (
          <p className="sub" style={{ marginTop: 8 }}>
            {template.description} Image <b>{template.image}</b> · container port(s) {template.container_ports.join(', ')}{' '}
            (host ports are allocated for you) · minimum {template.min_cpu_percent}% CPU · {template.min_ram_mb} MB RAM ·{' '}
            {template.min_disk_mb} MB disk. Sizes above were set to the template defaults.
          </p>
        )}
        {kind === 'vm' && vmTemplate && (
          <p className="sub" style={{ marginTop: 8 }}>
            {vmTemplate.description} Cloned on the node from template VMID <b>{vmTemplate.template_vmid}</b> · template disk{' '}
            {vmTemplate.disk_mb} MB (a clone can grow, not shrink) · minimum {vmTemplate.min_cpu_percent}% CPU ·{' '}
            {vmTemplate.min_ram_mb} MB RAM · {vmTemplate.min_disk_mb} MB disk. Sizes above were set to the template
            defaults; the pool reserves them at 2×, the VM itself gets exactly what you pick.
          </p>
        )}
        {err && <div className="error">{err}</div>}
        <button
          className="btn btn-primary"
          disabled={suspended || (paid && (!paidAffordable || !paidStorageOK))}
          onClick={() => act(() => api.createWorkload({
            name, kind, cpu_percent: cpu, ram_mb: ram, disk_mb: disk,
            driver: driver !== 'auto' ? driver : undefined,
            template_id: kind === 'game' && templateId ? templateId : kind === 'vm' && vmTemplateId ? vmTemplateId : undefined,
            ci_user: kind === 'vm' && ciUser ? ciUser : undefined,
            ci_password: kind === 'vm' && ciPassword ? ciPassword : undefined,
            ssh_keys: kind === 'vm' && sshKeys ? sshKeys : undefined,
            paid: paid || undefined,
          }))}
        >
          {paid ? `Create paid — €${(paidPrice / 100).toFixed(2)} / month` : 'Create'}
        </button>
        {suspended && <p className="sub" style={{ marginTop: 8 }}>Creation is blocked while the account is suspended.</p>}
      </div>

      <div className="cards">
        {workloads.map((w) => (
          <div className="card" key={w.id}>
            <h3>{w.name} <span className={`badge ${w.state}`}>{w.state}</span>{w.paid && <> <span className="badge" data-testid="paid-badge">Paid</span></>}</h3>
            <p className="sub">
              {w.kind} · {w.cpu_percent}% CPU · {w.ram_mb} MB RAM · {w.disk_mb} MB disk
              {w.kind === 'vm' && !w.paid ? ' (reserves 2×)' : ''}
              {w.paid ? ' (billed from Funds — no pool)' : ''}
            </p>
            <p className="sub">
              <span className="badge">{engineLabel(w)}</span>
              {w.provider_id ? ` · ${w.provider_id}` : ''}
            </p>
            {w.paid && (
              <p className="sub" data-testid="paid-billing">
                💶 <b>€{((w.price_cents ?? 0) / 100).toFixed(2)} / month</b> from Funds
                {w.billing_state === 'active' && w.next_charge_at && <> · renews {new Date(w.next_charge_at).toLocaleDateString()}</>}
                {w.billing_state === 'past_due' && (
                  <> · <b>Payment failed — this workload is stopped and will be deleted
                  {w.past_due_since ? ` on ${new Date(new Date(w.past_due_since).getTime() + 3 * 86400000).toLocaleDateString()}` : ' in 3 days'} unless Funds are topped up.</b></>
                )}
                {w.billing_state === 'cancelled' && w.next_charge_at && (
                  <> · <b>Renewal cancelled — runs until {new Date(w.next_charge_at).toLocaleDateString()}, then it is deleted.</b></>
                )}
              </p>
            )}
            {w.template_id && (
              <p className="sub">
                Template {w.template_id}
                {w.image ? ` · ${w.image}` : ''}
                {w.ports && w.ports.length > 0 ? ` · host port(s) ${w.ports.join(', ')}` : ''}
                {w.ci_user ? ` · cloud-init user ${w.ci_user}` : ''}
              </p>
            )}
            {w.state === 'queued' && (
              <p className="sub" data-testid="queue-line">
                ⏳ In the start queue{w.queue_position ? <> — position <b>{w.queue_position}</b></> : ''}. It starts
                automatically when capacity frees; your pool reservation is already held.
              </p>
            )}
            {w.kind === 'game' && !w.paid && w.state !== 'queued' && (w.idle_seconds ?? 0) > 0 && (
              <p className="sub">
                Idle {formatRuntime(w.idle_seconds ?? 0)}
                {w.state === 'parked' && w.hibernates_at
                  ? <> — parked by the idle policy; hibernates {new Date(w.hibernates_at).toLocaleString()} unless started</>
                  : w.state === 'hibernated' && w.deletes_at
                    ? <> — hibernated; deleted {new Date(w.deletes_at).toLocaleString()} unless started</>
                    : ' — idle game workloads are parked after 48h, hibernated, then deleted (idle policy)'}
              </p>
            )}
            {w.runtime_hold && (
              <p className="sub">
                ⏸ Held — Runtime is empty. Top up Runtime from the Wallet to restore it as it was left.
              </p>
            )}
            <div className="row-actions">
              <button className="btn btn-sm" disabled={!['stopped', 'parked', 'hibernated'].includes(w.state)} onClick={() => act(() => api.startWorkload(w.id))}>Start</button>
              <button className="btn btn-sm" disabled={w.state !== 'running' && w.state !== 'queued'} onClick={() => act(() => api.stopWorkload(w.id))}>{w.state === 'queued' ? 'Leave queue' : 'Stop'}</button>
              <button className="btn btn-sm btn-danger" disabled={w.state === 'suspended'} onClick={() => act(() => api.deleteWorkload(w.id))}>Delete</button>
              {w.paid && w.billing_state === 'active' && (
                <button className="btn btn-sm" onClick={() => act(() => api.cancelWorkload(w.id))}>Cancel renewal</button>
              )}
            </div>
            {w.kind === 'game' ? (
              <BackupsSection workload={w} />
            ) : (
              <SnapshotsSection workload={w} />
            )}
          </div>
        ))}
        {workloads.length === 0 && <div className="card"><h3>No workloads</h3><p className="sub">Create one above.</p></div>}
      </div>
    </>
  )
}

/** Game/app backups (Phase 5): create/list/restore/delete against the
 * panel API, with the per-workload slot limit shown as usage. */
export function BackupsSection({ workload }: { workload: Workload }) {
  const [backups, setBackups] = useState<BackupInfo[] | null>(null)
  const [slots, setSlots] = useState(5)
  const [name, setName] = useState('')
  const [msg, setMsg] = useState('')
  const [busy, setBusy] = useState(false)

  const load = useCallback(async () => {
    try {
      const r = await api.backups(workload.id)
      setBackups(r.backups)
      setSlots(r.slots)
    } catch (ex) {
      setMsg(ex instanceof Error ? ex.message : 'failed to load backups')
    }
  }, [workload.id])

  useEffect(() => {
    load()
  }, [load])

  const run = async (fn: () => Promise<unknown>, ok: string) => {
    setBusy(true)
    setMsg('')
    try {
      await fn()
      setMsg(ok)
      await load()
    } catch (ex) {
      setMsg(ex instanceof Error ? ex.message : 'failed')
    } finally {
      setBusy(false)
    }
  }

  return (
    <div style={{ marginTop: 12 }} data-testid="backups-section">
      <h4 style={{ margin: '0 0 4px' }}>
        Backups {backups ? <span className="sub">— {backups.length} / {slots} slots used</span> : ''}
      </h4>
      {backups === null ? (
        <p className="sub">Loading backups…</p>
      ) : backups.length === 0 ? (
        <p className="sub">No backups yet. A backup archives this workload's data; restore rolls it back to that archive.</p>
      ) : (
        backups.map((b) => (
          <div className="row-actions" key={b.id} style={{ justifyContent: 'space-between' }}>
            <span className="sub">
              <b>{b.name}</b> · {(b.size_bytes / 1024).toFixed(1)} KB · {new Date(b.created_at).toLocaleString()}
            </span>
            <span className="row-actions">
              <button className="btn btn-sm" disabled={busy} onClick={() => run(() => api.restoreBackup(workload.id, b.id), 'Backup restored.')}>Restore</button>
              <button className="btn btn-sm btn-danger" disabled={busy} onClick={() => run(() => api.deleteBackup(workload.id, b.id), 'Backup deleted.')}>Delete</button>
            </span>
          </div>
        ))
      )}
      <div className="row-actions" style={{ marginTop: 6 }}>
        <input className="input" style={{ maxWidth: 200 }} placeholder="Backup name" value={name} onChange={(e) => setName(e.target.value)} aria-label="Backup name" />
        <button
          className="btn btn-sm btn-primary"
          disabled={busy || (backups !== null && backups.length >= slots)}
          onClick={() => run(() => api.createBackup(workload.id, name || 'backup'), 'Backup created.')}
        >
          Create backup
        </button>
      </div>
      {msg && <p className="sub" style={{ marginTop: 6 }}>{msg}</p>}
    </div>
  )
}

/** Paid VPS snapshots (Phase 7): containers/VMs get NO backups on
 * the free tier — the Phase 5 sentence stays, and directly under it
 * sits the paid add-on it pointed at: snapshots billed from Funds
 * per month, created/restored/deleted against the node. */
export function SnapshotsSection({ workload }: { workload: Workload }) {
  const [snaps, setSnaps] = useState<SnapshotInfo[] | null>(null)
  const [price, setPrice] = useState(50)
  const [name, setName] = useState('')
  const [msg, setMsg] = useState('')
  const [busy, setBusy] = useState(false)

  const load = useCallback(async () => {
    try {
      const r = await api.snapshots(workload.id)
      setSnaps(r.snapshots)
      setPrice(r.price_cents_per_month)
    } catch (ex) {
      setMsg(ex instanceof Error ? ex.message : 'failed to load snapshots')
      setSnaps([])
    }
  }, [workload.id])

  useEffect(() => {
    load()
  }, [load])

  const run = async (fn: () => Promise<unknown>, ok: string) => {
    setBusy(true)
    setMsg('')
    try {
      await fn()
      setMsg(ok)
      await load()
    } catch (ex) {
      setMsg(ex instanceof Error ? ex.message : 'failed')
    } finally {
      setBusy(false)
    }
  }

  return (
    <div style={{ marginTop: 12 }} data-testid="snapshots-section">
      <h4 style={{ margin: '0 0 4px' }}>
        Snapshots {snaps ? <span className="sub">— {snaps.length} active</span> : ''}
      </h4>
      <p className="sub">
        Backups are not included for containers/VMs on the free tier — snapshots are a paid add-on:{' '}
        <b>€{(price / 100).toFixed(2)} per snapshot per month</b> from Funds, charged on creation and renewed
        monthly. A renewal that can't be charged deletes the snapshot. Restoring rolls the workload back and
        leaves it stopped; deleting a snapshot stops its billing (the current month is not refunded).
      </p>
      {snaps === null ? (
        <p className="sub">Loading snapshots…</p>
      ) : snaps.length === 0 ? (
        <p className="sub">No snapshots yet.</p>
      ) : (
        snaps.map((sn) => (
          <div className="row-actions" key={sn.id} style={{ justifyContent: 'space-between' }}>
            <span className="sub">
              <b>{sn.name}</b> · €{(sn.price_cents / 100).toFixed(2)}/month · taken {new Date(sn.created_at).toLocaleString()}
              {sn.next_charge_at ? ` · renews ${new Date(sn.next_charge_at).toLocaleDateString()}` : ''}
            </span>
            <span className="row-actions">
              <button className="btn btn-sm" disabled={busy} onClick={() => run(() => api.restoreSnapshot(workload.id, sn.id), 'Snapshot restored — workload left stopped.')}>Restore</button>
              <button className="btn btn-sm btn-danger" disabled={busy} onClick={() => run(() => api.deleteSnapshot(workload.id, sn.id), 'Snapshot deleted — billing stopped.')}>Delete</button>
            </span>
          </div>
        ))
      )}
      <div className="row-actions" style={{ marginTop: 6 }}>
        <input className="input" style={{ maxWidth: 200 }} placeholder="Snapshot name" value={name} onChange={(e) => setName(e.target.value)} aria-label="Snapshot name" />
        <button
          className="btn btn-sm btn-primary"
          disabled={busy}
          onClick={() => run(
            () => api.createSnapshot(workload.id, name || 'snapshot', `web-snap-${Date.now()}-${Math.random().toString(36).slice(2)}`),
            `Snapshot created — €${(price / 100).toFixed(2)}/month from Funds.`)}
        >
          Take snapshot — €{(price / 100).toFixed(2)}/mo
        </button>
      </div>
      {msg && <p className="sub" style={{ marginTop: 6 }}>{msg}</p>}
    </div>
  )
}

/** Admin-only fleet view (Phase 2): registered nodes, heartbeat status,
 * capacity vs reported usage. Registration itself is an API action. */
export function NodesPage() {
  const [nodes, setNodes] = useState<NodeInfo[] | null>(null)
  const [err, setErr] = useState('')
  useEffect(() => {
    api.nodes().then((r) => setNodes(r.nodes)).catch((ex) => setErr(ex instanceof Error ? ex.message : 'failed'))
  }, [])
  if (err) return <div className="card"><h3>Nodes</h3><p className="error">{err}</p></div>
  if (!nodes) return <div className="card">Loading nodes…</div>
  return (
    <>
      <div className="card">
        <h3>Fleet nodes</h3>
        <p className="sub">
          Nodes are registered by an admin via the API and report usage by heartbeat. A node is “online” while its
          heartbeat is fresh. Containers are placed on an online Proxmox node and game/app workloads on an online
          Docker agent node automatically; with no node online they use the mock driver.
        </p>
      </div>
      <div className="cards">
        {nodes.map((n) => (
          <div className="card" key={n.id} data-testid="node-card">
            <h3>
              {n.name}{' '}
              <span className={`badge ${n.status === 'online' ? 'running' : 'stopped'}`}>{n.status}</span>{' '}
              <span className="badge">{n.driver === 'proxmox' ? 'Proxmox VE' : n.driver === 'agent' ? 'Docker agent' : 'Mock'}</span>
            </h3>
            <p className="sub">
              {n.driver === 'proxmox'
                ? `${n.endpoint ?? ''} · node ${n.pve_node ?? ''}`
                : n.driver === 'agent'
                  ? `${n.endpoint ?? ''} · Docker node agent`
                  : 'in-process dev driver'} ·{' '}
              {n.running_count} running · last heartbeat{' '}
              {n.last_heartbeat_at ? new Date(n.last_heartbeat_at).toLocaleTimeString() : 'never'}
            </p>
            <Meter label="CPU" used={n.used_cpu_percent} total={n.capacity_cpu_percent} unit="%" />
            <Meter label="Memory" used={n.used_ram_mb} total={n.capacity_ram_mb} unit="MB" />
            <Meter label="Disk" used={n.used_disk_mb} total={n.capacity_disk_mb} unit="MB" />
          </div>
        ))}
        {nodes.length === 0 && (
          <div className="card">
            <h3>No nodes registered</h3>
            <p className="sub">Register one with POST /api/admin/nodes — containers will keep using the mock driver until a Proxmox node is online.</p>
          </div>
        )}
      </div>
    </>
  )
}

export function WalletPage({ runtime, refresh, go }: { runtime: RuntimeStatus | null; refresh: () => void; go: (p: Page) => void }) {
  const [data, setData] = useState<{ balances: Record<string, number>; entries: { id: number; currency: string; amount: number; reason: string; created_at: string }[] } | null>(null)
  const [membership, setMembership] = useState<MembershipStatus | null>(null)
  const [topTokens, setTopTokens] = useState(1)
  const [topMsg, setTopMsg] = useState('')
  // Phase 7: Funds top-up (packs, provider state, payment history).
  const [money, setMoney] = useState<MoneyConfig | null>(null)
  const [payments, setPayments] = useState<PaymentInfo[]>([])
  const [fundMsg, setFundMsg] = useState('')
  const loadPayments = useCallback(() => {
    api.payments().then((r) => setPayments(r.payments)).catch(() => {})
  }, [])
  useEffect(() => {
    api.wallet().then(setData).catch(() => {})
    api.membership().then(setMembership).catch(() => {})
    api.money().then(setMoney).catch(() => {})
    loadPayments()
  }, [loadPayments])
  if (!data) return <div className="card">Loading wallet…</div>
  const packs = money?.topup_packs_cents ?? [100, 500, 1000]
  return (
    <>
      <div className="stat-grid">
        <div className="stat"><div className="k">Credits</div><div className="v">{data.balances.credits ?? 0}</div><div className="s">permanent resources</div></div>
        <div className="stat"><div className="k">Tokens</div><div className="v">{data.balances.tokens ?? 0}</div><div className="s">runtime & membership</div></div>
        <div className="stat"><div className="k">Funds</div><div className="v">€{((data.balances.funds ?? 0) / 100).toFixed(2)}</div><div className="s">paid workloads</div></div>
      </div>
      <div className="card" data-testid="funds-topup">
        <h3>Funds top-up — real money for paid workloads</h3>
        <p className="sub">
          Funds pay for paid dedicated workloads and VPS snapshots, billed monthly. Top-ups are the plan's
          EUR 1 / 5 / 10 packs via the payment provider ({money?.provider ?? '…'}). Funds are credited only when
          the provider's signed confirmation arrives — exactly once per payment, however often the provider
          retries. {money?.warning}
        </p>
        <div className="row-actions" style={{ marginTop: 8 }}>
          {packs.map((cents) => (
            <button
              key={cents}
              className="btn btn-primary"
              onClick={async () => {
                setFundMsg('')
                try {
                  const r = await api.topupFunds(cents)
                  setFundMsg(`Checkout started for €${(cents / 100).toFixed(2)} (ref ${r.payment.provider_ref}) — status “pending” until the provider confirms. With the FAKE provider no real payment exists to confirm it; a real provider would redirect you to its checkout page.`)
                  loadPayments()
                } catch (ex) {
                  setFundMsg(ex instanceof Error ? ex.message : 'top-up failed')
                }
              }}
            >
              Top up €{(cents / 100).toFixed(0)}
            </button>
          ))}
        </div>
        {fundMsg && <p className="sub" style={{ marginTop: 8 }}>{fundMsg}</p>}
        {payments.length > 0 && (
          <table className="table" data-testid="payments-list" style={{ marginTop: 10 }}>
            <thead><tr><th>When</th><th>Amount</th><th>State</th><th>Reference</th></tr></thead>
            <tbody>
              {payments.map((p) => (
                <tr key={p.id}>
                  <td>{new Date(p.created_at).toLocaleString()}</td>
                  <td>€{(p.amount_cents / 100).toFixed(2)}</td>
                  <td>
                    {p.state}
                    {p.refund_blocked_reason && <> — <b>refund blocked:</b> {p.refund_blocked_reason}</>}
                  </td>
                  <td>{p.provider_ref}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
      {membership && (
        <div className="card" data-testid="wallet-membership">
          <h3>Membership — {membership.tier}</h3>
          <p className="sub">
            {membership.tier === 'free'
              ? 'Free tier. Plus costs 15 tokens / 30 days, Premium 30 tokens / 30 days — bought with tokens on the Membership page.'
              : `${Math.max(0, Math.ceil(membership.days_left))} day(s) left (renews ${membership.ends_at ? new Date(membership.ends_at).toLocaleDateString() : ''}), paid via ${membership.source}, auto-renew ${membership.auto_renew ? 'on' : 'off'}. At expiry the pool shrinks to the lower tier and oversized workloads are cut to fit.`}
          </p>
          <div className="row-actions">
            <button className="btn" onClick={() => go('membership')}>Open Membership</button>
            <button className="btn" onClick={() => go('claims')}>Earn tokens</button>
          </div>
        </div>
      )}
      {runtime && (
        <div className="card" data-testid="runtime-card">
          <h3>Runtime — {formatRuntime(runtime.balance_seconds)} left</h3>
          <p className="sub">
            Containers and VMs burn 1 hour of Runtime per hour they exist ({runtime.vps_workloads} burning now,{' '}
            {formatRuntime(runtime.burn_seconds_per_hour)}/hour). Game workloads don't burn Runtime — they use the
            idle policy instead. At zero, VPS workloads stop; top up within the 3-day grace to restore them as-left,
            after that they are deleted. Your tier ({runtime.tier}): 1 token = {formatRuntime(runtime.seconds_per_token)}.
            {runtime.in_grace && (
              <> <b>Runtime is empty — {runtime.held_workloads} workload(s) are held; grace ends {runtime.grace_ends_at ? new Date(runtime.grace_ends_at).toLocaleString() : ''}.</b></>
            )}
          </p>
          <div className="row-actions" style={{ marginTop: 8 }}>
            <input className="input" type="number" min={1} style={{ maxWidth: 110 }} value={topTokens} onChange={(e) => setTopTokens(Number(e.target.value))} aria-label="Tokens to spend" />
            <button
              className="btn btn-primary"
              disabled={(data.balances.tokens ?? 0) < topTokens || topTokens < 1}
              onClick={async () => {
                setTopMsg('')
                try {
                  const r = await api.topUpRuntime(topTokens, `web-${Date.now()}-${Math.random().toString(36).slice(2)}`)
                  setTopMsg(r.idempotent_replay ? 'That top-up was already applied (no double charge).' : `Runtime topped up — balance is now ${formatRuntime(r.runtime.balance_seconds)}.`)
                  api.wallet().then(setData).catch(() => {})
                  refresh()
                } catch (ex) {
                  setTopMsg(ex instanceof Error ? ex.message : 'top-up failed')
                }
              }}
            >
              Spend tokens for Runtime
            </button>
          </div>
          {topMsg && <p className="sub" style={{ marginTop: 8 }}>{topMsg}</p>}
        </div>
      )}
      <div className="card">
        <h3>Ledger (append-only)</h3>
        {data.entries.length === 0 ? (
          <p className="sub">No entries yet. Credits and Tokens are earned via Discord and sponsored links (economy phase); admins can grant in dev.</p>
        ) : (
          <table className="table">
            <thead><tr><th>When</th><th>Currency</th><th>Amount</th><th>Reason</th></tr></thead>
            <tbody>
              {data.entries.map((e) => (
                <tr key={e.id}>
                  <td>{new Date(e.created_at).toLocaleString()}</td>
                  <td>{e.currency}</td>
                  <td className={e.amount >= 0 ? 'pos' : 'neg'}>{e.amount >= 0 ? '+' : ''}{e.amount}</td>
                  <td>{e.reason}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
    </>
  )
}

function StandingPage({ account }: { account: Account }) {
  const [data, setData] = useState<{ standing: StandingEntry[]; active_suspension: Suspension | null } | null>(null)
  useEffect(() => {
    api.standing().then(setData).catch(() => {})
  }, [])
  if (!data) return <div className="card">Loading standing…</div>
  const sus = data.active_suspension
  return (
    <>
      <div className="card">
        <h3>Account standing</h3>
        {account.review_state === 'terminated' ? (
          <p className="sub"><b>This account is terminated.</b> Termination is the last step of the enforcement ladder and applies to illegal abuse categories.</p>
        ) : account.review_state === 'review' ? (
          <p className="sub"><b>This account is under review</b> (enforcement ladder level 3). A human reviews the record before the account is restored or terminated.</p>
        ) : sus ? (
          <p className="sub">
            Currently suspended{sus.level ? ` — level ${sus.level}` : ''}: {sus.reason} (until {new Date(sus.ends_at).toLocaleString()})
          </p>
        ) : (
          <p className="sub">All good — no active suspension.</p>
        )}
        <p className="sub" style={{ marginTop: 8 }}>
          <b>How enforcement works:</b> level 1 is a 1-hour suspension (limit-crossing or suspicious activity). A repeat
          offence within 30 days is level 2 — 24 hours. A third is level 3 — account review. Illegal abuse categories
          skip straight to termination. Claim fraud (replayed, expired or forged claim tokens) and repeated
          over-allocation attempts count as signals toward the ladder.
        </p>
        <p className="sub" style={{ marginTop: 8 }}>
          <b>Appeals:</b> if you believe a suspension, cut or reversal on this page is wrong, open a support ticket
          quoting the entry below — ticket creation arrives with the support phase; until then, appeals are handled by
          an admin reviewing this exact record. Nothing here is hidden from you: this is the same record the admins see.
        </p>
      </div>
      <div className="card">
        <h3>Record</h3>
        {data.standing.length === 0 && <p className="sub">No entries — clean record.</p>}
        {data.standing.map((e) => (
          <p className="sub" key={e.id} style={{ marginTop: 8 }}>
            <span className="badge">{e.kind}</span> {e.reason} — {new Date(e.created_at).toLocaleString()}
          </p>
        ))}
      </div>
    </>
  )
}

// ---------- Phase 6 pages ----------

const TIER_CARDS: { tier: string; name: string; blurb: string }[] = [
  { tier: 'plus', name: 'Plus', blurb: '+50% CPU, +512 MB RAM, +5 GB disk while active. Runtime: 1 token = 2 days. Fewer ads.' },
  { tier: 'premium', name: 'Premium', blurb: '+100% CPU, +1 GB RAM, +10 GB disk while active. Runtime: 1 token = 2 days. No ads, first in the start queue.' },
]

export function MembershipPage({ refresh }: { refresh: () => void }) {
  const [st, setSt] = useState<MembershipStatus | null>(null)
  const [msg, setMsg] = useState('')
  const [checkout, setCheckout] = useState<{ checkout_ref: string; amount_eur_cents: number; provider: string; warning: string } | null>(null)
  const load = useCallback(() => {
    api.membership().then(setSt).catch(() => {})
  }, [])
  useEffect(load, [load])
  if (!st) return <div className="card">Loading membership…</div>
  const buy = async (tier: string) => {
    setMsg('')
    try {
      const r = await api.membershipBuy(tier, st.auto_renew, `web-mem-${Date.now()}-${Math.random().toString(36).slice(2)}`)
      setSt(r.membership)
      setMsg(r.idempotent_replay ? 'That purchase was already applied.' : `${tier} active for 30 days.`)
      refresh()
    } catch (ex) {
      setMsg(ex instanceof Error ? ex.message : 'purchase failed')
    }
  }
  return (
    <>
      <div className="card" data-testid="membership-current">
        <h3>Current plan — {st.tier}</h3>
        <p className="sub">
          {st.tier === 'free'
            ? 'Free tier: starter pool only (1 core / 1 GB RAM / 10 GB disk, plus Discord and Store bonuses).'
            : `Paid via ${st.source}. ${Math.max(0, Math.ceil(st.days_left))} day(s) left${st.ends_at ? ` — ends ${new Date(st.ends_at).toLocaleString()}` : ''}. Auto-renew is ${st.auto_renew ? 'ON' : 'OFF'}. Buying again stacks 30 more days.`}
        </p>
        {st.tier !== 'free' && (
          <div className="row-actions">
            <button
              className="btn"
              onClick={async () => {
                const r = await api.membershipAutoRenew(!st.auto_renew)
                setSt(r)
                setMsg(`Auto-renew ${!st.auto_renew ? 'enabled' : 'disabled'}.`)
              }}
            >
              Turn auto-renew {st.auto_renew ? 'off' : 'on'}
            </button>
          </div>
        )}
        <p className="sub" style={{ marginTop: 8 }}>
          When a membership expires (or a renewal can't be paid), the pool shrinks to the lower tier and workloads
          above the new allowance are cut evenly toward the floors (25% CPU / 512 MB RAM / 1 GB disk) — never deleted
          for this. Every cut is on your Standing record.
        </p>
      </div>
      <div className="stat-grid">
        {TIER_CARDS.map((c) => (
          <div className="card" key={c.tier} data-testid={`tier-${c.tier}`}>
            <h3>{c.name}</h3>
            <p className="sub">{c.blurb}</p>
            <p className="sub" style={{ marginTop: 6 }}>
              <b>{c.tier === 'plus' ? 15 : 30} tokens</b> / 30 days · or €{c.tier === 'plus' ? '3' : '5'}/month cash
            </p>
            <div className="row-actions" style={{ marginTop: 8 }}>
              <button className="btn btn-primary" onClick={() => buy(c.tier)}>
                Buy {c.name} with tokens
              </button>
              <button
                className="btn"
                onClick={async () => {
                  try {
                    setCheckout(await api.membershipCheckout(c.tier))
                  } catch (ex) {
                    setMsg(ex instanceof Error ? ex.message : 'checkout failed')
                  }
                }}
              >
                Pay cash (fake provider)
              </button>
            </div>
          </div>
        ))}
      </div>
      {checkout && (
        <div className="card" data-testid="cash-checkout">
          <h3>Cash checkout — FAKE provider</h3>
          <p className="sub">
            {checkout.warning} Amount: €{(checkout.amount_eur_cents / 100).toFixed(2)} · ref {checkout.checkout_ref} ·
            provider “{checkout.provider}”. No real payment account exists yet — the owner connects Stripe in a later phase.
          </p>
        </div>
      )}
      {msg && <p className="sub" role="status">{msg}</p>}
    </>
  )
}

export function StorePage({ refresh }: { refresh: () => void }) {
  const [items, setItems] = useState<StoreItem[]>([])
  const [history, setHistory] = useState<StorePurchase[]>([])
  const [pool, setPoolState] = useState<Pool | null>(null)
  const [msg, setMsg] = useState('')
  const load = useCallback(() => {
    api.store().then((r) => {
      setItems(r.items)
      setHistory(r.history)
      setPoolState(r.pool)
    }).catch(() => {})
  }, [])
  useEffect(load, [load])
  const buy = async (item: StoreItem) => {
    setMsg('')
    try {
      const r = await api.storeBuy(item.id, `web-store-${Date.now()}-${Math.random().toString(36).slice(2)}`)
      setMsg(r.idempotent_replay ? 'That purchase was already applied.' : `Bought ${item.name} for ${r.purchase.price_credits} credits — it is in your pool now, permanently.`)
      load()
      refresh()
    } catch (ex) {
      setMsg(ex instanceof Error ? ex.message : 'purchase failed')
    }
  }
  return (
    <>
      <div className="card">
        <h3>Resource Store — permanent pool upgrades</h3>
        <p className="sub">
          Bought with Credits, kept forever, added to the same pool everything draws from. Each repeat purchase of
          the same item costs +10% more (rounded up), and every item has a purchase cap. The spend and the pool
          increase happen in one transaction — if the spend fails, nothing is added.
          {pool && <> Your pool now includes +{pool.store_cpu_percent ?? 0}% CPU, +{pool.store_ram_mb ?? 0} MB RAM, +{pool.store_disk_mb ?? 0} MB disk from the Store.</>}
        </p>
      </div>
      <div className="stat-grid">
        {items.map((it) => (
          <div className="card" key={it.id} data-testid={`store-${it.id}`}>
            <h3>{it.name}</h3>
            <p className="sub" style={{ marginTop: 6 }}>
              Owned: {it.purchased} / {it.cap_purchases}
              {it.at_cap ? ' — cap reached' : <> · next purchase: <b>{it.current_price_credits} credits</b>{it.purchased > 0 && <> (the one after costs {it.next_price_credits} — price rises +10% per purchase)</>}</>}
            </p>
            <div className="row-actions" style={{ marginTop: 8 }}>
              <button className="btn btn-primary" disabled={it.at_cap} onClick={() => buy(it)}>
                {it.at_cap ? 'Cap reached' : `Buy for ${it.current_price_credits} credits`}
              </button>
            </div>
          </div>
        ))}
      </div>
      {msg && <p className="sub" role="status">{msg}</p>}
      <div className="card">
        <h3>Purchase history</h3>
        {history.length === 0 ? (
          <p className="sub">No purchases yet.</p>
        ) : (
          <table className="table">
            <thead><tr><th>When</th><th>Item</th><th>Purchase #</th><th>Price</th></tr></thead>
            <tbody>
              {history.map((p) => (
                <tr key={p.id}>
                  <td>{new Date(p.created_at).toLocaleString()}</td>
                  <td>{items.find((i) => i.id === p.item_id)?.name ?? p.item_id}</td>
                  <td>{p.step + 1}</td>
                  <td>{p.price_credits} credits</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
    </>
  )
}

export function ClaimsPage({ account, refresh }: { account: Account; refresh: () => void }) {
  const [st, setSt] = useState<ClaimCentreState | null>(null)
  const [msg, setMsg] = useState('')
  const [link, setLink] = useState<{ token: string; url: string; provider: string; reward_tokens: number } | null>(null)
  const [inviteName, setInviteName] = useState('')
  const load = useCallback(() => {
    api.claims().then(setSt).catch(() => {})
  }, [])
  useEffect(load, [load])
  if (!st) return <div className="card">Loading claim centre…</div>
  return (
    <>
      <div className="card" data-testid="claim-daily">
        <h3>Daily claim — 1 token a day</h3>
        <p className="sub">
          {st.daily_claimed_today
            ? `Claimed for today. Current streak: ${st.daily_streak} day(s) — every 7th day pays a +5 token streak bonus.`
            : `Not claimed yet today. Streak: ${st.daily_streak} day(s) — every 7th consecutive day pays a +5 token bonus.`}
        </p>
        <div className="row-actions" style={{ marginTop: 8 }}>
          <button
            className="btn btn-primary"
            disabled={st.daily_claimed_today}
            onClick={async () => {
              try {
                const r = await api.claimDaily()
                setMsg(r.idempotent_replay
                  ? 'Already claimed today — claiming twice never pays twice.'
                  : `Claimed ${r.daily.amount} token${r.daily.bonus ? ` + ${r.daily.bonus} streak bonus` : ''} (streak ${r.daily.streak}).`)
                load()
                refresh()
              } catch (ex) {
                setMsg(ex instanceof Error ? ex.message : 'claim failed')
              }
            }}
          >
            {st.daily_claimed_today ? 'Claimed today' : 'Claim 1 token'}
          </button>
        </div>
      </div>

      <div className="card" data-testid="claim-links">
        <h3>Sponsored links — 1 token each</h3>
        <p className="sub">
          {st.links_today} of {st.links_cap} completed today ({st.links_cap - st.links_today} left). Each link
          issues a single-use verification token; the token pays once, after a real visit — replayed, expired or
          forged tokens pay nothing and count as fraud signals on your standing record. (Provider: FAKE dev provider
          until the owner connects the real link network. No surveys — ever.)
        </p>
        <div className="row-actions" style={{ marginTop: 8 }}>
          <button
            className="btn btn-primary"
            disabled={st.links_today >= st.links_cap}
            onClick={async () => {
              try {
                setLink(await api.linkStart())
                setMsg('Link issued — open it, wait on the page, then complete the claim.')
              } catch (ex) {
                setMsg(ex instanceof Error ? ex.message : 'could not start a link claim')
              }
            }}
          >
            Start a sponsored link
          </button>
        </div>
        {link && (
          <div style={{ marginTop: 10 }}>
            <p className="sub">
              Destination ({link.provider}): {link.url} — pays {link.reward_tokens} token on verified completion.
            </p>
            <div className="row-actions">
              <button
                className="btn"
                onClick={async () => {
                  try {
                    const r = await api.linkComplete(link.token)
                    setMsg(`Link verified — ${r.claim.amount} token paid.`)
                    setLink(null)
                    load()
                    refresh()
                  } catch (ex) {
                    setMsg(ex instanceof Error ? ex.message : 'verification failed')
                  }
                }}
              >
                I visited it — complete claim
              </button>
            </div>
          </div>
        )}
      </div>

      <div className="card" data-testid="claim-boost">
        <h3>Discord — link & server boost</h3>
        <p className="sub">
          {st.discord_linked
            ? `Discord linked (${account.discord_username}) — the +1 GB RAM bonus is in your pool.`
            : 'Discord is not linked — link it on the Dashboard for +1 GB RAM.'}{' '}
          Boosting the Discord server pays <b>{st.boost_tokens} tokens</b> per boost, registered by the Discord bot
          (signed bot endpoint — there is no button here because only the bot can see a boost). If a boost ends
          within 14 days, the 500 tokens are reversed.
          {st.boosts_active > 0 ? ` ${st.boosts_active} boost reward(s) currently active on this account.` : ''}
        </p>
      </div>

      <div className="card" data-testid="claim-invites">
        <h3>Invites — 25 credits per friend who stays</h3>
        <p className="sub">
          Invite a registered user by username. The 25 credits pay out after they have been here 7 days (the hold
          stops invite farming); if the invite turns out to be an alt or a merged account, the payout is reversed.
        </p>
        <div className="row-actions" style={{ marginTop: 8 }}>
          <input className="input" style={{ maxWidth: 240 }} placeholder="Their username" value={inviteName} onChange={(e) => setInviteName(e.target.value)} />
          <button
            className="btn"
            onClick={async () => {
              try {
                await api.inviteCreate(inviteName)
                setMsg(`Invite recorded for ${inviteName} — payout after the 7-day hold.`)
                setInviteName('')
                load()
              } catch (ex) {
                setMsg(ex instanceof Error ? ex.message : 'invite failed')
              }
            }}
          >
            Record invite
          </button>
        </div>
        {(st.invites_pending > 0 || st.invites_paid > 0) && (
          <p className="sub" style={{ marginTop: 8 }}>
            Your invites: {st.invites_pending} in the 7-day hold · {st.invites_paid} paid out (25 credits each).
          </p>
        )}
      </div>

      {msg && <p className="sub" role="status">{msg}</p>}

      <div className="card">
        <h3>Recent claims</h3>
        {st.claims.length === 0 ? (
          <p className="sub">No claims yet.</p>
        ) : (
          <table className="table">
            <thead><tr><th>When</th><th>Kind</th><th>Amount</th><th>State</th></tr></thead>
            <tbody>
              {st.claims.map((cl) => (
                <tr key={cl.id}>
                  <td>{new Date(cl.created_at).toLocaleString()}</td>
                  <td>{cl.type}</td>
                  <td className={cl.amount >= 0 ? 'pos' : 'neg'}>{cl.amount >= 0 ? '+' : ''}{cl.amount} {cl.currency}</td>
                  <td>{cl.state}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
    </>
  )
}

function AuditPage() {
  const [rows, setRows] = useState<{ id: number; action: string; detail: string; created_at: string }[]>([])
  useEffect(() => {
    api.audit().then((r) => setRows(r.audit)).catch(() => {})
  }, [])
  return (
    <div className="card">
      <h3>Activity (audit log)</h3>
      {rows.length === 0 && <p className="sub">No activity recorded yet.</p>}
      <table className="table">
        <thead><tr><th>When</th><th>Action</th><th>Detail</th></tr></thead>
        <tbody>
          {rows.map((r) => (
            <tr key={r.id}><td>{new Date(r.created_at).toLocaleString()}</td><td>{r.action}</td><td>{r.detail}</td></tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}
