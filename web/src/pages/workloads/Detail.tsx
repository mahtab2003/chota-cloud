import { useEffect, useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { Ban, Play, RotateCw, ShieldCheck, Square, Trash2 } from 'lucide-react'
import { api, engineLabel, type WorkloadLimitsView } from '../../api'
import { useApp } from '../../app/AppContext'
import { useToast } from '../../app/Toasts'
import { ErrorState, LoadingState, PageHeader, StateBadge, fmtDateTime } from '../../app/ui'
import { BackupsSection, LogsSection, SnapshotsSection } from './sections'
import { WorkloadNotices } from './List'

/** Workload detail / modify: lifecycle actions in the header, then
 * tabbed sections (Design3 declutter) — Overview (provenance, size,
 * ports), Edit (rename/resize), Backups or Snapshots, and Logs —
 * one panel at a time instead of every card stacked. There is no
 * GET /workloads/:id endpoint; the record comes from the same list
 * read model the shell maintains. */
type DetailTab = 'overview' | 'edit' | 'data' | 'logs'

export default function WorkloadDetailPage() {
  const { id } = useParams<{ id: string }>()
  const { workloads, pool, refresh } = useApp()
  const { toast } = useToast()
  const navigate = useNavigate()
  const [busy, setBusy] = useState(false)
  const [confirmDelete, setConfirmDelete] = useState(false)
  const [tab, setTab] = useState<DetailTab>('overview')

  const [editName, setEditName] = useState<string | null>(null)
  const [editCpu, setEditCpu] = useState(0)
  const [editRam, setEditRam] = useState(0)
  const [editDisk, setEditDisk] = useState(0)
  const [editError, setEditError] = useState('')
  const [editBusy, setEditBusy] = useState(false)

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

      <div className="tabs" role="tablist" aria-label="Workload sections">
        {(
          [
            ['overview', 'Overview'],
            ['edit', 'Edit'],
            ['data', w.kind === 'game' ? 'Backups' : 'Snapshots'],
            ['logs', 'Logs'],
          ] as [DetailTab, string][]
        ).map(([key, label]) => (
          <button
            key={key}
            type="button"
            role="tab"
            className="btn"
            aria-selected={tab === key}
            onClick={() => setTab(key)}
          >
            {label}
          </button>
        ))}
      </div>

      {tab === 'overview' && (
      <div className="card">
        <div className="section">
          <div className="dl">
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
        <LimitsSection workloadId={w.id} kind={w.kind} />
      </div>
      )}

      {tab === 'edit' && (
      <div className="card">
        <div className="section">
          <h4 className="section-title">Edit</h4>
          <p className="sub">
            Rename or resize. The new size is checked against your pool; a running workload may need to be
            stopped first.
          </p>
          <form
            onSubmit={async (e) => {
              e.preventDefault()
              const body: { name?: string; cpu_percent?: number; ram_mb?: number; disk_mb?: number } = {}
              const name = (editName ?? w.name).trim()
              if (name !== w.name) body.name = name
              if (editCpu && editCpu !== w.cpu_percent) body.cpu_percent = editCpu
              if (editRam && editRam !== w.ram_mb) body.ram_mb = editRam
              if (editDisk && editDisk !== w.disk_mb) body.disk_mb = editDisk
              if (Object.keys(body).length === 0) {
                setEditError('Nothing changed yet — edit a field first.')
                return
              }
              setEditBusy(true)
              setEditError('')
              try {
                await api.updateWorkload(w.id, body)
                toast(`${w.name} updated.`)
                await refresh()
              } catch (ex) {
                setEditError(ex instanceof Error ? ex.message : 'update failed')
              } finally {
                setEditBusy(false)
              }
            }}
          >
            <div className="form-grid" style={{ marginTop: 12 }}>
              <label className="field">
                <span className="field-label">Name</span>
                <input
                  className="input"
                  value={editName ?? w.name}
                  onChange={(e) => setEditName(e.target.value)}
                  aria-label="Workload name"
                />
              </label>
              <label className="field">
                <span className="field-label">CPU %</span>
                <input
                  className="input"
                  type="number"
                  min={1}
                  value={editCpu || w.cpu_percent}
                  onChange={(e) => setEditCpu(Number(e.target.value))}
                  aria-label="CPU percent"
                />
              </label>
              <label className="field">
                <span className="field-label">RAM MB</span>
                <input
                  className="input"
                  type="number"
                  min={1}
                  value={editRam || w.ram_mb}
                  onChange={(e) => setEditRam(Number(e.target.value))}
                  aria-label="RAM MB"
                />
              </label>
              <label className="field">
                <span className="field-label">Disk MB</span>
                <input
                  className="input"
                  type="number"
                  min={1}
                  value={editDisk || w.disk_mb}
                  onChange={(e) => setEditDisk(Number(e.target.value))}
                  aria-label="Disk MB"
                />
              </label>
            </div>
            {editError && (
              <p className="field-error" role="alert" style={{ marginTop: 10 }}>
                {editError}
              </p>
            )}
            <div className="row-actions" style={{ marginTop: 12 }}>
              <button className="btn btn-primary" type="submit" disabled={editBusy}>
                Save changes
              </button>
            </div>
          </form>
        </div>
      </div>
      )}

      {tab === 'data' && (
        <div className="card">
          {w.kind === 'game' ? <BackupsSection workload={w} /> : <SnapshotsSection workload={w} />}
        </div>
      )}

      {tab === 'logs' && (
        <div className="card">
          <LogsSection workload={w} />
        </div>
      )}
    </>
  )
}

/** Altare Part B: reserved vs enforced limits. Enforced values are
 * a live read-back from the engine (LXC config / Docker inspect /
 * mock record); when the driver cannot report them, the API says so
 * and this section shows the note instead of invented numbers. */
function LimitsSection({ workloadId, kind }: { workloadId: string; kind: string }) {
  const [view, setView] = useState<WorkloadLimitsView | null>(null)
  const [failed, setFailed] = useState(false)
  useEffect(() => {
    let live = true
    api
      .workloadLimits(workloadId)
      .then((v) => live && setView(v))
      .catch(() => live && setFailed(true))
    return () => {
      live = false
    }
  }, [workloadId])
  if (failed) return null
  const r = view?.reserved
  const e = view?.enforced
  const row = (label: string, reserved: string, enforced?: string) => (
    <div className="di">
      <div className="dk">{label}</div>
      <div className="dv">
        {reserved}
        {enforced !== undefined && <> · enforced {enforced}</>}
      </div>
    </div>
  )
  return (
    <div className="section" data-testid="limits-section">
      <h4 className="section-title">
        <ShieldCheck size={16} aria-hidden="true" /> Limits
        {view?.dedicated && (
          <span className="badge" data-testid="dedicated-badge" style={{ marginLeft: 8 }}>
            Dedicated
          </span>
        )}
      </h4>
      {!view || !r ? (
        <p className="sub" style={{ marginTop: 8 }}>Loading limits…</p>
      ) : (
        <>
          <div className="dl" style={{ marginTop: 10 }}>
            {row('CPU', `${r.cpu_percent}%`, e ? `${e.cpu_percent}%` : undefined)}
            {row('Memory', `${r.ram_mb} MB`, e ? `${e.ram_mb} MB` : undefined)}
            {row('Disk', `${r.disk_mb} MB`, e ? `${e.disk_mb} MB` : undefined)}
            {kind === 'container' && row('Swap', `${r.swap_mb} MB`, e ? `${e.swap_mb} MB` : undefined)}
            {kind === 'game' && row('Swap headroom', '0 MB (MemorySwap = Memory)', e ? `${e.swap_mb} MB` : undefined)}
            {kind === 'game' && row('Process limit', r.pids_limit > 0 ? `${r.pids_limit}` : 'engine default', e ? `${e.pids_limit}` : undefined)}
          </div>
          <p className="sub" style={{ marginTop: 8 }}>
            {view.dedicated
              ? 'Dedicated allocation: the engine caps equal the reservation — no burst above it — and a compliance worker re-reads them and corrects drift.'
              : view.strict
                ? 'Strict caps apply to LXC containers and Docker applications; this kind is pool-reserved only.'
                : 'Strict limit enforcement is currently disabled platform-wide.'}
            {view.enforced_note && <> Read-back: {view.enforced_note}.</>}
          </p>
        </>
      )}
    </div>
  )
}
