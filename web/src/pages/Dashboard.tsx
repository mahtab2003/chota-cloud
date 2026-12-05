import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { Activity, ArrowRight, Boxes, Coins, Cpu, Gift, KeyRound, MemoryStick, Plus, Ticket, Wallet } from 'lucide-react'
import { api, type LedgerEntry } from '../api'
import { useApp } from '../app/AppContext'
import { useToast } from '../app/Toasts'
import { EmptyState, PageHeader, StateBadge, Stat, eur } from '../app/ui'
import Banners from '../components/Banners'
import { Donut, HBars, Sparkline, stateColor } from '../components/charts'

interface FeedRow {
  id: number
  action: string
  detail: string
  created_at: string
}

function feedIcon(action: string) {
  if (action.startsWith('workload')) return Boxes
  if (action.startsWith('claim')) return Gift
  if (action.startsWith('ticket')) return Ticket
  if (action.startsWith('wallet') || action.startsWith('ledger') || action.startsWith('convert')) return Wallet
  if (action.startsWith('auth') || action.startsWith('session')) return KeyRound
  return Activity
}

function ago(iso: string): string {
  const s = Math.max(0, Math.floor((Date.now() - new Date(iso).getTime()) / 1000))
  if (s < 60) return 'just now'
  if (s < 3600) return `${Math.floor(s / 60)}m ago`
  if (s < 86400) return `${Math.floor(s / 3600)}h ago`
  return `${Math.floor(s / 86400)}d ago`
}

/** Cumulative balance series for one currency from ledger entries
 * (entries arrive newest-first; the series walks oldest -> newest,
 * anchored so the last point equals the current balance). */
export function balanceSeries(entries: LedgerEntry[], currency: string, current: number): number[] {
  const rows = entries
    .filter((e) => e.currency === currency)
    .slice()
    .sort((a, b) => new Date(a.created_at).getTime() - new Date(b.created_at).getTime())
  if (rows.length === 0) return []
  let bal = current - rows.reduce((a, e) => a + e.amount, 0)
  return rows.map((e) => (bal += e.amount))
}

/** Dashboard (redesign): pool/balance stats, the Discord link card
 * (Phase 1 simulation — the pool effect is real), and a recent
 * workloads table linking into the new detail pages. */
export default function DashboardPage() {
  const { account, pool, balances, workloads, refresh } = useApp()
  const { toast } = useToast()
  const [discord, setDiscord] = useState('')
  const [busy, setBusy] = useState(false)
  const [entries, setEntries] = useState<LedgerEntry[]>([])
  const [feed, setFeed] = useState<FeedRow[]>([])

  useEffect(() => {
    let live = true
    ;(async () => {
      try {
        const w = await api.wallet()
        if (live) setEntries(w.entries ?? [])
      } catch {
        /* chart is decorative — the wallet page has the real table */
      }
      try {
        const a = await api.auditPaged(1, 6)
        if (live) setFeed((a.items ?? []) as FeedRow[])
      } catch {
        /* feed is decorative — the activity page has the full log */
      }
    })()
    return () => {
      live = false
    }
  }, [])

  if (!account) return null
  const running = workloads.filter((w) => w.state === 'running').length
  const recent = [...workloads].slice(-5).reverse()
  const byState = new Map<string, number>()
  for (const w of workloads) byState.set(w.state, (byState.get(w.state) ?? 0) + 1)
  const stateSegments = [...byState.entries()]
    .map(([state, value]) => ({ label: state.replace(/_/g, ' '), value, color: stateColor(state) }))
    .sort((a, b) => b.value - a.value)
  const tokenSeries = balanceSeries(entries, 'tokens', balances.tokens ?? 0)

  const link = async () => {
    setBusy(true)
    try {
      await api.linkDiscord(discord)
      toast('Discord linked — +1 GB RAM added to your pool.')
      await refresh()
    } catch (ex) {
      toast(ex instanceof Error ? ex.message : 'link failed', 'error')
    } finally {
      setBusy(false)
    }
  }
  const unlink = async () => {
    setBusy(true)
    try {
      await api.unlinkDiscord()
      toast('Discord unlinked — RAM bonus removed.', 'info')
      await refresh()
    } catch (ex) {
      toast(ex instanceof Error ? ex.message : 'unlink failed', 'error')
    } finally {
      setBusy(false)
    }
  }

  return (
    <>
      <PageHeader
        title={`Welcome back, ${account.username}`}
        sub="Everything draws from the one pool in the sidebar — game servers, containers and VMs alike."
        actions={
          <Link to="/workloads/new" className="btn btn-primary">
            <Plus size={16} aria-hidden="true" /> New workload
          </Link>
        }
      />
      <Banners slot="dashboard" />
      <div className="stat-grid">
        <Stat icon={Boxes} label="Workloads" value={workloads.length} sub={`${running} running`} />
        <Stat icon={Cpu} label="CPU free" value={`${pool?.free_cpu_percent ?? '–'}%`} sub={`of ${pool?.total_cpu_percent ?? '–'}% total`} />
        <Stat icon={MemoryStick} label="Memory free" value={`${pool?.free_ram_mb ?? '–'} MB`} sub={`of ${pool?.total_ram_mb ?? '–'} MB total`} />
        <Stat
          icon={Coins}
          label="Tokens"
          value={balances.tokens ?? 0}
          sub={`Credits ${balances.credits ?? 0} · Funds ${eur(balances.funds ?? 0)}`}
        />
      </div>

      <div className="grid-2">
        <div className="card" data-testid="dash-pool-chart">
          <div className="card-head">
            <div className="ch-main">
              <h3>Pool usage</h3>
              <p className="sub">How much of your shared pool is reserved right now.</p>
            </div>
          </div>
          {pool ? (
            <HBars
              items={[
                { label: 'CPU', value: pool.used_cpu_percent, max: pool.total_cpu_percent, display: `${pool.used_cpu_percent} / ${pool.total_cpu_percent}%` },
                { label: 'Memory', value: pool.used_ram_mb, max: pool.total_ram_mb, display: `${pool.used_ram_mb} / ${pool.total_ram_mb} MB` },
                { label: 'Disk', value: pool.used_disk_mb, max: pool.total_disk_mb, display: `${pool.used_disk_mb} / ${pool.total_disk_mb} MB` },
              ]}
            />
          ) : (
            <p className="sub">Pool data unavailable.</p>
          )}
        </div>

        <div className="card" data-testid="dash-state-chart">
          <div className="card-head">
            <div className="ch-main">
              <h3>Workloads by state</h3>
              <p className="sub">Every workload you own, grouped by its current state.</p>
            </div>
          </div>
          {workloads.length === 0 ? (
            <p className="sub">No workloads yet — the breakdown appears with your first server.</p>
          ) : (
            <div style={{ display: 'flex', gap: 18, alignItems: 'center', flexWrap: 'wrap' }}>
              <Donut segments={stateSegments} centerValue={String(workloads.length)} centerLabel="workloads" />
              <div className="chart-legend" style={{ flex: 1, minWidth: 130 }}>
                {stateSegments.map((s) => (
                  <div className="li" key={s.label}>
                    <span className="sw" style={{ background: s.color }} aria-hidden="true" />
                    {s.label}
                    <b>{s.value}</b>
                  </div>
                ))}
              </div>
            </div>
          )}
        </div>

        <div className="card" data-testid="dash-wallet-chart">
          <div className="card-head">
            <div className="ch-main">
              <h3>Token balance trend</h3>
              <p className="sub">Your token balance across your recent ledger history.</p>
            </div>
            <Link to="/wallet" className="btn btn-sm">
              Wallet <ArrowRight size={14} aria-hidden="true" />
            </Link>
          </div>
          {tokenSeries.length >= 2 ? (
            <>
              <Sparkline points={tokenSeries} label={`Token balance trend, currently ${balances.tokens ?? 0} tokens`} />
              <p className="sub" style={{ marginTop: 8 }}>
                Now <b style={{ color: 'var(--text)' }}>{balances.tokens ?? 0} tokens</b> · {tokenSeries.length} ledger movements
              </p>
            </>
          ) : (
            <p className="sub">Not enough token history yet — claims, purchases and conversions will draw this trend.</p>
          )}
        </div>

        <div className="card" data-testid="dash-activity-feed">
          <div className="card-head">
            <div className="ch-main">
              <h3>Recent activity</h3>
              <p className="sub">The latest actions recorded on your account.</p>
            </div>
            <Link to="/activity" className="btn btn-sm">
              View all <ArrowRight size={14} aria-hidden="true" />
            </Link>
          </div>
          {feed.length === 0 ? (
            <p className="sub">Nothing recorded yet — creates, claims and purchases will show up here.</p>
          ) : (
            <div className="feed">
              {feed.map((r) => {
                const Icon = feedIcon(r.action)
                return (
                  <div className="feed-item" key={r.id}>
                    <span className="fi-icon">
                      <Icon size={15} aria-hidden="true" />
                    </span>
                    <div className="fi-main">
                      <span className="fi-action">{r.action.replace(/[._]/g, ' ')}</span>
                      {r.detail && <div className="fi-detail">{r.detail}</div>}
                    </div>
                    <span className="fi-when">{ago(r.created_at)}</span>
                  </div>
                )
              })}
            </div>
          )}
        </div>
      </div>

      <div className="card">
        <div className="card-head">
          <div className="ch-main">
            <h3>Discord link {account.discord_linked ? '— active (+1 GB RAM)' : ''}</h3>
            <p className="sub">
              Linking Discord adds +1 GB RAM to your pool. (Simulated OAuth — no real Discord app exists yet; the
              pool effect is real.)
            </p>
          </div>
        </div>
        {!account.discord_linked ? (
          <div className="row-actions">
            <input
              className="input"
              style={{ maxWidth: 260 }}
              placeholder="Discord username"
              value={discord}
              onChange={(e) => setDiscord(e.target.value)}
              aria-label="Discord username"
            />
            <button type="button" className="btn btn-primary" disabled={busy} onClick={link}>
              Link Discord
            </button>
          </div>
        ) : (
          <div className="row-actions">
            <button type="button" className="btn" disabled={busy} onClick={unlink}>
              Unlink {account.discord_username}
            </button>
          </div>
        )}
      </div>

      <div className="card">
        <div className="card-head">
          <div className="ch-main">
            <h3>Recent workloads</h3>
            <p className="sub">Your newest workloads across all kinds.</p>
          </div>
          <Link to="/workloads" className="btn btn-sm">
            View all
          </Link>
        </div>
        {workloads.length === 0 ? (
          <EmptyState
            icon={Boxes}
            title="No workloads yet"
            text="Create your first workload — it spends from the same pool you see in the sidebar."
            action={
              <Link to="/workloads/new" className="btn btn-primary">
                <Plus size={16} aria-hidden="true" /> Create workload
              </Link>
            }
          />
        ) : (
          <div className="table-wrap table-plain">
            <table className="table">
              <thead>
                <tr>
                  <th>Name</th>
                  <th>Kind</th>
                  <th>Size</th>
                  <th>State</th>
                </tr>
              </thead>
              <tbody>
                {recent.map((w) => (
                  <tr key={w.id}>
                    <td data-label="Name" className="cell-main">
                      <Link className="row-link" to={`/workloads/${w.id}`}>
                        {w.name}
                      </Link>
                      {w.paid && (
                        <>
                          {' '}
                          <span className="badge" data-testid="paid-badge">Paid</span>
                        </>
                      )}
                    </td>
                    <td data-label="Kind">{w.kind}</td>
                    <td data-label="Size">
                      {w.cpu_percent}% CPU · {w.ram_mb} MB · {w.disk_mb} MB
                    </td>
                    <td data-label="State">
                      <StateBadge state={w.state} />
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </>
  )
}
