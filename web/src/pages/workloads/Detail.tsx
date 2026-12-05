import { useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { Ban, Play, RotateCw, Square, Trash2 } from 'lucide-react'
import { api, engineLabel } from '../../api'
import { useApp } from '../../app/AppContext'
import { useToast } from '../../app/Toasts'
import { ErrorState, LoadingState, PageHeader, StateBadge, fmtDateTime } from '../../app/ui'
import { BackupsSection, LogsSection, SnapshotsSection } from './sections'
import { WorkloadNotices } from './List'

/** Workload detail / modify (redesign): its own page — overview,
 * lifecycle actions (start / stop / restart / delete, cancel
 * renewal for paid), ports & template provenance, then backups
 * (game) or snapshots (container/VM) and the log tail where the
 * driver supports it. There is no GET /workloads/:id endpoint; the
 * record comes from the same list read model the shell maintains. */
export default function WorkloadDetailPage() {
  const { id } = useParams<{ id: string }>()
  const { workloads, pool, refresh } = useApp()
  const { toast } = useToast()
  const navigate = useNavigate()
  const [busy, setBusy] = useState(false)
  const [confirmDelete, setConfirmDelete] = useState(false)

  const w = workloads.find((x) => x.id === id)
  if (!pool) return <LoadingState label="Loading workload…" />
  if (!w) {
    return (
      <ErrorState
        message="This workload does not exist (or no longer does). It may have been deleted, or the idle policy removed it."
        onRetry={() => navigate('/workloads')}
      />
    )
  }

  const act = async (fn: () => Promise<unknown>, ok: string) => {
    setBusy(true)
    try {
      await fn()
      toast(ok)
      await refresh()
    } catch (ex) {
      toast(ex instanceof Error ? ex.message : 'action failed', 'error')
    } finally {
      setBusy(false)
    }
  }

  const restart = async () => {
    setBusy(true)
    try {
      await api.stopWorkload(w.id)
      await api.startWorkload(w.id)
      toast(`${w.name} restarted.`)
      await refresh()
    } catch (ex) {
      toast(ex instanceof Error ? ex.message : 'restart failed', 'error')
    } finally {
      setBusy(false)
    }
  }

  const del = async () => {
    setBusy(true)
    try {
      await api.deleteWorkload(w.id)
      toast(`${w.name} deleted.`, 'info')
      await refresh()
      navigate('/workloads')
    } catch (ex) {
      toast(ex instanceof Error ? ex.message : 'delete failed', 'error')
      setBusy(false)
    }
  }

  return (
    <>
      <PageHeader
        title={w.name}
        crumbs={[{ label: 'Workloads', to: '/workloads' }, { label: w.name }]}
        actions={
          <>
            <button
              type="button"
              className="btn"
              disabled={busy || !['stopped', 'parked', 'hibernated'].includes(w.state)}
              onClick={() => act(() => api.startWorkload(w.id), `${w.name} started.`)}
            >
              <Play size={15} aria-hidden="true" /> Start
            </button>
            <button
              type="button"
              className="btn"
              disabled={busy || (w.state !== 'running' && w.state !== 'queued')}
              onClick={() => act(() => api.stopWorkload(w.id), w.state === 'queued' ? `${w.name} left the queue.` : `${w.name} stopped.`)}
            >
              <Square size={15} aria-hidden="true" /> {w.state === 'queued' ? 'Leave queue' : 'Stop'}
            </button>
            <button type="button" className="btn" disabled={busy || w.state !== 'running'} onClick={restart}>
              <RotateCw size={15} aria-hidden="true" /> Restart
            </button>
            {w.paid && w.billing_state === 'active' && (
              <button
                type="button"
                className="btn"
                disabled={busy}
                onClick={() => act(() => api.cancelWorkload(w.id), `Renewal cancelled for ${w.name}.`)}
              >
                <Ban size={15} aria-hidden="true" /> Cancel renewal
              </button>
            )}
            <button
              type="button"
              className="btn btn-danger"
              disabled={busy || w.state === 'suspended'}
              onClick={() => setConfirmDelete(true)}
            >
              <Trash2 size={15} aria-hidden="true" /> Delete
            </button>
          </>
        }
      />

      <div style={{ display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' }}>
        <StateBadge state={w.state} />
        <span className="badge">{engineLabel(w)}</span>
        {w.paid && (
          <span className="badge" data-testid="paid-badge">
            Paid dedicated
          </span>
        )}
        <span className="sub">
          {w.kind === 'game' ? 'Game / app' : w.kind === 'container' ? 'Container (LXC)' : 'VM (KVM)'} · created{' '}
          {fmtDateTime(w.created_at)}
        </span>
      </div>
      <WorkloadNotices w={w} />

      {confirmDelete && (
        <div className="banner" role="alertdialog" aria-label="Confirm delete">
          <h3>Delete {w.name}?</h3>
          <p>
            This removes the workload and frees its pool reservation. This cannot be undone.
            {w.kind === 'game' ? ' Backups of it are deleted too.' : ''}
          </p>
          <div className="row-actions" style={{ marginTop: 10 }}>
            <button type="button" className="btn btn-danger" disabled={busy} onClick={del}>
              Delete permanently
            </button>
            <button type="button" className="btn" disabled={busy} onClick={() => setConfirmDelete(false)}>
              Keep it
            </button>
          </div>
        </div>
      )}

      <div className="card">
        <div className="section">
          <h4 className="section-title">Overview</h4>
          <div className="dl" style={{ marginTop: 10 }}>
            <div className="di">
              <div className="dk">Size</div>
              <div className="dv">
                {w.cpu_percent}% CPU · {w.ram_mb} MB RAM · {w.disk_mb} MB disk
                {w.kind === 'vm' && !w.paid ? ' (pool reserves 2×)' : ''}
                {w.paid ? ' (billed from Funds — no pool)' : ''}
              </div>
            </div>
            <div className="di">
              <div className="dk">Engine</div>
              <div className="dv">{engineLabel(w)}</div>
            </div>
            {w.provider_id && (
              <div className="di">
                <div className="dk">Provider ID</div>
                <div className="dv mono">{w.provider_id}</div>
              </div>
            )}
            {w.template_id && (
              <div className="di">
                <div className="dk">Template</div>
                <div className="dv">{w.template_id}</div>
              </div>
            )}
            {w.image && (
              <div className="di">
                <div className="dk">Image</div>
                <div className="dv mono">{w.image}</div>
              </div>
            )}
            {w.ports && w.ports.length > 0 && (
              <div className="di">
                <div className="dk">Host ports</div>
                <div className="dv mono">{w.ports.join(', ')}</div>
              </div>
            )}
            {w.ci_user && (
              <div className="di">
                <div className="dk">Cloud-init user</div>
                <div className="dv">{w.ci_user}</div>
              </div>
            )}
            {w.ssh_keys && (
              <div className="di">
                <div className="dk">SSH keys</div>
                <div className="dv mono" style={{ fontSize: 12.5 }}>
                  {w.ssh_keys}
                </div>
              </div>
            )}
            {w.last_activity_at && (
              <div className="di">
                <div className="dk">Last activity</div>
                <div className="dv">{fmtDateTime(w.last_activity_at)}</div>
              </div>
            )}
          </div>
        </div>
      </div>

      <div className="card">
        <div className="section">
          <h4 className="section-title">Edit</h4>
          <p className="sub">
            Lifecycle changes (start, stop, restart, delete, cancel renewal) are live above — they are the updates
            the API supports today. Resizing a workload (CPU / RAM / disk) is not yet an API operation: the resize
            endpoint arrives with the hardening phase, and this section is where its editor will sit. Nothing here
            pretends to save in the meantime.
          </p>
        </div>
      </div>

      <div className="card">
        {w.kind === 'game' ? <BackupsSection workload={w} /> : <SnapshotsSection workload={w} />}
      </div>

      <div className="card">
        <LogsSection workload={w} />
      </div>

      <p className="sub">
        <Link to="/workloads">Back to all workloads</Link>
      </p>
    </>
  )
}
