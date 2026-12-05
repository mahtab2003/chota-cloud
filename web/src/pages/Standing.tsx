import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { Scale } from 'lucide-react'
import { api, type StandingEntry, type Suspension } from '../api'
import { useApp } from '../app/AppContext'
import { EmptyState, LoadingState, PageHeader, fmtDateTime } from '../app/ui'
import { PaginationControls, usePagination } from '../app/pagination'

/** Standing (redesign): the enforcement record — the same record
 * admins see. Appeals are real tickets: the button routes to the
 * ticket create page with the appeal category and this exact entry
 * preselected (Phase 8 behaviour, page-per-resource structure). */
export default function StandingPage() {
  const { account } = useApp()
  const [data, setData] = useState<{ standing: StandingEntry[]; active_suspension: Suspension | null } | null>(null)
  useEffect(() => {
    api.standing().then(setData).catch(() => {})
  }, [])
  const pager = usePagination(data?.standing ?? [], 10)
  if (!data || !account) return <LoadingState label="Loading standing…" />
  const sus = data.active_suspension

  return (
    <>
      <PageHeader
        title="Account standing"
        sub="Your enforcement record, in full — nothing here is hidden from you: this is the same record the admins see."
      />
      <div className="card">
        <h3 className="card-title">
          <Scale size={17} className="icon-inline" aria-hidden="true" />
          Current state
        </h3>
        {account.review_state === 'terminated' ? (
          <p className="sub">
            <b>This account is terminated.</b> Termination is the last step of the enforcement ladder and applies to
            illegal abuse categories.
          </p>
        ) : account.review_state === 'review' ? (
          <p className="sub">
            <b>This account is under review</b> (enforcement ladder level 3). A human reviews the record before the
            account is restored or terminated.
          </p>
        ) : sus ? (
          <p className="sub">
            Currently suspended{sus.level ? ` — level ${sus.level}` : ''}: {sus.reason} (until{' '}
            {fmtDateTime(sus.ends_at)})
          </p>
        ) : (
          <p className="sub">All good — no active suspension.</p>
        )}
        <p className="sub" style={{ marginTop: 10 }}>
          <b>How enforcement works:</b> level 1 is a 1-hour suspension (limit-crossing or suspicious activity). A
          repeat offence within 30 days is level 2 — 24 hours. A third is level 3 — account review. Illegal abuse
          categories skip straight to termination. Claim fraud (replayed, expired or forged claim tokens) and repeated
          over-allocation attempts count as signals toward the ladder.
        </p>
        <p className="sub" style={{ marginTop: 8 }}>
          <b>Appeals:</b> if you believe a suspension, cut or reversal below is wrong, use the{' '}
          <b>Appeal this entry</b> button next to it — it opens the ticket form with the appeal already linked to
          that exact entry, and you can file it while suspended.
        </p>
      </div>

      <div className="card">
        <div className="card-head">
          <div className="ch-main">
            <h3>Record</h3>
            <p className="sub">Every suspension, offence, cut and reversal, oldest rules first — nothing is removed.</p>
          </div>
        </div>
        {data.standing.length === 0 ? (
          <EmptyState icon={Scale} title="Clean record" text="No standing entries — no suspensions, offences or reversals on this account." />
        ) : (
          <>
            <div className="table-wrap table-plain">
              <table className="table">
                <thead>
                  <tr>
                    <th>Kind</th>
                    <th>Reason</th>
                    <th>When</th>
                    <th aria-label="Actions" />
                  </tr>
                </thead>
                <tbody>
                  {pager.pageItems.map((e) => (
                    <tr key={e.id}>
                      <td data-label="Kind">
                        <span className="badge">{e.kind}</span>
                      </td>
                      <td data-label="Reason">{e.reason}</td>
                      <td data-label="When">{fmtDateTime(e.created_at)}</td>
                      <td data-label="Actions">
                        {(e.kind === 'suspension' || e.kind === 'offence') && (
                          <Link
                            className="btn btn-sm"
                            to={`/tickets/new?category=suspension_appeal&standing_entry_id=${e.id}`}
                          >
                            Appeal this entry
                          </Link>
                        )}
                      </td>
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
