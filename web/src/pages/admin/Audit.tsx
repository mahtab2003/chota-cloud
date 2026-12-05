import { useState } from 'react'
import { ChevronDown, ChevronRight, ScrollText } from 'lucide-react'
import { api, type AdminAuditEntry } from '../../api'
import { EmptyState, PageHeader, fmtDateTime } from '../../app/ui'
import { PaginationControls, useServerPagination } from '../../app/pagination'

/** Parse a change detail into before/after rows. The hardening
 * phase's configuration API will write config / role / reward
 * change entries whose detail carries `field: before/after`
 * segments separated by ';'. The parser is tolerant: segments that
 * do not match stay prose, nothing is invented. */
export function parseChangeDetail(detail: string): { field: string; before: string; after: string }[] {
  const rows: { field: string; before: string; after: string }[] = []
  for (const seg of detail.split(';')) {
    const m = seg.match(/^\s*([^:]{1,60}):\s*(.*?)\s*(?:\u2192|->)\s*(.*)$/)
    if (m) rows.push({ field: m[1].trim(), before: m[2].trim(), after: m[3].trim() })
  }
  return rows
}

/** Admin audit viewer (redesign): the platform's log of record —
 * filters (account, action prefix, date range), paginated entries,
 * and a per-entry details view. Config, role and reward changes
 * (arriving with the hardening phase's entry-based admin) render
 * here as before/after diffs; today's entries show their full
 * recorded detail. */
export default function AdminAuditPage() {
  const [aAccount, setAAccount] = useState('')
  const [aAction, setAAction] = useState('')
  const [aFrom, setAFrom] = useState('')
  const [aTo, setATo] = useState('')
  const [openId, setOpenId] = useState<number | null>(null)

  // Server-side pagination: filters + page go to the API, `total`
  // drives the controls.
  const pager = useServerPagination<AdminAuditEntry>(
    async (page, pageSize) => {
      const r = await api.adminAudit({ account: aAccount, action: aAction, from: aFrom, to: aTo, page, page_size: pageSize })
      return { items: r.audit, total: r.total ?? r.audit.length }
    },
    [aAccount, aAction, aFrom, aTo],
    25,
  )
  const rows = pager.loading && pager.total === 0 && pager.pageItems.length === 0 ? null : pager.pageItems

  return (
    <div data-testid="admin-audit-page">
      <PageHeader
        title="Audit log"
        sub="The log of record for the whole platform — account actions, enforcement, grants, and (with the hardening phase) every configuration, role and reward change with its before/after values."
      />
      <div className="card">
        <div style={{ display: 'flex', gap: 10, flexWrap: 'wrap' }}>
          <label className="field" style={{ flex: '1 1 160px' }}>
            <span className="field-label">Account (username or id)</span>
            <input className="input" value={aAccount} onChange={(e) => setAAccount(e.target.value)} />
          </label>
          <label className="field" style={{ flex: '1 1 160px' }}>
            <span className="field-label">Action prefix (e.g. enforcement.)</span>
            <input className="input" value={aAction} onChange={(e) => setAAction(e.target.value)} />
          </label>
          <label className="field" style={{ flex: '1 1 140px' }}>
            <span className="field-label">From</span>
            <input className="input" type="date" value={aFrom} onChange={(e) => setAFrom(e.target.value)} />
          </label>
          <label className="field" style={{ flex: '1 1 140px' }}>
            <span className="field-label">To</span>
            <input className="input" type="date" value={aTo} onChange={(e) => setATo(e.target.value)} />
          </label>
        </div>
        {rows === null ? (
          <p className="sub">Loading audit entries…</p>
        ) : rows.length === 0 && pager.total === 0 ? (
          <EmptyState icon={ScrollText} title="No audit entries match" text="Widen the filters, or wait for platform activity to record entries." />
        ) : (
          <>
            <div className="table-wrap table-plain tall">
              <table className="table">
                <thead>
                  <tr>
                    <th aria-label="Details" />
                    <th>When</th>
                    <th>Account</th>
                    <th>Action</th>
                    <th>Detail</th>
                  </tr>
                </thead>
                <tbody>
                  {pager.pageItems.map((r) => {
                    const diff = parseChangeDetail(r.detail)
                    const open = openId === r.id
                    return [
                      <tr key={r.id}>
                        <td data-label="Details">
                          <button
                            type="button"
                            className="btn btn-sm btn-ghost"
                            aria-expanded={open}
                            aria-label={open ? 'Hide entry details' : 'Show entry details'}
                            onClick={() => setOpenId(open ? null : r.id)}
                          >
                            {open ? <ChevronDown size={15} aria-hidden="true" /> : <ChevronRight size={15} aria-hidden="true" />}
                          </button>
                        </td>
                        <td data-label="When">{fmtDateTime(r.created_at)}</td>
                        <td data-label="Account">{r.username ?? r.account_id}</td>
                        <td data-label="Action" className="mono">
                          {r.action}
                        </td>
                        <td data-label="Detail">{r.detail}</td>
                      </tr>,
                      open ? (
                        <tr key={`${r.id}-details`}>
                          <td colSpan={5} style={{ background: 'var(--surface-2)' }}>
                            <div data-testid="audit-entry-details">
                              <p className="sub" style={{ margin: '2px 0 8px' }}>
                                Entry #{r.id} · actor <span className="mono">{r.actor_id}</span> · account{' '}
                                <span className="mono">{r.account_id}</span> · recorded {fmtDateTime(r.created_at)}
                              </p>
                              {diff.length > 0 ? (
                                <table className="table">
                                  <thead>
                                    <tr>
                                      <th>Field</th>
                                      <th>Before</th>
                                      <th>After</th>
                                    </tr>
                                  </thead>
                                  <tbody>
                                    {diff.map((d, i) => (
                                      <tr key={i}>
                                        <td>{d.field}</td>
                                        <td className="neg">{d.before}</td>
                                        <td className="pos">{d.after}</td>
                                      </tr>
                                    ))}
                                  </tbody>
                                </table>
                              ) : (
                                <p className="sub" style={{ margin: 0 }}>
                                  Full recorded detail: {r.detail}. Change entries written by the configuration
                                  API (hardening phase) carry field-level before/after values and render as a
                                  diff table here.
                                </p>
                              )}
                            </div>
                          </td>
                        </tr>
                      ) : null,
                    ]
                  })}
                </tbody>
              </table>
            </div>
            <div style={{ marginTop: 10 }}>
              <PaginationControls {...pager} />
            </div>
          </>
        )}
      </div>
    </div>
  )
}
