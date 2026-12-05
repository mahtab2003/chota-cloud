import { useEffect, useState } from 'react'
import { ShieldAlert } from 'lucide-react'
import { api, type FraudRow } from '../../api'
import { EmptyState, ErrorState, LoadingState, PageHeader } from '../../app/ui'

/** Fraud review (hardening): the accounts carrying fraud signals,
 * alt signals or shared-IP peers, worst first (GET
 * /api/admin/fraud, capability fraud.review). Read-only surface —
 * enforcement itself happens from the account console (suspend,
 * review) so every action stays on the existing audit-logged
 * paths. */
export default function AdminFraudPage() {
  const [rows, setRows] = useState<FraudRow[] | null>(null)
  const [err, setErr] = useState('')
  const load = () => {
    setErr('')
    api
      .adminFraud()
      .then((r) => setRows(r.fraud))
      .catch((ex) => setErr(ex instanceof Error ? ex.message : 'failed to load fraud review'))
  }
  useEffect(load, [])

  if (err) return <ErrorState message={err} onRetry={load} />
  if (!rows) return <LoadingState label="Loading fraud review…" />

  return (
    <div data-testid="admin-fraud-page">
      <PageHeader
        title="Fraud review"
        sub="Accounts with claim fraud signals, alt-account signals or shared-IP peers. Signals come from replayed or forged claim tokens, invite abuse checks and registration data; enforcement (suspend, review) runs from the Admin console."
      />
      <div className="card">
        {rows.length === 0 ? (
          <EmptyState icon={ShieldAlert} title="No accounts flagged" text="No account currently carries fraud signals, alt signals or shared-IP peers." />
        ) : (
          <div className="table-wrap table-plain">
            <table className="table">
              <thead>
                <tr>
                  <th>Account</th>
                  <th>Review state</th>
                  <th>Fraud signals</th>
                  <th>Alt signal</th>
                  <th>Registration IP</th>
                  <th>Last IP</th>
                  <th>Shared-IP peers</th>
                  <th>Fingerprint</th>
                </tr>
              </thead>
              <tbody>
                {rows.map((r) => (
                  <tr key={r.account_id}>
                    <td data-label="Account" className="cell-main">
                      <b>{r.username}</b> <span className="badge">{r.role}</span>
                    </td>
                    <td data-label="Review state">{r.review_state || '—'}</td>
                    <td data-label="Fraud signals">{r.fraud_signals}</td>
                    <td data-label="Alt signal">{r.alt_signal || '—'}</td>
                    <td data-label="Registration IP" className="mono">{r.reg_ip || '—'}</td>
                    <td data-label="Last IP" className="mono">{r.last_ip || '—'}</td>
                    <td data-label="Shared-IP peers">{r.shared_ip_peers}</td>
                    <td data-label="Fingerprint" className="mono">{r.fingerprint ? `${r.fingerprint.slice(0, 12)}…` : '—'}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </div>
  )
}
