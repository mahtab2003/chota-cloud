import { Activity } from 'lucide-react'
import { api } from '../api'
import { EmptyState, LoadingState, PageHeader, fmtDateTime } from '../app/ui'
import { PaginationControls, useServerPagination } from '../app/pagination'

interface AuditRow {
  id: number
  action: string
  detail: string
  created_at: string
}

/** Activity: the account's own audit log, server-paginated
 * (GET /api/audit?page=&page_size=, total drives the controls). */
export default function ActivityPage() {
  const pager = useServerPagination<AuditRow>(async (page, pageSize) => {
    const r = await api.auditPaged(page, pageSize)
    return { items: r.items as AuditRow[], total: r.total }
  }, [], 25)
  if (pager.loading && pager.pageItems.length === 0 && pager.total === 0) {
    return <LoadingState label="Loading activity…" />
  }
  const rows = pager.pageItems
  return (
    <>
      <PageHeader title="Activity" sub="Your account's audit log — every action the platform recorded for you." />
      <div className="card">
        {rows.length === 0 ? (
          <EmptyState icon={Activity} title="No activity yet" text="Actions you take — creates, claims, purchases, tickets — will be recorded here." />
        ) : (
          <>
            <div className="table-wrap table-plain tall">
              <table className="table">
                <thead>
                  <tr>
                    <th>When</th>
                    <th>Action</th>
                    <th>Detail</th>
                  </tr>
                </thead>
                <tbody>
                  {rows.map((r) => (
                    <tr key={r.id}>
                      <td data-label="When">{fmtDateTime(r.created_at)}</td>
                      <td data-label="Action" className="mono">
                        {r.action}
                      </td>
                      <td data-label="Detail">{r.detail}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            <div style={{ marginTop: 10 }}>
              <PaginationControls {...pager} />
            </div>
          </>
        )}
      </div>
    </>
  )
}
