import type { ReactNode } from 'react'
import { Link } from 'react-router-dom'
import {
  Activity, ArrowRight, Boxes, Clock3, Coins, Cpu, Gamepad2, KeyRound, MonitorSmartphone,
  Plus, Server, Ticket, Wallet, type LucideIcon,
} from 'lucide-react'
import { formatRuntime, type Pool, type PublicNode, type RuntimeStatus } from '../../api'
import { StateBadge, eur } from '../../app/ui'
import { HBars } from '../../components/charts'

/** Dashboard widgets (Design4): modular cards in a balanced
 * 12-column grid. Each widget carries ONE key visual and at most
 * ONE action; all data is real API data passed in by the page,
 * with honest empty states. */

function Widget({
  title, icon: Icon, action, children, className = '', testid,
}: {
  title: string
  icon: LucideIcon
  action?: ReactNode
  children: ReactNode
  className?: string
  testid?: string
}) {
  return (
    <section className={`card widget ${className}`} data-testid={testid} aria-label={title}>
      <div className="card-head">
        <div className="ch-main">
          <h3 style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
            <Icon size={17} aria-hidden="true" style={{ color: 'var(--muted)' }} /> {title}
          </h3>
        </div>
      </div>
      {children}
      {/* Fix pass: the widget action is a footer pinned to the
          bottom of the stretched card (.w-action margin-top:
          auto), never a header button — no card is a void with a
          lone button floating at the top. */}
      {action ? <div className="w-action">{action}</div> : null}
    </section>
  )
}

/** Package & resources: the pool meters + the workload quota. */
export function PackageWidget({ pool, workloadCount, quota }: { pool: Pool | null; workloadCount: number; quota: number }) {
  return (
    <Widget title="Package & resources" icon={Cpu} className="gw-lg" testid="dash-pool-chart">
      {pool ? (
        <>
          <HBars
            items={[
              { label: 'CPU', value: pool.used_cpu_percent, max: pool.total_cpu_percent, display: `${pool.used_cpu_percent} / ${pool.total_cpu_percent}%` },
              { label: 'Memory', value: pool.used_ram_mb, max: pool.total_ram_mb, display: `${pool.used_ram_mb} / ${pool.total_ram_mb} MB` },
              { label: 'Disk', value: pool.used_disk_mb, max: pool.total_disk_mb, display: `${pool.used_disk_mb} / ${pool.total_disk_mb} MB` },
            ]}
          />
          <p className="sub w-action" style={{ margin: 0 }}>
            {quota > 0 ? (
              <>Workloads: <b style={{ color: 'var(--text)' }}>{workloadCount} / {quota}</b> — the quota is enforced at creation.</>
            ) : (
              <>Workloads: <b style={{ color: 'var(--text)' }}>{workloadCount}</b> (no count quota set).</>
            )}
          </p>
        </>
      ) : (
        <p className="sub">Pool data unavailable.</p>
      )}
    </Widget>
  )
}

/** Runtime: the VPS-kind clock balance + burn, one top-up path. */
export function RuntimeWidget({ runtime }: { runtime: RuntimeStatus | null }) {
  return (
    <Widget
      title="Runtime"
      icon={Clock3}
      className="gw-sm"
      action={
        <Link to="/claims" className="btn btn-sm">
          Claim tokens
        </Link>
      }
    >
      {runtime ? (
        <>
          <div className="text-[28px] font-extrabold leading-[1.15] tracking-[-0.02em]">
            {formatRuntime(runtime.balance_seconds)}
          </div>
          <p className="sub" style={{ margin: '4px 0 0' }}>
            {runtime.vps_workloads > 0
              ? `${runtime.vps_workloads} workload(s) burning · ${formatRuntime(runtime.burn_seconds_per_hour)} per hour`
              : 'Containers and VMs burn Runtime while they run.'}
            {runtime.in_grace ? ' Runtime is empty — workloads are held in the grace window.' : ''}
          </p>
        </>
      ) : (
        <p className="sub">Runtime data unavailable.</p>
      )}
    </Widget>
  )
}

/** Wallet: the three balances, one conversion shortcut. */
export function WalletWidget({ balances }: { balances: Record<string, number> }) {
  const rows: [string, string][] = [
    ['Tokens', String(balances.tokens ?? 0)],
    ['Credits', String(balances.credits ?? 0)],
    ['Funds', eur(balances.funds ?? 0)],
  ]
  return (
    <Widget
      title="Wallet"
      icon={Wallet}
      className="gw-sm"
      action={
        <Link to="/wallet" className="btn btn-sm">
          Convert tokens
        </Link>
      }
    >
      <div className="kv-rows">
        {rows.map(([k, v]) => (
          <div className="kv-row" key={k} style={{ padding: '8px 0' }}>
            <span className="kv-k" style={{ flexBasis: 90 }}>{k}</span>
            <span className="kv-v" style={{ fontWeight: 500, fontSize: 'var(--fs-md)' }}>{v}</span>
          </div>
        ))}
      </div>
    </Widget>
  )
}

/** Quick create: kind shortcuts that deep-link the wizard rail. */
export function QuickCreateWidget() {
  const items: { to: string; label: string; icon: LucideIcon }[] = [
    { to: '/workloads/new?cat=games', label: 'Game server', icon: Gamepad2 },
    { to: '/workloads/new?cat=sandboxes', label: 'Sandbox (OS)', icon: MonitorSmartphone },
    { to: '/workloads/new?cat=databases', label: 'Database / app', icon: Server },
    { to: '/workloads/new?cat=machines', label: 'Virtual machine', icon: Boxes },
  ]
  return (
    <Widget title="Quick create" icon={Plus} className="gw-sm">
      <div className="qc-grid">
        {items.map((i) => (
          <Link key={i.to} to={i.to} className="qc-item">
            <i.icon size={16} aria-hidden="true" /> {i.label}
          </Link>
        ))}
      </div>
      <div className="w-action">
        <Link to="/workloads/new" className="btn btn-primary btn-sm">
          <Plus size={15} aria-hidden="true" /> New workload
        </Link>
      </div>
    </Widget>
  )
}

/** Node status: the platform's public node registry. */
export function NodeStatusWidget({ nodes }: { nodes: PublicNode[] | null }) {
  const online = (nodes ?? []).filter((n) => n.status === 'online').length
  return (
    <Widget
      title="Nodes"
      icon={Server}
      className="gw-sm"
      action={
        <Link to="/status" className="btn btn-sm">
          Status
        </Link>
      }
    >
      {nodes === null ? (
        <p className="sub">Node data unavailable.</p>
      ) : nodes.length === 0 ? (
        <p className="sub">No nodes registered yet.</p>
      ) : (
        <>
          <p className="sub" style={{ margin: '0 0 6px' }}>
            <b style={{ color: 'var(--text)' }}>{online} / {nodes.length}</b> online
          </p>
          {nodes.slice(0, 3).map((n) => (
            <div className="node-row" key={n.id}>
              <span className="nr-main">
                <span className="nr-name">{n.name}</span>
                <span className="sub"> · {n.driver}{n.location ? ` · ${n.location}` : ''}</span>
              </span>
              <StateBadge state={n.status} />
            </div>
          ))}
        </>
      )}
    </Widget>
  )
}

export interface FeedRow {
  id: number
  action: string
  detail: string
  created_at: string
}

export function feedIcon(action: string) {
  if (action.startsWith('workload')) return Boxes
  if (action.startsWith('claim')) return Coins
  if (action.startsWith('ticket')) return Ticket
  if (action.startsWith('wallet') || action.startsWith('ledger') || action.startsWith('convert')) return Wallet
  if (action.startsWith('auth') || action.startsWith('session')) return KeyRound
  return Activity
}

export function ago(iso: string): string {
  const s = Math.max(0, Math.floor((Date.now() - new Date(iso).getTime()) / 1000))
  if (s < 60) return 'just now'
  if (s < 3600) return `${Math.floor(s / 60)}m ago`
  if (s < 86400) return `${Math.floor(s / 3600)}h ago`
  return `${Math.floor(s / 86400)}d ago`
}

/** Recent activity: the five newest audit entries for the account. */
export function ActivityWidget({ feed }: { feed: FeedRow[] }) {
  return (
    <Widget
      title="Recent activity"
      icon={Activity}
      className="gw-lg"
      testid="dash-activity-feed"
      action={
        <Link to="/activity" className="btn btn-sm">
          View all <ArrowRight size={14} aria-hidden="true" />
        </Link>
      }
    >
      {feed.length === 0 ? (
        <p className="sub">Nothing recorded yet.</p>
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
    </Widget>
  )
}

/** Support: open ticket count + the one action (open a ticket). */
export function SupportWidget({ openCount, unread }: { openCount: number | null; unread: number }) {
  return (
    <Widget title="Support" icon={Ticket} className="gw-sm">
      {openCount === null ? (
        <p className="sub">Ticket data unavailable.</p>
      ) : (
        <>
          <div className="text-[28px] font-extrabold leading-[1.15] tracking-[-0.02em]">{openCount}</div>
          <p className="sub" style={{ margin: '4px 0 0' }}>
            open ticket{openCount === 1 ? '' : 's'}
            {unread > 0 ? ` · ${unread} unread repl${unread === 1 ? 'y' : 'ies'}` : ''}
          </p>
        </>
      )}
      <div className="w-action">
        <Link to="/tickets/new" className="btn btn-sm">
          <Plus size={15} aria-hidden="true" /> New ticket
        </Link>
      </div>
    </Widget>
  )
}
