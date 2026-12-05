import type { ReactNode } from 'react'
import { Construction, Pencil } from 'lucide-react'

/** Shared structure for the entry-based admin shells (Settings,
 * Providers, Roles). Owner rule (2026-12-05): everything in the
 * platform is role-based or entry-based and admin-alterable, with
 * every change logged. These pages are therefore ENTRY-LIST
 * EDITORS — tables of named entries — so the hardening phase can
 * back them with DB entries without any redesign. Until that
 * configuration API exists, values shown are live read models from
 * today's endpoints, edit controls are present but disabled, and
 * NOTHING fake-saves. */
export function ConfigNotice({ what }: { what: string }) {
  return (
    <div className="notice" role="note" data-testid="config-notice">
      <Construction size={19} aria-hidden="true" />
      <div>
        <h3>Read-only until the configuration API lands</h3>
        <p>
          {what} The entries below are live values read from the platform today. Editing arrives with the hardening
          phase's configuration API — at which point every change is written as an entry update and recorded in the
          audit log with before/after values. Nothing on this page saves yet, and it will never pretend to.
        </p>
      </div>
    </div>
  )
}

export interface ConfigEntry {
  name: string
  value: ReactNode
  source: string
}

export function EntryGroup({
  title,
  sub,
  entries,
}: {
  title: string
  sub: string
  entries: ConfigEntry[]
}) {
  return (
    <div className="card">
      <div className="card-head">
        <div className="ch-main">
          <h3>{title}</h3>
          <p className="sub">{sub}</p>
        </div>
      </div>
      <div className="table-wrap table-plain">
        <table className="table">
          <thead>
            <tr>
              <th>Entry</th>
              <th>Current value</th>
              <th>Source</th>
              <th aria-label="Edit" />
            </tr>
          </thead>
          <tbody>
            {entries.map((e) => (
              <tr key={e.name}>
                <td data-label="Entry" className="cell-main">
                  <b>{e.name}</b>
                </td>
                <td data-label="Current value">{e.value}</td>
                <td data-label="Source" className="sub">
                  {e.source}
                </td>
                <td data-label="Edit">
                  <button
                    type="button"
                    className="btn btn-sm"
                    disabled
                    title="Editing arrives with the configuration API (hardening phase)"
                    aria-label={`Edit ${e.name} (available with the configuration API)`}
                  >
                    <Pencil size={13} aria-hidden="true" /> Edit
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  )
}
