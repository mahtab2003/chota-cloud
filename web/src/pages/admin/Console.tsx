import { useCallback, useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { Boxes, Server, Ticket, Users, Wallet } from 'lucide-react'
import { api, type AdminAccountRow, type PlatformStats, type TicketInfo } from '../../api'
import { useToast } from '../../app/Toasts'
import { LoadingState, PageHeader, Stat, eur, fmtDateTime } from '../../app/ui'
import { PaginationControls, useServerPagination } from '../../app/pagination'
import { TicketStatusBadge, categoryLabel } from '../tickets/shared'

/** Admin console (redesign): platform stats, the account overview
 * (paginated) with suspend / restore / clear-review actions — real
 * updates through the existing admin endpoints — the ticket queue
 * (threads open on the ticket detail page), and the grants form.
 * Audit, nodes, settings, providers and roles have their own
 * pages in the admin nav. */
export default function AdminConsolePage() {
  const { toast } = useToast()
  const [stats, setStats] = useState<PlatformStats | null>(null)
  const [tab, setTab] = useState<'accounts' | 'tickets' | 'grants'>('accounts')
  const [busy, setBusy] = useState(false)
  // Grants form.
  const [gUser, setGUser] = useState('')
  const [gCurrency, setGCurrency] = useState('tokens')
  const [gAmount, setGAmount] = useState(500)
  const [gReason, setGReason] = useState('')
  // Ticket queue filter (server-side status + pagination).
  const [qStatus, setQStatus] = useState('')
  // Create-account form + role catalogue.
  const [roleNames, setRoleNames] = useState<string[]>(['user', 'admin'])
  const [nUser, setNUser] = useState('')
  const [nPass, setNPass] = useState('')
  const [nRole, setNRole] = useState('user')
  const [createError, setCreateError] = useState('')
  const [confirmDeleteId, setConfirmDeleteId] = useState<string | null>(null)

  useEffect(() => {
    api
      .adminRoles()
      .then((r) => {
        if (r.roles.length > 0) setRoleNames(r.roles.map((x) => x.name))
      })
      .catch(() => {})
  }, [])

  // Accounts: server-side pagination over /api/admin/overview.
  const accountsPager = useServerPagination<AdminAccountRow>(async (page, pageSize) => {
    const r = await api.adminOverviewPaged(page, pageSize)
    setStats(r.stats)
    return { items: r.accounts, total: r.total }
  }, [])
  const accounts = accountsPager.pageItems
  const reloadAccounts = accountsPager.reload
  const loadOverview = useCallback(() => reloadAccounts(), [reloadAccounts])

  // Ticket queue: server-side status filter + pagination.
  const queuePager = useServerPagination<TicketInfo>(
    async (page, pageSize) => {
      const r = await api.adminTickets(qStatus || undefined, page, pageSize)
      return { items: r.tickets, total: r.total ?? r.tickets.length }
    },
    [qStatus, tab],
  )
  const queue = queuePager.pageItems

  const act = async (fn: () => Promise<unknown>, ok: string) => {
    setBusy(true)
    try {
      await fn()
      toast(ok)
      loadOverview()
    } catch (ex) {
      toast(ex instanceof Error ? ex.message : 'failed', 'error')
    } finally {
      setBusy(false)
    }
  }

  if (!stats) return <LoadingState label="Loading admin console…" />

  return (
    <div data-testid="admin-page">
      <PageHeader
        title="Admin console"
        sub="Platform overview and account operations. Every action here posts to the audit log with your admin id as the actor."
      />
      <div className="stat-grid">
        <Stat
          icon={Users}
          label="Accounts"
          value={stats.accounts}
          sub={`${stats.admins} admin(s) · ${stats.suspended_accounts} suspended`}
        />
        <Stat
          icon={Boxes}
          label="Workloads"
          value={Object.values(stats.workloads_by_state).reduce((a, b) => a + b, 0)}
          sub={`${stats.workloads_by_state.running ?? 0} running · ${stats.workloads_by_kind.game ?? 0} game · ${stats.workloads_by_kind.container ?? 0} container · ${stats.workloads_by_kind.vm ?? 0} VM`}
        />
        <Stat icon={Server} label="Nodes" value={`${stats.nodes_online}/${stats.nodes_total}`} sub="online / registered" />
        <Stat icon={Ticket} label="Open tickets" value={stats.open_tickets} sub="awaiting resolution" />
        <Stat
          icon={Wallet}
          label="Ledger (net)"
          value={stats.ledger_entries}
          sub={`entries · Cr ${stats.ledger_totals.credits ?? 0} · Tok ${stats.ledger_totals.tokens ?? 0} · Funds ${eur(stats.ledger_totals.funds ?? 0)}`}
        />
      </div>

      <div className="tabs" role="tablist" aria-label="Admin sections">
        {(
          [
            ['accounts', 'Accounts'],
            ['tickets', 'Ticket queue'],
            ['grants', 'Grants'],
          ] as const
        ).map(([t, label]) => (
          <button
            key={t}
            role="tab"
            aria-selected={tab === t}
            type="button"
            className="btn btn-sm"
            onClick={() => setTab(t)}
          >
            {label}
          </button>
        ))}
      </div>

      {tab === 'accounts' && (
        <>
        <div className="card">
          <div className="card-head">
            <div className="ch-main">
              <h3>Create account</h3>
              <p className="sub">Creates an account directly with the chosen role (POST /api/admin/accounts). The password is set once here and never shown again.</p>
            </div>
          </div>
          <form
            onSubmit={async (e) => {
              e.preventDefault()
              setBusy(true)
              setCreateError('')
              try {
                await api.adminCreateAccount({ username: nUser, password: nPass, role: nRole })
                toast(`Account ${nUser} created with role ${nRole}.`)
                setNUser('')
                setNPass('')
                loadOverview()
              } catch (ex) {
                setCreateError(ex instanceof Error ? ex.message : 'create failed')
              } finally {
                setBusy(false)
              }
            }}
          >
            <div className="form-grid">
              <label className="field">
                <span className="field-label">Username</span>
                <input className="input" value={nUser} onChange={(e) => setNUser(e.target.value)} required autoComplete="off" />
              </label>
              <label className="field">
                <span className="field-label">Password</span>
                <input className="input" type="password" value={nPass} onChange={(e) => setNPass(e.target.value)} required autoComplete="new-password" />
              </label>
              <label className="field">
                <span className="field-label">Role</span>
                <select className="select" value={nRole} onChange={(e) => setNRole(e.target.value)} aria-label="New account role">
                  {roleNames.map((r) => (
                    <option key={r} value={r}>
                      {r}
                    </option>
                  ))}
                </select>
              </label>
            </div>
            {createError && (
              <p className="field-error" role="alert" style={{ marginTop: 10 }}>{createError}</p>
            )}
            <div className="row-actions" style={{ marginTop: 12 }}>
              <button className="btn btn-primary" type="submit" disabled={busy}>
                Create account
              </button>
            </div>
          </form>
        </div>
        <div className="card">
          <div className="card-head">
            <div className="ch-main">
              <h3>Accounts</h3>
              <p className="sub">Pool usage and balances use the same read model the user sees.</p>
            </div>
          </div>
          <div className="table-wrap table-plain tall">
            <table className="table">
              <thead>
                <tr>
                  <th>User</th>
                  <th>Tier</th>
                  <th>Pool used</th>
                  <th>Balances</th>
                  <th>State</th>
                  <th>Actions</th>
                </tr>
              </thead>
              <tbody>
                {accountsPager.pageItems.map((r) => (
                  <tr key={r.id}>
                    <td data-label="User" className="cell-main">
                      <b>{r.username}</b> <span className="badge">{r.role}</span>
                      {r.discord_linked ? ' · Discord' : ''}
                    </td>
                    <td data-label="Tier">
                      {r.tier}
                      {r.review_state ? ` · ${r.review_state}` : ''}
                    </td>
                    <td data-label="Pool used">
                      {r.pool
                        ? `${r.pool.used_cpu_percent}/${r.pool.total_cpu_percent}% CPU · ${r.pool.used_ram_mb}/${r.pool.total_ram_mb} MB · ${r.pool.used_disk_mb}/${r.pool.total_disk_mb} MB`
                        : '–'}
                    </td>
                    <td data-label="Balances">
                      Cr {r.balances.credits ?? 0} · Tok {r.balances.tokens ?? 0} · {eur(r.balances.funds ?? 0)}
                    </td>
                    <td data-label="State">
                      {r.suspended ? (
                        <span className="badge suspended">
                          <span className="dot" aria-hidden="true" />
                          suspended L{r.suspension_level}
                        </span>
                      ) : (
                        <span className="badge running">
                          <span className="dot" aria-hidden="true" />
                          active
                        </span>
                      )}{' '}
                      · {r.workloads} workload(s) · {r.open_tickets} open ticket(s)
                    </td>
                    <td data-label="Actions">
                      <div className="row-actions">
                        <select
                          className="select"
                          style={{ width: 'auto', minHeight: 30, padding: '2px 26px 2px 8px' }}
                          value={r.role}
                          disabled={busy}
                          aria-label={`Role for ${r.username}`}
                          onChange={(e) =>
                            act(() => api.adminSetAccountRole(r.id, e.target.value), `${r.username} is now ${e.target.value}`)
                          }
                        >
                          {roleNames.includes(r.role) ? roleNames.map((name) => (
                            <option key={name} value={name}>
                              {name}
                            </option>
                          )) : (
                            <>
                              <option value={r.role}>{r.role}</option>
                              {roleNames.map((name) => (
                                <option key={name} value={name}>
                                  {name}
                                </option>
                              ))}
                            </>
                          )}
                        </select>
                        {!r.suspended && r.role !== 'admin' && (
                          <button
                            type="button"
                            className="btn btn-sm btn-danger"
                            disabled={busy}
                            onClick={() =>
                              act(() => api.adminFlag(r.id, 'suspended by admin from console'), `${r.username} suspended (level 1, 1 hour)`)
                            }
                          >
                            Suspend
                          </button>
                        )}
                        {r.suspended && (
                          <button
                            type="button"
                            className="btn btn-sm"
                            disabled={busy}
                            onClick={() => act(() => api.adminLift(r.id), `${r.username} restored`)}
                          >
                            Restore
                          </button>
                        )}
                        {r.review_state === 'review' && (
                          <button
                            type="button"
                            className="btn btn-sm"
                            disabled={busy}
                            onClick={() => act(() => api.adminReview(r.id, 'clear'), `${r.username} review cleared`)}
                          >
                            Clear review
                          </button>
                        )}
                        {confirmDeleteId === r.id ? (
                          <>
                            <button
                              type="button"
                              className="btn btn-sm btn-danger"
                              disabled={busy}
                              onClick={() =>
                                act(async () => {
                                  await api.adminDeleteAccount(r.id)
                                  setConfirmDeleteId(null)
                                }, `${r.username} deleted`)
                              }
                            >
                              Confirm delete
                            </button>
                            <button type="button" className="btn btn-sm" disabled={busy} onClick={() => setConfirmDeleteId(null)}>
                              Cancel
                            </button>
                          </>
                        ) : (
                          <button type="button" className="btn btn-sm btn-danger" disabled={busy} onClick={() => setConfirmDeleteId(r.id)}>
                            Delete
                          </button>
                        )}
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <div style={{ marginTop: 10 }}>
            <PaginationControls {...accountsPager} />
          </div>
        </div>
        </>
      )}

      {tab === 'tickets' && (
        <div className="card">
          <div className="card-head">
            <div className="ch-main">
              <h3>Ticket queue</h3>
              <p className="sub">Open a ticket to read and reply in its thread.</p>
            </div>
            <select
              className="select"
              style={{ width: 'auto' }}
              value={qStatus}
              onChange={(e) => setQStatus(e.target.value)}
              aria-label="Status filter"
            >
              <option value="">All statuses</option>
              {['open', 'awaiting_staff', 'awaiting_user', 'resolved', 'closed'].map((s) => (
                <option key={s} value={s}>
                  {s.replace(/_/g, ' ')}
                </option>
              ))}
            </select>
          </div>
          {queue.length === 0 ? (
            <p className="sub">No tickets in this view.</p>
          ) : (
            <>
              <div className="table-wrap table-plain">
                <table className="table">
                  <thead>
                    <tr>
                      <th>Subject</th>
                      <th>From</th>
                      <th>Category</th>
                      <th>Status</th>
                      <th>Updated</th>
                    </tr>
                  </thead>
                  <tbody>
                    {queuePager.pageItems.map((t) => (
                      <tr key={t.id}>
                        <td data-label="Subject" className="cell-main">
                          <Link className="row-link" to={`/tickets/${t.id}`}>
                            {t.subject}
                          </Link>
                          {t.unread_count > 0 && (
                            <span className="nav-badge" style={{ marginLeft: 8 }}>
                              {t.unread_count} new
                            </span>
                          )}
                        </td>
                        <td data-label="From">{t.owner_username}</td>
                        <td data-label="Category">{categoryLabel(t.category)}</td>
                        <td data-label="Status">
                          <TicketStatusBadge status={t.status} />
                        </td>
                        <td data-label="Updated">{fmtDateTime(t.updated_at)}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
              <div style={{ marginTop: 10 }}>
                <PaginationControls {...queuePager} />
              </div>
            </>
          )}
        </div>
      )}

      {tab === 'grants' && (
        <div className="card">
          <div className="card-head">
            <div className="ch-main">
              <h3>Grant currency</h3>
              <p className="sub">
                Posts to the append-only ledger with your admin id as the actor — the grant appears in the audit log
                and the user's wallet history. Idempotency keys make a retried grant safe.
              </p>
            </div>
          </div>
          <form
            onSubmit={(e) => {
              e.preventDefault()
              act(
                () =>
                  api.adminGrant({
                    username: gUser,
                    currency: gCurrency,
                    amount: gAmount,
                    reason: gReason,
                    idempotency_key: `ui-grant-${Date.now()}`,
                  }),
                `Granted ${gAmount} ${gCurrency} to ${gUser}`,
              )
            }}
          >
            <div className="form-grid">
              <label className="field">
                <span className="field-label">Username</span>
                <input className="input" value={gUser} onChange={(e) => setGUser(e.target.value)} required />
              </label>
              <label className="field">
                <span className="field-label">Currency</span>
                <select className="select" value={gCurrency} onChange={(e) => setGCurrency(e.target.value)}>
                  <option value="credits">Credits</option>
                  <option value="tokens">Tokens</option>
                  <option value="funds">Funds (EUR cents)</option>
                </select>
              </label>
              <label className="field">
                <span className="field-label">Amount</span>
                <input className="input" type="number" value={gAmount} onChange={(e) => setGAmount(Number(e.target.value))} required />
              </label>
              <label className="field">
                <span className="field-label">Reason</span>
                <input className="input" value={gReason} onChange={(e) => setGReason(e.target.value)} required />
              </label>
            </div>
            <div className="row-actions" style={{ marginTop: 12 }}>
              <button className="btn btn-primary" type="submit" disabled={busy}>
                Post grant
              </button>
            </div>
          </form>
        </div>
      )}
    </div>
  )
}
