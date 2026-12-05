import { useState } from 'react'
import { Link } from 'react-router-dom'
import { Plus, Ticket } from 'lucide-react'
import { api, type TicketInfo } from '../../api'
import { EmptyState, PageHeader, SkeletonRows, fmtDateTime } from '../../app/ui'
import { PaginationControls, useServerPagination } from '../../app/pagination'
import { TicketStatusBadge, categoryLabel } from './shared'

/** Tickets list: header + create action, status filter, paginated
 * table/cards, unread badges. The thread itself lives on
 * /tickets/:id. Pagination is server-side (GET /api/tickets?page=);
 * the status chips filter client-side, so with a chip selected the
 * full list is fetched once and paged locally over the filtered
 * set — the API's ticket list has no status parameter. */
export default function TicketListPage() {
  const [statusFilter, setStatusFilter] = useState('')
  const pager = useServerPagination<TicketInfo>(
    async (page, pageSize) => {
      if (!statusFilter) {
        const r = await api.ticketsPaged(page, pageSize)
        return { items: r.items, total: r.total }
      }
      const all = await api.tickets()
      const filtered = all.tickets.filter((t) => t.status === statusFilter)
      return {
        items: filtered.slice((page - 1) * pageSize, page * pageSize),
        total: filtered.length,
      }
    },
    [statusFilter],
  )
  const tickets = pager.pageItems
  const loading = pager.loading && tickets.length === 0 && pager.total === 0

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
      {loading ? (
        <SkeletonRows rows={4} />
      ) : pager.total === 0 && !statusFilter ? (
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
          {pager.total === 0 ? (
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
                      <th>Priority</th>
                      <th>Messages</th>
                      <th>Updated</th>
                    </tr>
                  </thead>
                  <tbody>
                    {tickets.map((t) => (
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
                        <td data-label="Priority">{t.priority ?? 'normal'}</td>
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
      <Link to="/tickets/new" className="fab" aria-label="Open a new ticket">
        <Plus size={20} aria-hidden="true" /> New
      </Link>
    </div>
  )
}
