import { useCallback, useEffect, useState } from 'react'
import { Camera, HardDriveDownload, RotateCcw, Trash2 } from 'lucide-react'
import { api, type BackupInfo, type SnapshotInfo, type Workload } from '../../api'
import { useToast } from '../../app/Toasts'
import { eur, fmtDateTime } from '../../app/ui'

/** Workload detail sections (redesign): backups for game/app
 * workloads, paid snapshots for containers/VMs, and the log tail.
 * Behaviour and API calls are unchanged from the pre-redesign
 * inline sections; results now also land as toasts. */

export function BackupsSection({ workload }: { workload: Workload }) {
  const [backups, setBackups] = useState<BackupInfo[] | null>(null)
  const [slots, setSlots] = useState(5)
  const [name, setName] = useState('')
  const [loadErr, setLoadErr] = useState('')
  const [busy, setBusy] = useState(false)
  const { toast } = useToast()

  const load = useCallback(async () => {
    try {
      const r = await api.backups(workload.id)
      setBackups(r.backups)
      setSlots(r.slots)
      setLoadErr('')
    } catch (ex) {
      setLoadErr(ex instanceof Error ? ex.message : 'failed to load backups')
    }
  }, [workload.id])

  useEffect(() => {
    load()
  }, [load])

  const run = async (fn: () => Promise<unknown>, ok: string) => {
    setBusy(true)
    try {
      await fn()
      toast(ok)
      await load()
    } catch (ex) {
      toast(ex instanceof Error ? ex.message : 'failed', 'error')
    } finally {
      setBusy(false)
    }
  }

  return (
    <div data-testid="backups-section">
      <div className="section">
        <h4 className="section-title">
          <HardDriveDownload size={16} aria-hidden="true" /> Backups
          {backups ? <span className="sub" style={{ fontWeight: 500 }}>— {backups.length} / {slots} slots used</span> : ''}
        </h4>
        {loadErr ? (
          <p className="error">{loadErr}</p>
        ) : backups === null ? (
          <p className="sub">Loading backups…</p>
        ) : backups.length === 0 ? (
          <p className="sub">No backups yet. A backup archives this workload's data; restore rolls it back to that archive.</p>
        ) : (
          <div className="table-wrap table-plain">
            <table className="table">
              <thead>
                <tr>
                  <th>Name</th>
                  <th>Size</th>
                  <th>Created</th>
                  <th aria-label="Actions" />
                </tr>
              </thead>
              <tbody>
                {backups.map((b) => (
                  <tr key={b.id}>
                    <td data-label="Name" className="cell-main">
                      <b>{b.name}</b>
                    </td>
                    <td data-label="Size">{(b.size_bytes / 1024).toFixed(1)} KB</td>
                    <td data-label="Created">{fmtDateTime(b.created_at)}</td>
                    <td data-label="Actions">
                      <div className="row-actions">
                        <button type="button" className="btn btn-sm" disabled={busy} onClick={() => run(() => api.restoreBackup(workload.id, b.id), 'Backup restored.')}>
                          <RotateCcw size={14} aria-hidden="true" /> Restore
                        </button>
                        <button type="button" className="btn btn-sm btn-danger" disabled={busy} onClick={() => run(() => api.deleteBackup(workload.id, b.id), 'Backup deleted.')}>
                          <Trash2 size={14} aria-hidden="true" /> Delete
                        </button>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        <div className="row-actions" style={{ marginTop: 10 }}>
          <input
            className="input"
            style={{ maxWidth: 220 }}
            placeholder="Backup name"
            value={name}
            onChange={(e) => setName(e.target.value)}
            aria-label="Backup name"
          />
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={busy || (backups !== null && backups.length >= slots)}
            onClick={() => run(() => api.createBackup(workload.id, name || 'backup'), 'Backup created.')}
          >
            Create backup
          </button>
        </div>
      </div>
    </div>
  )
}

/** Paid VPS snapshots (Phase 7): containers/VMs get NO backups on
 * the free tier — the plain sentence stays, and directly under it
 * sits the paid add-on it points at. */
export function SnapshotsSection({ workload }: { workload: Workload }) {
  const [snaps, setSnaps] = useState<SnapshotInfo[] | null>(null)
  const [price, setPrice] = useState(50)
  const [name, setName] = useState('')
  const [loadErr, setLoadErr] = useState('')
  const [busy, setBusy] = useState(false)
  const { toast } = useToast()

  const load = useCallback(async () => {
    try {
      const r = await api.snapshots(workload.id)
      setSnaps(r.snapshots)
      setPrice(r.price_cents_per_month)
      setLoadErr('')
    } catch (ex) {
      setLoadErr(ex instanceof Error ? ex.message : 'failed to load snapshots')
      setSnaps([])
    }
  }, [workload.id])

  useEffect(() => {
    load()
  }, [load])

  const run = async (fn: () => Promise<unknown>, ok: string) => {
    setBusy(true)
    try {
      await fn()
      toast(ok)
      await load()
    } catch (ex) {
      toast(ex instanceof Error ? ex.message : 'failed', 'error')
    } finally {
      setBusy(false)
    }
  }

  return (
    <div data-testid="snapshots-section">
      <div className="section">
        <h4 className="section-title">
          <Camera size={16} aria-hidden="true" /> Snapshots
          {snaps ? <span className="sub" style={{ fontWeight: 500 }}>— {snaps.length} active</span> : ''}
        </h4>
        <p className="sub">
          Backups are not included for containers/VMs on the free tier — snapshots are a paid add-on:{' '}
          <b>{eur(price)} per snapshot per month</b> from Funds, charged on creation and renewed monthly. A renewal
          that can't be charged deletes the snapshot. Restoring rolls the workload back and leaves it stopped;
          deleting a snapshot stops its billing (the current month is not refunded).
        </p>
        {loadErr ? (
          <p className="error">{loadErr}</p>
        ) : snaps === null ? (
          <p className="sub">Loading snapshots…</p>
        ) : snaps.length === 0 ? (
          <p className="sub">No snapshots yet.</p>
        ) : (
          <div className="table-wrap table-plain">
            <table className="table">
              <thead>
                <tr>
                  <th>Name</th>
                  <th>Price</th>
                  <th>Taken</th>
                  <th>Renews</th>
                  <th aria-label="Actions" />
                </tr>
              </thead>
              <tbody>
                {snaps.map((sn) => (
                  <tr key={sn.id}>
                    <td data-label="Name" className="cell-main">
                      <b>{sn.name}</b>
                    </td>
                    <td data-label="Price">{eur(sn.price_cents)}/month</td>
                    <td data-label="Taken">{fmtDateTime(sn.created_at)}</td>
                    <td data-label="Renews">{sn.next_charge_at ? fmtDateTime(sn.next_charge_at) : '—'}</td>
                    <td data-label="Actions">
                      <div className="row-actions">
                        <button
                          type="button"
                          className="btn btn-sm"
                          disabled={busy}
                          onClick={() => run(() => api.restoreSnapshot(workload.id, sn.id), 'Snapshot restored — workload left stopped.')}
                        >
                          <RotateCcw size={14} aria-hidden="true" /> Restore
                        </button>
                        <button
                          type="button"
                          className="btn btn-sm btn-danger"
                          disabled={busy}
                          onClick={() => run(() => api.deleteSnapshot(workload.id, sn.id), 'Snapshot deleted — billing stopped.')}
                        >
                          <Trash2 size={14} aria-hidden="true" /> Delete
                        </button>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        <div className="row-actions" style={{ marginTop: 10 }}>
          <input
            className="input"
            style={{ maxWidth: 220 }}
            placeholder="Snapshot name"
            value={name}
            onChange={(e) => setName(e.target.value)}
            aria-label="Snapshot name"
          />
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={busy}
            onClick={() =>
              run(
                () => api.createSnapshot(workload.id, name || 'snapshot', `web-snap-${Date.now()}-${Math.random().toString(36).slice(2)}`),
                `Snapshot created — ${eur(price)}/month from Funds.`,
              )
            }
          >
            Take snapshot — {eur(price)}/mo
          </button>
        </div>
      </div>
    </div>
  )
}

/** Log tail (Phase 3 endpoint, unused by the old UI): shown on the
 * detail page where the driver supports it (Docker agent + mock).
 * Drivers without log support answer with an error, which is shown
 * plainly instead of a fake empty log. */
export function LogsSection({ workload }: { workload: Workload }) {
  const [logs, setLogs] = useState<string | null>(null)
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)

  const load = useCallback(async () => {
    setBusy(true)
    try {
      const r = await api.logs(workload.id, 100)
      setLogs(r.logs)
      setErr('')
    } catch (ex) {
      setErr(ex instanceof Error ? ex.message : 'failed to load logs')
      setLogs(null)
    } finally {
      setBusy(false)
    }
  }, [workload.id])

  useEffect(() => {
    load()
  }, [load])

  return (
    <div data-testid="logs-section">
      <div className="section">
        <h4 className="section-title">
          Logs
          <button type="button" className="btn btn-sm" disabled={busy} onClick={load} style={{ marginLeft: 'auto' }}>
            Refresh
          </button>
        </h4>
        {err ? (
          <p className="sub">{err}</p>
        ) : logs === null ? (
          <p className="sub">Loading logs…</p>
        ) : (
          <pre className="log-view">{logs || '(no log output)'}</pre>
        )}
      </div>
    </div>
  )
}
