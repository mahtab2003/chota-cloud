import { useEffect, useState } from 'react'
import { Activity, Boxes, Server } from 'lucide-react'
import { api, type StatusInfo } from '../api'
import { ErrorState, LoadingState, PageHeader, StateBadge, Stat } from '../app/ui'

/** Public service status (Phase 8): aggregates only, no account
 * data. Rendered inside the shell when signed in and in the public
 * layout when signed out. */
export default function StatusPage() {
  const [st, setSt] = useState<StatusInfo | null>(null)
  const [err, setErr] = useState('')
  const load = () => {
    setErr('')
    api.status().then(setSt).catch((ex) => setErr(ex instanceof Error ? ex.message : 'unavailable'))
  }
  useEffect(load, [])
  if (err) return <ErrorState message={`Status unavailable: ${err}`} onRetry={load} />
  if (!st) return <LoadingState label="Loading status…" />
  return (
    <div data-testid="status-page">
      <PageHeader title="Service status" sub="This page is public and shows aggregate service health only — never account data." />
      <div className="stat-grid" style={{ marginTop: 16 }}>
        <Stat icon={Activity} label="Platform" value={st.status === 'ok' ? 'Operational' : st.status} sub={`as of ${new Date(st.time).toLocaleString()}`} />
        <Stat
          icon={Server}
          label="Nodes online"
          value={`${st.nodes_online}/${st.nodes_total}`}
          sub={Object.entries(st.nodes_by_driver).map(([d, n]) => `${d}: ${n}`).join(' · ') || 'no nodes registered'}
        />
        <Stat icon={Boxes} label="Workloads running" value={st.workloads_running} sub={`of ${st.workloads_total} total`} />
      </div>
      <div className="card" style={{ marginTop: 16 }}>
        <h3 className="card-title">Workloads by state</h3>
        {Object.keys(st.workloads_by_state).length === 0 && <p className="sub">No workloads yet.</p>}
        <div className="row-actions" style={{ marginTop: 8 }}>
          {Object.entries(st.workloads_by_state).map(([state, n]) => (
            <span key={state} style={{ display: 'inline-flex', gap: 7, alignItems: 'center' }}>
              <StateBadge state={state} /> <b>{n}</b>
            </span>
          ))}
        </div>
      </div>
    </div>
  )
}
