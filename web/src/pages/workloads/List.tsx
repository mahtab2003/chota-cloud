import { useEffect, useMemo, useState } from 'react'
import { Link } from 'react-router-dom'
import { ArrowDown, ArrowUp, Boxes, CirclePause, Hourglass, Plus, Search } from 'lucide-react'
import { api, formatRuntime, type PlatformInfo, type Workload } from '../../api'
import { useApp } from '../../app/AppContext'
import { useToast } from '../../app/Toasts'
import { EmptyState, PageHeader, SkeletonRows, StateBadge, eur, fmtDate } from '../../app/ui'
import { PaginationControls, useServerPagination } from '../../app/pagination'
import Banners from '../../components/Banners'
import { Meter } from '../../components/PoolMeters'

type SortKey = 'name' | 'created' | 'size'
const KIND_FILTERS = [
  { id: 'all', label: 'All kinds' },
  { id: 'game', label: 'Game / app' },
  { id: 'container', label: 'Containers' },
  { id: 'vm', label: 'VMs' },
] as const

/** Notices that belong with a workload wherever it is listed:
 * queue position, limbo countdowns, Runtime hold, paid billing. */
export function WorkloadNotices({ w }: { w: Workload }) {
  return (
    <>
      {w.paid && (
        <p className="sub" data-testid="paid-billing" style={{ margin: '4px 0 0' }}>
          <b>{eur(w.price_cents ?? 0)} / month</b> from Funds
          {w.billing_state === 'active' && w.next_charge_at && <> · renews {fmtDate(w.next_charge_at)}</>}
          {w.billing_state === 'past_due' && (
            <>
              {' '}
              · <b>Payment failed — this workload is stopped and will be deleted
              {w.past_due_since ? ` on ${fmtDate(new Date(new Date(w.past_due_since).getTime() + 3 * 86400000).toISOString())}` : ' in 3 days'} unless Funds are topped up.</b>
            </>
          )}
          {w.billing_state === 'cancelled' && w.next_charge_at && (
            <>
              {' '}
              · <b>Renewal cancelled — runs until {fmtDate(w.next_charge_at)}, then it is deleted.</b>
            </>
          )}
        </p>
      )}
      {w.state === 'queued' && (
        <p className="sub icon-line" data-testid="queue-line" style={{ margin: '4px 0 0' }}>
          <Hourglass size={14} aria-hidden="true" />
          <span>
            In the start queue{w.queue_position ? <> — position <b>{w.queue_position}</b></> : ''}. It starts
            automatically when capacity frees; your pool reservation is already held.
          </span>
        </p>
      )}
      {w.kind === 'game' && !w.paid && w.state !== 'queued' && (w.idle_seconds ?? 0) > 0 && (
        <p className="sub" style={{ margin: '4px 0 0' }}>
          Idle {formatRuntime(w.idle_seconds ?? 0)}
          {w.state === 'parked' && w.hibernates_at
            ? <> — parked by the idle policy; hibernates {new Date(w.hibernates_at).toLocaleString()} unless started</>
            : w.state === 'hibernated' && w.deletes_at
              ? <> — hibernated; deleted {new Date(w.deletes_at).toLocaleString()} unless started</>
              : ' — idle game workloads are parked after 48h, hibernated, then deleted (idle policy)'}
        </p>
      )}
      {w.runtime_hold && (
        <p className="sub icon-line" style={{ margin: '4px 0 0' }}>
          <CirclePause size={14} aria-hidden="true" />
          <span>Held — Runtime is empty. Top up Runtime from the Wallet to restore it as it was left.</span>
        </p>
      )}
    </>
  )
}

export default function WorkloadListPage() {
  const { workloads, pool, refresh } = useApp()
  const { toast } = useToast()
  const [platform, setPlatform] = useState<PlatformInfo | null>(null)
  useEffect(() => {
    api.platform().then(setPlatform).catch(() => {})
  }, [])
  const [query, setQuery] = useState('')
  const [kind, setKind] = useState<string>('all')
  const [stateFilter, setStateFilter] = useState('')
  const [sortKey, setSortKey] = useState<SortKey>('created')
  const [sortDir, setSortDir] = useState<1 | -1>(-1)
  const [busyId, setBusyId] = useState<string | null>(null)

  const states = useMemo(() => [...new Set(workloads.map((w) => w.state))].sort(), [workloads])
  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase()
    const rows = workloads.filter(
      (w) =>
        (kind === 'all' || w.kind === kind) &&
        (!stateFilter || w.state === stateFilter) &&
        (!q || w.name.toLowerCase().includes(q) || w.id.toLowerCase().includes(q)),
    )
    const by: Record<SortKey, (a: Workload, b: Workload) => number> = {
      name: (a, b) => a.name.localeCompare(b.name),
      created: (a, b) => a.created_at.localeCompare(b.created_at),
      size: (a, b) => a.cpu_percent + a.ram_mb / 10 - (b.cpu_percent + b.ram_mb / 10),
    }
    return [...rows].sort((a, b) => by[sortKey](a, b) * sortDir)
  }, [workloads, query, kind, stateFilter, sortKey, sortDir])

  // Pagination is server-side (GET /api/workloads?page=&page_size=,
  // total drives the controls) for the plain list. Search / kind /
  // state filters and non-default sorts are panel-side concepts the
  // list endpoint does not take, so with any of them active the
  // page pages locally over the full list the shell already holds.
  const clientMode = query.trim() !== '' || kind !== 'all' || stateFilter !== '' || sortKey !== 'created' || sortDir !== -1
  const pager = useServerPagination<Workload>(
    async (page, pageSize) => {
      if (clientMode) {
        return {
          items: filtered.slice((page - 1) * pageSize, page * pageSize),
          total: filtered.length,
        }
      }
      const r = await api.workloadsPaged(page, pageSize)
      return { items: r.items, total: r.total }
    },
    [clientMode, query, kind, stateFilter, sortKey, sortDir, workloads],
    10,
  )

  const toggleSort = (k: SortKey) => {
    if (sortKey === k) setSortDir((d) => (d === 1 ? -1 : 1))
    else {
      setSortKey(k)
      setSortDir(1)
    }
  }
  const sortMark = (k: SortKey) =>
    sortKey === k ? (
      sortDir === 1 ? (
        <ArrowUp size={12} aria-hidden="true" />
      ) : (
        <ArrowDown size={12} aria-hidden="true" />
      )
    ) : null

  const act = async (w: Workload, fn: () => Promise<unknown>, ok: string) => {
    setBusyId(w.id)
    try {
      await fn()
      toast(ok)
      await refresh()
    } catch (ex) {
      toast(ex instanceof Error ? ex.message : 'action failed', 'error')
    } finally {
      setBusyId(null)
    }
  }

  return (
    <div data-testid="workloads-page" style={{ display: 'contents' }}>
      <PageHeader
        title="Workloads"
        actions={
          <Link to="/workloads/new" className="btn btn-primary hide-on-mobile">
            <Plus size={16} aria-hidden="true" /> New workload
          </Link>
        }
      />
      <Banners slot="start" />
      {pool && (
        <section className="card pool-band" data-testid="pool-band" aria-label="Package usage">
          <div className="pool-band-head">
            <h4 className="section-title">Package usage</h4>
            <span className="badge" data-testid="workload-quota">
              {platform && platform.max_workloads_per_account > 0
                ? `${workloads.length} / ${platform.max_workloads_per_account} workloads`
                : `${workloads.length} workload${workloads.length === 1 ? '' : 's'}`}
            </span>
          </div>
          <div className="pool-band-meters">
            <Meter label="CPU" used={pool.used_cpu_percent} total={pool.total_cpu_percent} unit="%" />
            <Meter label="Memory" used={pool.used_ram_mb} total={pool.total_ram_mb} unit="MB" />
            <Meter label="Disk" used={pool.used_disk_mb} total={pool.total_disk_mb} unit="MB" />
          </div>
        </section>
      )}
      {!pool ? (
        <SkeletonRows rows={5} />
      ) : workloads.length === 0 ? (
        <EmptyState
          icon={Boxes}
          title="No workloads yet"
          text="Create your first game server, container or VM."
          action={
            <Link to="/workloads/new" className="btn btn-primary hide-on-mobile">
              <Plus size={16} aria-hidden="true" /> Create workload
            </Link>
          }
        />
      ) : (
        <>
          <div className="filter-bar">
            <span className="search">
              <Search size={16} aria-hidden="true" />
              <input
                className="input"
                placeholder="Search by name…"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                aria-label="Search workloads"
              />
            </span>
            {KIND_FILTERS.map((k) => (
              <button
                key={k.id}
                type="button"
                className={`chip ${kind === k.id ? 'active' : ''}`}
                onClick={() => setKind(k.id)}
                aria-pressed={kind === k.id}
              >
                {k.label}
              </button>
            ))}
            <select
              className="select"
              style={{ width: 'auto' }}
              value={stateFilter}
              onChange={(e) => setStateFilter(e.target.value)}
              aria-label="Filter by state"
            >
              <option value="">All states</option>
              {states.map((s) => (
                <option key={s} value={s}>
                  {s.replace(/_/g, ' ')}
                </option>
              ))}
            </select>
          </div>
          {pager.total === 0 ? (
            <EmptyState
              icon={Search}
              title="Nothing matches"
              text="No workloads match the current search and filters."
              action={
                <button
                  type="button"
                  className="btn"
                  onClick={() => {
                    setQuery('')
                    setKind('all')
                    setStateFilter('')
                  }}
                >
                  Clear filters
                </button>
              }
            />
          ) : (
            <div className="table-wrap">
              <table className="table">
                <thead>
                  <tr>
                    <th className="sortable" onClick={() => toggleSort('name')} aria-sort={sortKey === 'name' ? (sortDir === 1 ? 'ascending' : 'descending') : undefined}>
                      Name {sortMark('name')}
                    </th>
                    <th>Kind</th>
                    <th className="sortable" onClick={() => toggleSort('size')}>
                      Size {sortMark('size')}
                    </th>
                    <th>State</th>
                    <th className="sortable" onClick={() => toggleSort('created')}>
                      Created {sortMark('created')}
                    </th>
                    <th aria-label="Actions" />
                  </tr>
                </thead>
                <tbody>
                  {pager.pageItems.map((w) => (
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
                        <WorkloadNotices w={w} />
                      </td>
                      <td data-label="Kind">{w.kind === 'game' ? 'Game / app' : w.kind === 'container' ? 'Container' : 'VM'}</td>
                      <td data-label="Size">
                        {w.cpu_percent}% CPU · {w.ram_mb} MB RAM · {w.disk_mb} MB disk
                        {w.kind === 'vm' && !w.paid ? ' (reserves 2×)' : ''}
                      </td>
                      <td data-label="State">
                        <StateBadge state={w.state} />
                      </td>
                      <td data-label="Created">{fmtDate(w.created_at)}</td>
                      <td data-label="Actions">
                        <div className="row-actions">
                          <button
                            type="button"
                            className="btn btn-sm"
                            disabled={busyId === w.id || !['stopped', 'parked', 'hibernated'].includes(w.state)}
                            onClick={() => act(w, () => api.startWorkload(w.id), `${w.name} started.`)}
                          >
                            Start
                          </button>
                          <button
                            type="button"
                            className="btn btn-sm"
                            disabled={busyId === w.id || (w.state !== 'running' && w.state !== 'queued')}
                            onClick={() => act(w, () => api.stopWorkload(w.id), w.state === 'queued' ? `${w.name} left the queue.` : `${w.name} stopped.`)}
                          >
                            {w.state === 'queued' ? 'Leave queue' : 'Stop'}
                          </button>
                          {w.paid && w.billing_state === 'active' && (
                            <button
                              type="button"
                              className="btn btn-sm"
                              disabled={busyId === w.id}
                              onClick={() => act(w, () => api.cancelWorkload(w.id), `Renewal cancelled for ${w.name}.`)}
                            >
                              Cancel renewal
                            </button>
                          )}
                          <button
                            type="button"
                            className="btn btn-sm btn-danger"
                            disabled={busyId === w.id || w.state === 'suspended'}
                            onClick={() => act(w, () => api.deleteWorkload(w.id), `${w.name} deleted.`)}
                          >
                            Delete
                          </button>
                        </div>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          <PaginationControls {...pager} />
        </>
      )}
      <Link to="/workloads/new" className="fab" aria-label="Create a new workload">
        <Plus size={20} aria-hidden="true" /> New
      </Link>
    </div>
  )
}
