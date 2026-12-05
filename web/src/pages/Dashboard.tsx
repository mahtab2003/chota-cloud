import { useState } from 'react'
import { Link } from 'react-router-dom'
import { Boxes, Coins, Cpu, MemoryStick, Plus } from 'lucide-react'
import { api } from '../api'
import { useApp } from '../app/AppContext'
import { useToast } from '../app/Toasts'
import { EmptyState, PageHeader, StateBadge, Stat, eur } from '../app/ui'
import Banners from '../components/Banners'

/** Dashboard (redesign): pool/balance stats, the Discord link card
 * (Phase 1 simulation — the pool effect is real), and a recent
 * workloads table linking into the new detail pages. */
export default function DashboardPage() {
  const { account, pool, balances, workloads, refresh } = useApp()
  const { toast } = useToast()
  const [discord, setDiscord] = useState('')
  const [busy, setBusy] = useState(false)
  if (!account) return null
  const running = workloads.filter((w) => w.state === 'running').length
  const recent = [...workloads].slice(-5).reverse()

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
