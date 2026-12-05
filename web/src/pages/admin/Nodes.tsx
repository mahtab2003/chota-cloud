import { useState } from 'react'
import { Server } from 'lucide-react'
import { api, type NodeInfo } from '../../api'
import { Meter } from '../../components/PoolMeters'
import { useToast } from '../../app/Toasts'
import { EmptyState, PageHeader, StateBadge } from '../../app/ui'
import { PaginationControls, useServerPagination } from '../../app/pagination'

interface NodeForm {
  name: string
  endpoint: string
  pve_node: string
  capacity_cpu_percent: number
  capacity_ram_mb: number
  capacity_disk_mb: number
  location: string
}

function formOf(n: NodeInfo): NodeForm {
  return {
    name: n.name, endpoint: n.endpoint ?? '', pve_node: n.pve_node ?? '',
    capacity_cpu_percent: n.capacity_cpu_percent, capacity_ram_mb: n.capacity_ram_mb,
    capacity_disk_mb: n.capacity_disk_mb, location: n.location ?? '',
  }
}

/** Admin fleet view: registered nodes, heartbeat status, capacity
 * vs reported usage — server-paginated — plus the hardening CRUD:
 * edit (name, endpoint, Proxmox node, capacities) and delete via
 * PUT/DELETE /api/admin/nodes/{id}. */
export default function NodesPage() {
  const { toast } = useToast()
  const pager = useServerPagination<NodeInfo>(async (page, pageSize) => api.nodesPaged(page, pageSize), [], 9)
  const [editingId, setEditingId] = useState<string | null>(null)
  const [form, setForm] = useState<NodeForm | null>(null)
  const [confirmDeleteId, setConfirmDeleteId] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const nodes = pager.pageItems

  const save = async (e: React.FormEvent, id: string) => {
    e.preventDefault()
    if (!form) return
    setBusy(true)
    try {
      await api.adminUpdateNode(id, form)
      toast('Node saved.')
      setEditingId(null)
      pager.reload()
    } catch (ex) {
      toast(ex instanceof Error ? ex.message : 'save failed', 'error')
    } finally {
      setBusy(false)
    }
  }

  const del = async (n: NodeInfo) => {
    setBusy(true)
    try {
      await api.adminDeleteNode(n.id)
      toast(`Node ${n.name} deleted.`, 'info')
      setConfirmDeleteId(null)
      pager.reload()
    } catch (ex) {
      toast(ex instanceof Error ? ex.message : 'delete failed', 'error')
      setConfirmDeleteId(null)
    } finally {
      setBusy(false)
    }
  }

  const num = (label: string, key: keyof NodeForm) => (
    <label className="field">
      <span className="field-label">{label}</span>
      <input
        className="input"
        type="number"
        value={form?.[key] as number}
        onChange={(e) => form && setForm({ ...form, [key]: Number(e.target.value) })}
      />
    </label>
  )

  return (
    <>
      <PageHeader
        title="Nodes"
        sub="Nodes are registered by an admin via the API and report usage by heartbeat. A node is “online” while its heartbeat is fresh. Containers are placed on an online Proxmox node and game/app workloads on an online Docker agent node automatically; with no node online they use the mock driver."
      />
      {pager.loading && nodes.length === 0 ? (
        <p className="sub">Loading nodes…</p>
      ) : pager.total === 0 ? (
        <EmptyState
          icon={Server}
          title="No nodes registered"
          text="Register one with POST /api/admin/nodes — containers will keep using the mock driver until a Proxmox node is online."
        />
      ) : (
        <>
          <div className="grid-2">
            {nodes.map((n) => (
              <div className="card" key={n.id} data-testid="node-card">
                <div className="card-head">
                  <div className="ch-main">
                    <h3>{n.name}</h3>
                    <p className="sub">
                      {n.driver === 'proxmox'
                        ? `${n.endpoint ?? ''} · node ${n.pve_node ?? ''}`
                        : n.driver === 'agent'
                          ? `${n.endpoint ?? ''} · Docker node agent`
                          : 'in-process dev driver'}{' '}
                      {n.location ? ` · ${n.location}` : ''} · {n.running_count} running · last heartbeat{' '}
                      {n.last_heartbeat_at ? new Date(n.last_heartbeat_at).toLocaleTimeString() : 'never'}
                    </p>
                  </div>
                  <span style={{ display: 'flex', gap: 6 }}>
                    <StateBadge state={n.status} />
                    <span className="badge">{n.driver === 'proxmox' ? 'Proxmox VE' : n.driver === 'agent' ? 'Docker agent' : 'Mock'}</span>
                  </span>
                </div>
                <Meter label="CPU" used={n.used_cpu_percent} total={n.capacity_cpu_percent} unit="%" />
                <Meter label="Memory" used={n.used_ram_mb} total={n.capacity_ram_mb} unit="MB" />
                <Meter label="Disk" used={n.used_disk_mb} total={n.capacity_disk_mb} unit="MB" />
                <div className="row-actions" style={{ marginTop: 12 }}>
                  <button
                    type="button"
                    className="btn btn-sm"
                    disabled={busy}
                    onClick={() => {
                      setEditingId(n.id)
                      setForm(formOf(n))
                    }}
                  >
                    Edit
                  </button>
                  {confirmDeleteId === n.id ? (
                    <>
                      <button type="button" className="btn btn-sm btn-danger" disabled={busy} onClick={() => del(n)}>
                        Confirm delete
                      </button>
                      <button type="button" className="btn btn-sm" disabled={busy} onClick={() => setConfirmDeleteId(null)}>
                        Cancel
                      </button>
                    </>
                  ) : (
                    <button type="button" className="btn btn-sm btn-danger" disabled={busy} onClick={() => setConfirmDeleteId(n.id)}>
                      Delete
                    </button>
                  )}
                </div>
                {editingId === n.id && form && (
                  <form onSubmit={(e) => save(e, n.id)} style={{ marginTop: 12 }}>
                    <div className="form-grid">
                      <label className="field">
                        <span className="field-label">Name</span>
                        <input className="input" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} required />
                      </label>
                      <label className="field">
                        <span className="field-label">Endpoint</span>
                        <input className="input" value={form.endpoint} onChange={(e) => setForm({ ...form, endpoint: e.target.value })} />
                      </label>
                      <label className="field">
                        <span className="field-label">Proxmox node</span>
                        <input className="input" value={form.pve_node} onChange={(e) => setForm({ ...form, pve_node: e.target.value })} />
                      </label>
                      {num('Capacity CPU %', 'capacity_cpu_percent')}
                      {num('Capacity RAM MB', 'capacity_ram_mb')}
                      {num('Capacity disk MB', 'capacity_disk_mb')}
                      <label className="field">
                        <span className="field-label">Location (region)</span>
                        <input className="input" value={form.location} onChange={(e) => setForm({ ...form, location: e.target.value })} placeholder="e.g. Frankfurt, Germany" />
                      </label>
                    </div>
                    <div className="row-actions" style={{ marginTop: 10 }}>
                      <button className="btn btn-primary btn-sm" type="submit" disabled={busy}>
                        Save node
                      </button>
                      <button className="btn btn-sm" type="button" disabled={busy} onClick={() => setEditingId(null)}>
                        Cancel
                      </button>
                    </div>
                  </form>
                )}
              </div>
            ))}
          </div>
          <PaginationControls {...pager} />
        </>
      )}
    </>
  )
}
