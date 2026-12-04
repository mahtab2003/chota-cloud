import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { engineLabel, type Workload } from './api'
import { NodesPage } from './App'

describe('engineLabel', () => {
  const base = { id: 'w1', name: 'ct', kind: 'container', cpu_percent: 25, ram_mb: 256, disk_mb: 1024, state: 'stopped', created_at: '' } as Workload
  it('labels proxmox workloads as Proxmox LXC', () => {
    expect(engineLabel({ ...base, driver: 'proxmox', provider_id: 'pve:pve1:200' })).toBe('Proxmox LXC')
  })
  it('labels mock and legacy workloads as Mock driver', () => {
    expect(engineLabel({ ...base, driver: 'mock' })).toBe('Mock driver')
    expect(engineLabel({ ...base })).toBe('Mock driver')
  })
})

describe('NodesPage', () => {
  beforeEach(() => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) => {
        if (url === '/api/admin/nodes') {
          return {
            ok: true,
            status: 200,
            json: async () => ({
              nodes: [
                {
                  id: 'n1', name: 'pve-frankfurt-1', driver: 'proxmox', endpoint: 'https://pve.example:8006', pve_node: 'pve1',
                  capacity_cpu_percent: 400, capacity_ram_mb: 8192, capacity_disk_mb: 102400,
                  used_cpu_percent: 50, used_ram_mb: 1024, used_disk_mb: 2048, running_count: 3,
                  status: 'online', last_heartbeat_at: '2026-12-04T12:00:00Z', created_at: '2026-12-04T00:00:00Z',
                },
                {
                  id: 'n2', name: 'dev-mock', driver: 'mock',
                  capacity_cpu_percent: 200, capacity_ram_mb: 4096, capacity_disk_mb: 51200,
                  used_cpu_percent: 0, used_ram_mb: 0, used_disk_mb: 0, running_count: 0,
                  status: 'offline', created_at: '2026-12-04T00:00:00Z',
                },
              ],
            }),
          } as Response
        }
        return { ok: false, status: 404, json: async () => ({}) } as Response
      }),
    )
  })
  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
  })

  it('renders node status, driver and usage from the admin API', async () => {
    render(<NodesPage />)
    expect(await screen.findByText('pve-frankfurt-1')).toBeTruthy()
    expect(screen.getByText('online')).toBeTruthy()
    expect(screen.getByText('offline')).toBeTruthy()
    expect(screen.getByText('Proxmox VE')).toBeTruthy()
    expect(screen.getAllByTestId('node-card')).toHaveLength(2)
  })
})
