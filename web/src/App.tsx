import { useCallback, useEffect, useState } from 'react'
import { api, engineLabel, formatRuntime, getToken, setToken, type Account, type BackupInfo, type NodeInfo, type Pool, type RuntimeStatus, type StandingEntry, type Suspension, type TemplateInfo, type VMTemplateInfo, type Workload } from './api'
import PoolMeters, { Meter } from './components/PoolMeters'

type Page = 'dashboard' | 'workloads' | 'wallet' | 'standing' | 'audit' | 'nodes'
const NAV: { id: Page; label: string; icon: string }[] = [
  { id: 'dashboard', label: 'Dashboard', icon: '▦' },
  { id: 'workloads', label: 'Workloads', icon: '⬢' },
  { id: 'wallet', label: 'Wallet', icon: '◈' },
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
            {account.username} · {account.role}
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
              <h3>Account suspended</h3>
              <p>
                {suspension.reason} — workloads are suspended. Automatic restore at{' '}
                {new Date(suspension.ends_at).toLocaleTimeString()} ({countdown}).
              </p>
            </div>
          )}
          {page === 'dashboard' && (
            <Dashboard pool={pool} balances={balances} workloads={workloads} account={account} refresh={refresh} go={setPage} />
          )}
          {page === 'workloads' && <WorkloadsPage workloads={workloads} refresh={refresh} suspended={!!suspension} />}
          {page === 'wallet' && <WalletPage runtime={runtime} refresh={refresh} />}
          {page === 'standing' && <StandingPage />}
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

export function WorkloadsPage({ workloads, refresh, suspended }: { workloads: Workload[]; refresh: () => void; suspended: boolean }) {
  const [name, setName] = useState('')
  const [kind, setKind] = useState('container')
  const [driver, setDriver] = useState('auto')
  const [cpu, setCpu] = useState(25)
  const [ram, setRam] = useState(256)
  const [disk, setDisk] = useState(1024)
  const [err, setErr] = useState('')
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
        </div>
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
          disabled={suspended}
          onClick={() => act(() => api.createWorkload({
            name, kind, cpu_percent: cpu, ram_mb: ram, disk_mb: disk,
            driver: driver !== 'auto' ? driver : undefined,
            template_id: kind === 'game' && templateId ? templateId : kind === 'vm' && vmTemplateId ? vmTemplateId : undefined,
            ci_user: kind === 'vm' && ciUser ? ciUser : undefined,
            ci_password: kind === 'vm' && ciPassword ? ciPassword : undefined,
            ssh_keys: kind === 'vm' && sshKeys ? sshKeys : undefined,
          }))}
        >
          Create
        </button>
        {suspended && <p className="sub" style={{ marginTop: 8 }}>Creation is blocked while the account is suspended.</p>}
      </div>

      <div className="cards">
        {workloads.map((w) => (
          <div className="card" key={w.id}>
            <h3>{w.name} <span className={`badge ${w.state}`}>{w.state}</span></h3>
            <p className="sub">
              {w.kind} · {w.cpu_percent}% CPU · {w.ram_mb} MB RAM · {w.disk_mb} MB disk
              {w.kind === 'vm' ? ' (reserves 2×)' : ''}
            </p>
            <p className="sub">
              <span className="badge">{engineLabel(w)}</span>
              {w.provider_id ? ` · ${w.provider_id}` : ''}
            </p>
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
            {w.kind === 'game' && w.state !== 'queued' && (w.idle_seconds ?? 0) > 0 && (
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
            </div>
            {w.kind === 'game' ? (
              <BackupsSection workload={w} />
            ) : (
              <p className="sub" style={{ marginTop: 10 }}>
                Backups are not included for containers/VMs on the free tier — snapshots are a paid add-on.
              </p>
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

function WalletPage({ runtime, refresh }: { runtime: RuntimeStatus | null; refresh: () => void }) {
  const [data, setData] = useState<{ balances: Record<string, number>; entries: { id: number; currency: string; amount: number; reason: string; created_at: string }[] } | null>(null)
  const [topTokens, setTopTokens] = useState(1)
  const [topMsg, setTopMsg] = useState('')
  useEffect(() => {
    api.wallet().then(setData).catch(() => {})
  }, [])
  if (!data) return <div className="card">Loading wallet…</div>
  return (
    <>
      <div className="stat-grid">
        <div className="stat"><div className="k">Credits</div><div className="v">{data.balances.credits ?? 0}</div><div className="s">permanent resources</div></div>
        <div className="stat"><div className="k">Tokens</div><div className="v">{data.balances.tokens ?? 0}</div><div className="s">runtime & membership</div></div>
        <div className="stat"><div className="k">Funds</div><div className="v">€{((data.balances.funds ?? 0) / 100).toFixed(2)}</div><div className="s">paid workloads</div></div>
      </div>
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

function StandingPage() {
  const [data, setData] = useState<{ standing: StandingEntry[]; active_suspension: Suspension | null } | null>(null)
  useEffect(() => {
    api.standing().then(setData).catch(() => {})
  }, [])
  if (!data) return <div className="card">Loading standing…</div>
  return (
    <div className="card">
      <h3>Account standing</h3>
      {data.active_suspension ? (
        <p className="sub">Currently suspended: {data.active_suspension.reason} (until {new Date(data.active_suspension.ends_at).toLocaleString()})</p>
      ) : (
        <p className="sub">All good — no active suspension.</p>
      )}
      {data.standing.map((e) => (
        <p className="sub" key={e.id} style={{ marginTop: 8 }}>
          <span className="badge">{e.kind}</span> {e.reason} — {new Date(e.created_at).toLocaleString()}
        </p>
      ))}
    </div>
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
