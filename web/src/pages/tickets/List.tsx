import { useCallback, useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { Plus, Ticket } from 'lucide-react'
import { api, type TicketInfo } from '../../api'
import { EmptyState, ErrorState, PageHeader, SkeletonRows, fmtDateTime } from '../../app/ui'
import { PaginationControls, usePagination } from '../../app/pagination'
import { TicketStatusBadge, categoryLabel } from './shared'

/** Tickets list (redesign): its own page — header + create action,
 * status filter, paginated table/cards, unread badges. The thread
 * itself lives on /tickets/:id. */
export default function TicketListPage() {
  const [tickets, setTickets] = useState<TicketInfo[] | null>(null)
  const [err, setErr] = useState('')
  const [statusFilter, setStatusFilter] = useState('')
  const load = useCallback(() => {
    setErr('')
    api
      .tickets()
      .then((r) => setTickets(r.tickets))
      .catch((ex) => setErr(ex instanceof Error ? ex.message : 'failed to load tickets'))
  }, [])
  useEffect(load, [load])

  const filtered = (tickets ?? []).filter((t) => !statusFilter || t.status === statusFilter)
  const pager = usePagination(filtered, 10)

  return (
    <div data-testid="tickets-page">
      <PageHeader
        title="Support tickets"
        sub="No email notifications — replies show up here and in the Tickets unread badge. Attachments are not supported."
        actions={
          <Link to="/tickets/new" className="btn btn-primary">
            <Plus size={16} aria-hidden="true" /> New ticket
          </Link>
        }
      />
      {err ? (
        <ErrorState message={err} onRetry={load} />
      ) : tickets === null ? (
        <SkeletonRows rows={4} />
      ) : tickets.length === 0 ? (
        <EmptyState
          icon={Ticket}
          title="No tickets yet"
          text="Questions, billing problems, technical issues and suspension appeals all start here."
          action={
            <Link to="/tickets/new" className="btn btn-primary">
              <Plus size={16} aria-hidden="true" /> Open your first ticket
            </Link>
          }
        />
      ) : (
        <>
          <div className="filter-bar">
            {['', 'open', 'awaiting_staff', 'awaiting_user', 'resolved', 'closed'].map((s) => (
              <button
                key={s || 'all'}
                type="button"
                className={`chip ${statusFilter === s ? 'active' : ''}`}
                aria-pressed={statusFilter === s}
                onClick={() => setStatusFilter(s)}
              >
                {s === '' ? 'All statuses' : s.replace(/_/g, ' ')}
              </button>
            ))}
          </div>
          {filtered.length === 0 ? (
            <EmptyState icon={Ticket} title="Nothing in this state" text="No tickets match the selected status filter." />
          ) : (
            <>
              <div className="table-wrap">
                <table className="table">
                  <thead>
                    <tr>
                      <th>Subject</th>
                      <th>Category</th>
                      <th>Status</th>
                      <th>Messages</th>
                      <th>Updated</th>
                    </tr>
                  </thead>
                  <tbody>
                    {pager.pageItems.map((t) => (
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
                        <td data-label="Category">{categoryLabel(t.category)}</td>
                        <td data-label="Status">
                          <TicketStatusBadge status={t.status} />
                        </td>
                        <td data-label="Messages">{t.message_count}</td>
                        <td data-label="Updated">{fmtDateTime(t.updated_at)}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
              <PaginationControls {...pager} />
            </>
          )}
        </>
      )}
    </div>
  )
}
