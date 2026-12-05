import { cleanup, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { engineLabel, type Workload } from './api'
import NodesPage from './pages/admin/Nodes'
import { renderPage } from './test-utils'

// Ported to the redesign: NodesPage moved from App.tsx to
// pages/admin/Nodes.tsx (route /admin/nodes). Assertions unchanged.

describe('engineLabel', () => {
  const base = { id: 'w1', name: 'x', kind: 'container', cpu_percent: 25, ram_mb: 256, disk_mb: 1024, state: 'running', created_at: '' } as Workload
  it('labels Proxmox CTs honestly', () => {
    expect(engineLabel({ ...base, driver: 'proxmox', provider_id: 'pvect:pve1:101' })).toBe('Proxmox LXC')
  })
  it('labels mock workloads honestly', () => {
    expect(engineLabel({ ...base, driver: 'mock', provider_id: 'mock-ct-1' })).toBe('Mock driver')
  })
})

function stubNodes() {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string) => {
      if (url.startsWith('/api/admin/nodes')) {
        return {
          ok: true,
          status: 200,
          json: async () => ({
            nodes: [
              { id: 'n1', name: 'pve1', driver: 'proxmox', endpoint: 'https://pve1:8006', status: 'online', running_count: 2, capacity_cpu_percent: 400, capacity_ram_mb: 8192, capacity_disk_mb: 51200, used_cpu_percent: 50, used_ram_mb: 1024, used_disk_mb: 5120, last_heartbeat_at: '2026-12-04T10:00:00Z', created_at: '' },
              { id: 'n2', name: 'pve2', driver: 'proxmox', endpoint: 'https://pve2:8006', status: 'offline', running_count: 0, capacity_cpu_percent: 400, capacity_ram_mb: 8192, capacity_disk_mb: 51200, used_cpu_percent: 0, used_ram_mb: 0, used_disk_mb: 0, last_heartbeat_at: '2026-12-04T08:00:00Z', created_at: '' },
            ],
            total: 2, page: 1, page_size: 9,
          }),
        } as Response
      }
      return { ok: false, status: 404, json: async () => ({}) } as Response
    }),
  )
}

describe('NodesPage', () => {
  beforeEach(stubNodes)
  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
  })

  it('renders node registry rows with heartbeat state', async () => {
    renderPage(<NodesPage />)
    expect(await screen.findByText('pve1')).toBeTruthy()
    expect(screen.getByText('pve2')).toBeTruthy()
    expect(screen.getAllByTestId('node-card')).toHaveLength(2)
    expect(screen.getByText('online')).toBeTruthy()
    expect(screen.getByText('offline')).toBeTruthy()
    expect(screen.getAllByText('Proxmox VE').length).toBeGreaterThan(0)
  })
})
