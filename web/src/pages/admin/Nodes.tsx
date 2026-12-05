import { useEffect, useState } from 'react'
import { Server } from 'lucide-react'
import { api, type NodeInfo } from '../../api'
import { Meter } from '../../components/PoolMeters'
import { EmptyState, ErrorState, PageHeader, StateBadge } from '../../app/ui'
import { PaginationControls, usePagination } from '../../app/pagination'

/** Admin fleet view (Phase 2, redesign): registered nodes,
 * heartbeat status, capacity vs reported usage. Registration is an
 * API action; this page is the read model, paginated. */
export default function NodesPage() {
  const [nodes, setNodes] = useState<NodeInfo[] | null>(null)
  const [err, setErr] = useState('')
  const load = () => {
    setErr('')
    api.nodes().then((r) => setNodes(r.nodes)).catch((ex) => setErr(ex instanceof Error ? ex.message : 'failed'))
  }
  useEffect(load, [])
  const pager = usePagination(nodes ?? [], 9)
  if (err) return <ErrorState message={err} onRetry={load} />
  return (
    <>
      <PageHeader
        title="Nodes"
        sub="Nodes are registered by an admin via the API and report usage by heartbeat. A node is “online” while its heartbeat is fresh. Containers are placed on an online Proxmox node and game/app workloads on an online Docker agent node automatically; with no node online they use the mock driver."
      />
      {nodes === null ? (
        <p className="sub">Loading nodes…</p>
      ) : nodes.length === 0 ? (
        <EmptyState
          icon={Server}
          title="No nodes registered"
          text="Register one with POST /api/admin/nodes — containers will keep using the mock driver until a Proxmox node is online."
        />
      ) : (
        <>
          <div className="grid-2">
            {pager.pageItems.map((n) => (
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
                      · {n.running_count} running · last heartbeat{' '}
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
              </div>
            ))}
          </div>
          <PaginationControls {...pager} />
        </>
      )}
    </>
  )
}
