import { useEffect, useState } from 'react'
import { Activity } from 'lucide-react'
import { api } from '../api'
import { EmptyState, LoadingState, PageHeader, fmtDateTime } from '../app/ui'
import { PaginationControls, usePagination } from '../app/pagination'

interface AuditRow {
  id: number
  action: string
  detail: string
  created_at: string
}

/** Activity (redesign): the account's own audit log, paginated. */
export default function ActivityPage() {
  const [rows, setRows] = useState<AuditRow[] | null>(null)
  useEffect(() => {
    api.audit().then((r) => setRows(r.audit)).catch(() => setRows([]))
  }, [])
  const pager = usePagination(rows ?? [], 25)
  if (!rows) return <LoadingState label="Loading activity…" />
  return (
    <>
      <PageHeader title="Activity" sub="Your account's audit log — every action the platform recorded for you." />
      <div className="card">
        {rows.length === 0 ? (
          <EmptyState icon={Activity} title="No activity yet" text="Actions you take — creates, claims, purchases, tickets — will be recorded here." />
        ) : (
          <>
            <div className="table-wrap table-plain">
              <table className="table">
                <thead>
                  <tr>
                    <th>When</th>
                    <th>Action</th>
                    <th>Detail</th>
                  </tr>
                </thead>
                <tbody>
                  {pager.pageItems.map((r) => (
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
