import { cleanup, fireEvent, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { engineLabel, type Workload } from './api'
import NodesPage from './pages/admin/Nodes'
import WorkloadCreatePage from './pages/workloads/Create'
import WorkloadDetailPage from './pages/workloads/Detail'
import { baseApp, renderPage } from './test-utils'

// Ported to the redesign: the create form is now its own page
// (/workloads/new) and template/ports provenance lives on the detail
// page (/workloads/:id) as a definition list instead of one card line
// — assertions check the same facts in the new layout.

describe('engineLabel (Phase 3)', () => {
  const base = { id: 'w1', name: 'x', kind: 'game', cpu_percent: 25, ram_mb: 512, disk_mb: 1024, state: 'running', created_at: '' } as Workload
  it('labels agent game workloads as Docker agent', () => {
    expect(engineLabel({ ...base, driver: 'agent', provider_id: 'agentct:node1:1' })).toBe('Docker agent')
  })
})

const TEMPLATES = {
  templates: [
    {
      id: 'minecraft-paper', name: 'Minecraft Paper', description: 'Paper server', image: 'itzg/minecraft-server:latest',
      kind: 'game', container_port: 25565, container_ports: [25565], default_cpu_percent: 50, default_ram_mb: 1024, default_disk_mb: 5120,
      min_cpu_percent: 25, min_ram_mb: 512, min_disk_mb: 1024,
    },
    {
      id: 'node-app', name: 'Node.js app', description: 'Node runtime', image: 'node:22-alpine',
      kind: 'container', container_port: 3000, container_ports: [3000], default_cpu_percent: 25, default_ram_mb: 256, default_disk_mb: 1024,
      min_cpu_percent: 10, min_ram_mb: 128, min_disk_mb: 512,
    },
  ],
}

function stubFetch() {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string) => {
      if (url === '/api/templates') {
        return { ok: true, status: 200, json: async () => TEMPLATES } as Response
      }
      if (url === '/api/vm-templates') {
        return { ok: true, status: 200, json: async () => ({ vm_templates: [] }) } as Response
      }
      if (url.startsWith('/api/admin/nodes')) {
        return {
          ok: true,
          status: 200,
          json: async () => ({
            nodes: [
              { id: 'n1', name: 'node1', driver: 'agent', endpoint: 'http://agent1:9100', status: 'online', running_count: 1, capacity_cpu_percent: 400, capacity_ram_mb: 8192, capacity_disk_mb: 51200, used_cpu_percent: 25, used_ram_mb: 512, used_disk_mb: 1024, last_heartbeat_at: '2026-12-04T10:00:00Z', created_at: '' },
            ],
            total: 1, page: 1, page_size: 9,
          }),
        } as Response
      }
      if (url.endsWith('/backups')) return { ok: true, status: 200, json: async () => ({ backups: [], slots: 5 }) } as Response
      if (url.endsWith('/snapshots')) return { ok: true, status: 200, json: async () => ({ snapshots: [], price_cents_per_month: 50 }) } as Response
      return { ok: false, status: 404, json: async () => ({}) } as Response
    }),
  )
}

describe('WorkloadCreatePage template picker (Phase 3)', () => {
  beforeEach(stubFetch)
  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
  })

  it('applies template defaults and minimums to the size fields', async () => {
    renderPage(<WorkloadCreatePage />)
    // Altare wizard: the template is a software card on step 1.
    fireEvent.click(await screen.findByTestId('software-card-game:minecraft-paper'))
    // Template info names the image it will run (card blurb + detail line).
    expect((await screen.findAllByText(/itzg\/minecraft-server:latest/)).length).toBeGreaterThan(0)
    // Walk to Resources (step 3) and open the Custom size inputs.
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))
    fireEvent.click(screen.getByTestId('size-card-custom'))
    const ram = screen.getByLabelText(/RAM MB/) as HTMLInputElement
    expect(ram.value).toBe('1024')
    const cpu = screen.getByLabelText(/CPU %/) as HTMLInputElement
    expect(cpu.value).toBe('50')
    // The size field's minimum is the template minimum.
    fireEvent.change(ram, { target: { value: '256' } })
    expect(ram.getAttribute('min')).toBe('512')
  })
})

describe('WorkloadDetailPage template provenance (Phase 3)', () => {
  beforeEach(stubFetch)
  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
  })

  it('shows template, ports and engine on the detail page', async () => {
    const w = {
      id: 'w9', name: 'mc', kind: 'game', cpu_percent: 50, ram_mb: 1024, disk_mb: 5120, state: 'running',
      driver: 'agent', provider_id: 'agentct:node1:1', template_id: 'minecraft-paper', ports: [20000], created_at: '',
    } as Workload
    renderPage(<WorkloadDetailPage />, {
      app: { ...baseApp(), workloads: [w], pool: { total_cpu_percent: 100, total_ram_mb: 1024, total_disk_mb: 10240, used_cpu_percent: 0, used_ram_mb: 0, used_disk_mb: 0, free_cpu_percent: 100, free_ram_mb: 1024, free_disk_mb: 10240, discord_bonus_ram_mb: 0 } },
      route: '/workloads/w9',
      path: '/workloads/:id',
    })
    expect(await screen.findByText('minecraft-paper')).toBeTruthy()
    expect(screen.getByText('20000')).toBeTruthy()
    expect(screen.getAllByText('Docker agent').length).toBeGreaterThan(0)
  })
})

describe('NodesPage agent driver (Phase 3)', () => {
  beforeEach(stubFetch)
  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
  })

  it('labels agent nodes as Docker node agent', async () => {
    renderPage(<NodesPage />)
    expect(await screen.findByText('node1')).toBeTruthy()
    expect(screen.getByText(/Docker node agent/)).toBeTruthy()
  })
})
