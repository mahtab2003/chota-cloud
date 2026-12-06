import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { Boxes, Gift, Plus } from 'lucide-react'
import { api, type PlatformInfo, type PublicNode } from '../api'
import { useApp } from '../app/AppContext'
import { useToast } from '../app/Toasts'
import { EmptyState, PageHeader, StateBadge } from '../app/ui'
import Banners from '../components/Banners'
import {
  ActivityWidget, NodeStatusWidget, PackageWidget, QuickCreateWidget, RuntimeWidget,
  SupportWidget, WalletWidget, type FeedRow,
} from './dashboard/widgets'

// Re-exported for the test suite: the series builder lives in
// components/charts.tsx now (the Wallet page draws the trend).
export { balanceSeries } from '../components/charts'

const OPEN_TICKET_STATES = new Set(['open', 'awaiting_staff', 'awaiting_user'])

/** Dashboard (Design4 widgets): a balanced grid of modular
 * widgets — package/resources, runtime, wallet, quick create,
 * nodes, activity, support — plus the Discord link card and the
 * newest workloads. Each widget: one key visual, one action max.
 * Everything else lives on its own page. */
export default function DashboardPage() {
  const { account, pool, balances, workloads, runtime, ticketUnread, refresh } = useApp()
  const { toast } = useToast()
  const [discord, setDiscord] = useState('')
  const [busy, setBusy] = useState(false)
  const [feed, setFeed] = useState<FeedRow[]>([])
  const [platform, setPlatform] = useState<PlatformInfo | null>(null)
  const [openTickets, setOpenTickets] = useState<number | null>(null)

  useEffect(() => {
    let live = true
    ;(async () => {
      try {
        const a = await api.auditPaged(1, 5)
        if (live) setFeed((a.items ?? []) as FeedRow[])
      } catch {
        /* feed is a summary — the activity page has the full log */
      }
      try {
        const p = await api.platform()
        if (live) setPlatform(p)
      } catch {
        /* node widget shows its unavailable state */
      }
      try {
        const t = await api.tickets()
        if (live) setOpenTickets((t.tickets ?? []).filter((x) => OPEN_TICKET_STATES.has(x.status)).length)
      } catch {
        /* support widget shows its unavailable state */
      }
    })()
    return () => {
      live = false
    }
  }, [])

  if (!account) return null
  const recent = [...workloads].slice(-5).reverse()
  const nodes: PublicNode[] | null = platform ? platform.nodes ?? [] : null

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
        sub="Your pool, balances and servers at a glance."
        actions={
          <>
            <Link to="/claims" className="btn hide-on-mobile">
              <Gift size={16} aria-hidden="true" /> Claim tokens
            </Link>
            <Link to="/workloads/new" className="btn btn-primary hide-on-mobile">
              <Plus size={16} aria-hidden="true" /> New workload
            </Link>
          </>
        }
      />
      <Banners slot="dashboard" />

      <div className="dash-grid">
        <PackageWidget pool={pool} workloadCount={workloads.length} quota={platform?.max_workloads_per_account ?? 0} />
        <RuntimeWidget runtime={runtime} />
        <WalletWidget balances={balances} />
        <QuickCreateWidget />
        <NodeStatusWidget nodes={nodes} />
        <ActivityWidget feed={feed} />
        <SupportWidget openCount={openTickets} unread={ticketUnread} />

        <section className="card widget gw-md" aria-label="Discord">
          <div className="card-head">
            <div className="ch-main">
              <h3>Discord {account.discord_linked ? '— linked' : ''}</h3>
              <p className="sub">
                {account.discord_linked
                  ? 'Linked — the +1 GB RAM bonus is in your pool.'
                  : 'Link Discord to add +1 GB RAM to your pool. (Simulated link — the pool effect is real.)'}
              </p>
            </div>
          </div>
          {!account.discord_linked ? (
            <div className="row-actions w-action">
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
            <div className="row-actions w-action">
              <button type="button" className="btn" disabled={busy} onClick={unlink}>
                Unlink {account.discord_username}
              </button>
            </div>
          )}
        </section>

        <section className="card widget gw-md" aria-label="Recent workloads">
          <div className="card-head">
            <div className="ch-main">
              <h3>Recent workloads</h3>
            </div>
          </div>
          {workloads.length === 0 ? (
            <EmptyState
              icon={Boxes}
              title="No workloads yet"
              text="Create your first game server, sandbox or VM."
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
                      <td data-label="State">
                        <StateBadge state={w.state} />
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          <div className="w-action">
            <Link to="/workloads" className="btn btn-sm">
              View all
            </Link>
          </div>
        </section>
      </div>
    </>
  )
}
