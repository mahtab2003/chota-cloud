import { useEffect, useState } from 'react'
import { api, type AdminAccountRow } from '../../api'
import { LoadingState, PageHeader } from '../../app/ui'
import { ConfigNotice } from './shells'

/** Roles & permissions (owner structure, 2026-12-05): the platform
 * is role-based — this page shows the roles list and the
 * permissions matrix (roles × capabilities) as it is IMPLEMENTED
 * today, read from the account overview for live role counts. The
 * matrix is the visual structure the hardening phase backs with
 * role entries: when the configuration API lands, the checkboxes
 * become editable and every change is audit-logged with before/
 * after values. Until then they are disabled — never fake-saved.
 * Membership tiers (free/plus/premium) are plan entries, not roles;
 * they live on the Settings page. */
const CAPABILITIES: { name: string; user: boolean; admin: boolean; note?: string }[] = [
  { name: 'Create & manage own workloads', user: true, admin: true },
  { name: 'Buy memberships, store items, claim rewards', user: true, admin: true },
  { name: 'File & reply to own support tickets', user: true, admin: true },
  { name: 'Appeal own standing entries', user: true, admin: true },
  { name: 'View own standing record & activity log', user: true, admin: true },
  { name: 'Moderate all support tickets', user: false, admin: true },
  { name: 'Grant currency (ledger)', user: false, admin: true },
  { name: 'Suspend / restore accounts, clear reviews', user: false, admin: true },
  { name: 'Register & manage nodes', user: false, admin: true },
  { name: 'View the platform audit log', user: false, admin: true },
  { name: 'Edit platform configuration entries', user: false, admin: false, note: 'Arrives with the configuration API (hardening phase) — admin-only once it lands.' },
  { name: 'Edit roles & permissions', user: false, admin: false, note: 'Arrives with the configuration API (hardening phase) — admin-only once it lands.' },
]

export default function AdminRolesPage() {
  const [accounts, setAccounts] = useState<AdminAccountRow[] | null>(null)
  useEffect(() => {
    api.adminOverview().then((r) => setAccounts(r.accounts)).catch(() => setAccounts([]))
  }, [])
  if (!accounts) return <LoadingState label="Loading roles…" />
  const count = (role: string) => accounts.filter((a) => a.role === role).length

  return (
    <div data-testid="admin-roles-page">
      <PageHeader
        title="Roles & permissions"
        sub="Everything in the platform is role-based or entry-based. This matrix is the platform's capability split exactly as implemented today; it becomes editable when the configuration API lands."
      />
      <ConfigNotice what="Roles are entry-based by design; today the two roles are enforced in the API itself." />

      <div className="card">
        <div className="card-head">
          <div className="ch-main">
            <h3>Roles</h3>
            <p className="sub">Live counts from the account overview. Membership tiers are plan entries, not roles — see Platform settings.</p>
          </div>
        </div>
        <div className="table-wrap table-plain">
          <table className="table">
            <thead>
              <tr>
                <th>Role</th>
                <th>Accounts</th>
                <th>Description</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td data-label="Role" className="cell-main">
                  <b>user</b>
                </td>
                <td data-label="Accounts">{count('user')}</td>
                <td data-label="Description">Standard account: own workloads, wallet, claims, tickets and standing.</td>
              </tr>
              <tr>
                <td data-label="Role" className="cell-main">
                  <b>admin</b>
                </td>
                <td data-label="Accounts">{count('admin')}</td>
                <td data-label="Description">Platform operator: everything a user can do, plus moderation, grants, nodes and the audit log.</td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>

      <div className="card">
        <div className="card-head">
          <div className="ch-main">
            <h3>Permissions matrix</h3>
            <p className="sub">
              Checked = the role can do it today, enforced by the API. The boxes are disabled until the
              configuration API makes role entries editable — changes will then be audit-logged with before/after
              values.
            </p>
          </div>
        </div>
        <div className="table-wrap table-plain">
          <table className="table">
            <thead>
              <tr>
                <th>Capability</th>
                <th>user</th>
                <th>admin</th>
              </tr>
            </thead>
            <tbody>
              {CAPABILITIES.map((c) => (
                <tr key={c.name}>
                  <td data-label="Capability" className="cell-main">
                    {c.name}
                    {c.note && (
                      <span className="sub" style={{ display: 'block' }}>
                        {c.note}
                      </span>
                    )}
                  </td>
                  <td data-label="user">
                    <input type="checkbox" className="check" checked={c.user} disabled aria-label={`${c.name} — user`} />
                  </td>
                  <td data-label="admin">
                    <input type="checkbox" className="check" checked={c.admin} disabled aria-label={`${c.name} — admin`} />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  )
}
