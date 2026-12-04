import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { engineLabel, type Workload } from './api'
import { NodesPage, WorkloadsPage } from './App'

describe('engineLabel (Phase 3)', () => {
  const base = { id: 'w1', name: 'g', kind: 'game', cpu_percent: 25, ram_mb: 256, disk_mb: 1024, state: 'stopped', created_at: '' } as Workload
  it('labels agent workloads as Docker agent', () => {
    expect(engineLabel({ ...base, driver: 'agent', provider_id: 'agent:abc123' })).toBe('Docker agent')
  })
})

const TEMPLATES = {
  templates: [
    {
      id: 'minecraft-paper', name: 'Minecraft Java (Paper)', description: 'Paper server', image: 'itzg/minecraft-server:latest',
      container_ports: [25565], env: { EULA: 'TRUE' },
      min_cpu_percent: 50, min_ram_mb: 512, min_disk_mb: 2048,
      default_cpu_percent: 50, default_ram_mb: 512, default_disk_mb: 2048,
    },
    {
      id: 'node-app', name: 'Node.js app', description: 'Node app', image: 'node:22-alpine',
      container_ports: [3000], env: { NODE_ENV: 'production' },
      min_cpu_percent: 25, min_ram_mb: 256, min_disk_mb: 1024,
      default_cpu_percent: 25, default_ram_mb: 256, default_disk_mb: 1024,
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
      if (url === '/api/admin/nodes') {
        return {
          ok: true,
          status: 200,
          json: async () => ({
            nodes: [
              {
                id: 'n3', name: 'agent-berlin-1', driver: 'agent', endpoint: 'http://agent1:9100',
                capacity_cpu_percent: 400, capacity_ram_mb: 8192, capacity_disk_mb: 102400,
                used_cpu_percent: 50, used_ram_mb: 512, used_disk_mb: 0, running_count: 1,
                status: 'online', last_heartbeat_at: '2026-12-04T12:00:00Z', created_at: '2026-12-04T00:00:00Z',
              },
            ],
          }),
        } as Response
      }
      return { ok: false, status: 404, json: async () => ({}) } as Response
    }),
  )
}

describe('NodesPage (Phase 3 agent nodes)', () => {
  beforeEach(stubFetch)
  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
  })

  it('renders a Docker agent node alongside the fleet', async () => {
    render(<NodesPage />)
    expect(await screen.findByText('agent-berlin-1')).toBeTruthy()
    expect(screen.getByText('Docker agent')).toBeTruthy()
    expect(screen.getByText(/Docker node agent/)).toBeTruthy()
    expect(screen.getAllByTestId('node-card')).toHaveLength(1)
  })
})

describe('WorkloadsPage template picker (Phase 3)', () => {
  beforeEach(stubFetch)
  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
  })

  it('shows the template picker for game kind and applies template defaults', async () => {
    render(<WorkloadsPage workloads={[]} refresh={() => {}} suspended={false} />)
    // Kind starts at "container": no template picker yet.
    expect(screen.queryByTestId('template-picker')).toBeNull()
    const kindSelect = screen.getByLabelText(/Kind/)
    fireEvent.change(kindSelect, { target: { value: 'game' } })
    const picker = await screen.findByTestId('template-picker')
    fireEvent.change(picker, { target: { value: 'minecraft-paper' } })
    // Template info line + defaults applied to the size fields.
    expect(await screen.findByText(/itzg\/minecraft-server:latest/)).toBeTruthy()
    const ram = screen.getByLabelText(/RAM MB/) as HTMLInputElement
    expect(ram.value).toBe('512')
    const cpu = screen.getByLabelText(/CPU %/) as HTMLInputElement
    expect(cpu.value).toBe('50')
  })

  it('renders template provenance on workload cards', async () => {
    const w = {
      id: 'w9', name: 'mc', kind: 'game', cpu_percent: 50, ram_mb: 512, disk_mb: 2048, state: 'running',
      driver: 'agent', provider_id: 'agent:abc', template_id: 'minecraft-paper',
      image: 'itzg/minecraft-server:latest', ports: [20000], created_at: '',
    } as Workload
    render(<WorkloadsPage workloads={[w]} refresh={() => {}} suspended={false} />)
    expect(await screen.findByText(/Template minecraft-paper/)).toBeTruthy()
    expect(screen.getByText(/host port\(s\) 20000/)).toBeTruthy()
    expect(screen.getByText('Docker agent')).toBeTruthy()
  })
})
