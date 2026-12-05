import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import App from './App'
import type { Workload } from './api'
import WorkloadCreatePage, { computePresets } from './pages/workloads/Create'
import WorkloadDetailPage from './pages/workloads/Detail'
import WorkloadListPage from './pages/workloads/List'
import { baseApp, renderPage } from './test-utils'

// Altare pass: wizard behaviour (category rail, size preset cards,
// sticky summary with pool impact), the list package band, the
// detail Limits section, and the exactly-five mobile bottom bar.

const POOL = {
  total_cpu_percent: 200, total_ram_mb: 2048, total_disk_mb: 20480,
  used_cpu_percent: 0, used_ram_mb: 0, used_disk_mb: 0,
  free_cpu_percent: 200, free_ram_mb: 2048, free_disk_mb: 20480, discord_bonus_ram_mb: 0,
}

const PLATFORM = {
  strict_enabled: true,
  default_region: 'Frankfurt, Germany',
  max_workloads_per_account: 10,
  lxc_caps: { cpu_percent: 1000, ram_mb: 65536, disk_mb: 102400, swap_mb: 0, pids_limit: 0 },
  docker_caps: { cpu_percent: 1000, ram_mb: 65536, disk_mb: 102400, swap_mb: 0, pids_limit: 512 },
  nodes: [
    { id: 'node-1', name: 'demo-node-1', driver: 'agent', status: 'online', location: 'Frankfurt, Germany (simulated)' },
  ],
}

function stubWizard() {
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    const json = (body: unknown) => ({ ok: true, status: 200, json: async () => body }) as Response
    if (url === '/api/templates') {
      return json({
        templates: [
          {
            id: 'minecraft-paper', name: 'Minecraft Paper', description: 'Paper server', image: 'itzg/minecraft-server:latest',
            container_ports: [25565], env: {}, category: 'games',
            default_cpu_percent: 50, default_ram_mb: 1024, default_disk_mb: 5120,
            min_cpu_percent: 25, min_ram_mb: 512, min_disk_mb: 1024,
          },
          {
            id: 'node-app', name: 'Node.js app', description: 'Node runtime', image: 'node:22-alpine',
            container_ports: [3000], env: {}, category: 'languages',
            default_cpu_percent: 25, default_ram_mb: 256, default_disk_mb: 1024,
            min_cpu_percent: 10, min_ram_mb: 128, min_disk_mb: 512,
          },
        ],
      })
    }
    if (url === '/api/vm-templates') {
      return json({
        vm_templates: [
          {
            id: 'debian-13', name: 'Debian 13', description: 'Debian cloud image', os_type: 'l26', template_vmid: 9001, disk_mb: 5120,
            default_cpu_percent: 50, default_ram_mb: 512, default_disk_mb: 5120,
            min_cpu_percent: 25, min_ram_mb: 256, min_disk_mb: 5120,
          },
        ],
      })
    }
    if (url === '/api/platform') return json(PLATFORM)
    return { ok: false, status: 404, json: async () => ({}) } as Response
  }))
}

describe('computePresets (Altare wizard)', () => {
  it('derives Starter/Balanced/Performance/Max from defaults and caps, deduped', () => {
    const caps = { cpu: 1000, ram: 65536, disk: 102400 }
    const p = computePresets({ cpu: 50, ram: 1024, disk: 5120 }, caps)
    expect(p.map((x) => x.name)).toEqual(['Starter', 'Balanced', 'Performance', 'Max'])
    expect(p[1]).toMatchObject({ cpu: 100, ram: 2048, disk: 10240 })
    expect(p[3]).toMatchObject({ cpu: 1000, ram: 65536, disk: 102400 })
    // When the cap clips everything onto the base, only one card remains.
    const tiny = computePresets({ cpu: 50, ram: 1024, disk: 5120 }, { cpu: 50, ram: 1024, disk: 5120 })
    expect(tiny.map((x) => x.name)).toEqual(['Starter'])
  })
})

describe('Altare create wizard', () => {
  beforeEach(stubWizard)
  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
  })

  it('filters software cards by the category rail', async () => {
    renderPage(<WorkloadCreatePage />, { app: { ...baseApp(), pool: POOL } })
    expect(await screen.findByTestId('software-card-game:minecraft-paper')).toBeTruthy()
    expect(screen.getByTestId('software-card-game:node-app')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Games' }))
    expect(screen.queryByTestId('software-card-game:node-app')).toBeNull()
    expect(screen.getByTestId('software-card-game:minecraft-paper')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Languages & Apps' }))
    expect(screen.queryByTestId('software-card-game:minecraft-paper')).toBeNull()
    expect(screen.getByTestId('software-card-game:node-app')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Machines' }))
    expect(screen.getByTestId('software-card-vm:debian-13')).toBeTruthy()
  })

  it('summary rail shows the VM pool impact at 2x before creating', async () => {
    renderPage(<WorkloadCreatePage />, { app: { ...baseApp(), pool: POOL } })
    fireEvent.click(await screen.findByTestId('software-card-vm:debian-13'))
    const impact = await screen.findByTestId('pool-impact')
    // Debian defaults are 50% CPU; a VM reserves 2x = 100% of the
    // 200% pool, so the bar reads 0% to 50% and reserves 100.
    expect(impact.textContent).toContain('0% to 50% of pool')
    expect(impact.textContent).toContain('reserves 100 %')
    const summary = screen.getByTestId('wizard-summary')
    expect(summary.textContent).toContain('Debian 13')
    expect(summary.textContent).toContain('Frankfurt, Germany')
    expect(summary.textContent).toContain('Automatic')
  })

  it('size preset cards drive the summary; over-pool presets are disabled with a reason', async () => {
    renderPage(<WorkloadCreatePage />, { app: { ...baseApp(), pool: POOL } })
    fireEvent.click(await screen.findByTestId('software-card-game:minecraft-paper'))
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))
    // Balanced doubles the Minecraft defaults: RAM 2048 == the whole
    // 2048 MB pool, so it still fits; Performance (4096) cannot.
    const perf = screen.getByTestId('size-card-performance') as HTMLButtonElement
    expect(perf.disabled).toBe(true)
    expect(perf.textContent).toContain('Exceeds your remaining pool')
    fireEvent.click(screen.getByTestId('size-card-balanced'))
    const summary = screen.getByTestId('wizard-summary')
    expect(summary.textContent).toContain('2048 MB')
    expect(summary.textContent).toContain('100%')
  })

  it('over-pool custom size disables Create with the exact reason', async () => {
    renderPage(<WorkloadCreatePage />, { app: { ...baseApp(), pool: POOL } })
    fireEvent.click(await screen.findByTestId('software-card-game:minecraft-paper'))
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))
    fireEvent.click(screen.getByTestId('size-card-custom'))
    fireEvent.change(screen.getByLabelText(/RAM MB/), { target: { value: '4096' } })
    const create = screen.getByRole('button', { name: 'Create workload' }) as HTMLButtonElement
    expect(create.disabled).toBe(true)
    expect(screen.getByTestId('pool-impact').textContent).toContain(
      'Needs 4096 MB RAM but only 2048 MB remains in your pool.',
    )
  })

  it('node step lists registry nodes and the summary names the pinned node', async () => {
    renderPage(<WorkloadCreatePage />, { app: { ...baseApp(), pool: POOL } })
    fireEvent.click(await screen.findByTestId('software-card-game:minecraft-paper'))
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))
    const card = await screen.findByTestId('node-card-node-1')
    expect(card.textContent).toContain('demo-node-1')
    expect(card.textContent).toContain('Frankfurt, Germany (simulated)')
    fireEvent.click(card)
    const summary = screen.getByTestId('wizard-summary')
    expect(summary.textContent).toContain('demo-node-1')
    expect(summary.textContent).toContain('Frankfurt, Germany (simulated)')
  })

  it('marks LXC and Docker picks as Dedicated while strict limits are on', async () => {
    renderPage(<WorkloadCreatePage />, { app: { ...baseApp(), pool: POOL } })
    fireEvent.click(await screen.findByTestId('software-card-game:minecraft-paper'))
    expect(await screen.findByTestId('dedicated-note')).toBeTruthy()
  })
})

describe('Altare list package band + detail limits', () => {
  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
  })

  it('leads the workloads list with pool meters and the quota count', async () => {
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url === '/api/platform') return { ok: true, status: 200, json: async () => PLATFORM } as Response
      return { ok: false, status: 404, json: async () => ({}) } as Response
    }))
    const w = {
      id: 'w1', name: 'mc', kind: 'game', cpu_percent: 50, ram_mb: 1024, disk_mb: 5120,
      state: 'running', driver: 'agent', created_at: '',
    } as Workload
    renderPage(<WorkloadListPage />, { app: { ...baseApp(), pool: POOL, workloads: [w] } })
    const band = await screen.findByTestId('pool-band')
    expect(band.textContent).toContain('Package usage')
    expect((await screen.findByTestId('workload-quota')).textContent).toContain('1 / 10 workloads')
  })

  it('shows reserved vs enforced limits with the Dedicated badge', async () => {
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.endsWith('/limits')) {
        return {
          ok: true, status: 200,
          json: async () => ({
            workload_id: 'w1', strict: true, dedicated: true,
            reserved: { cpu_percent: 50, ram_mb: 1024, disk_mb: 5120, swap_mb: 0, pids_limit: 512 },
            enforced: { cpu_percent: 50, ram_mb: 1024, disk_mb: 0, swap_mb: 0, pids_limit: 512 },
          }),
        } as Response
      }
      return { ok: false, status: 404, json: async () => ({}) } as Response
    }))
    const w = {
      id: 'w1', name: 'mc', kind: 'game', cpu_percent: 50, ram_mb: 1024, disk_mb: 5120,
      state: 'running', driver: 'agent', provider_id: 'agent:abc', created_at: '',
    } as Workload
    renderPage(<WorkloadDetailPage />, {
      app: { ...baseApp(), pool: POOL, workloads: [w] },
      route: '/workloads/w1',
      path: '/workloads/:id',
    })
    const section = await screen.findByTestId('limits-section')
    expect(await screen.findByTestId('dedicated-badge')).toBeTruthy()
    expect(section.textContent).toContain('enforced 1024 MB')
    expect(section.textContent).toContain('Dedicated allocation')
  })
})

describe('Mobile bottom bar (owner spec)', () => {
  const ACCOUNT = {
    id: 'a1', username: 'qa', role: 'user', tier: 'free', discord_linked: false,
    created_at: '2026-12-04T00:00:00Z',
  }
  beforeEach(() => {
    localStorage.clear()
    localStorage.setItem('scp_token', 'test-token')
    window.history.pushState(null, '', '/')
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      let body: unknown = {}
      if (url === '/api/accounts/me') body = ACCOUNT
      else if (url === '/api/pool') body = { pool: POOL, suspension: null, runtime: null }
      else if (url === '/api/workloads') body = { workloads: [] }
      else if (url === '/api/wallet') body = { balances: { credits: 0, tokens: 0, funds: 0 }, entries: [] }
      return { ok: true, status: 200, json: async () => body } as Response
    }))
  })
  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
  })

  it('has exactly five tabs: Home, Workloads, Claims, Wallet, Menu', async () => {
    render(<App />)
    const nav = await screen.findByTestId('bottom-nav')
    const tabs = Array.from(nav.children)
    expect(tabs.length).toBe(5)
    expect(tabs.map((t) => t.textContent?.trim())).toEqual(['Home', 'Workloads', 'Claims', 'Wallet', 'Menu'])
    // Menu opens the offcanvas drawer with everything else.
    fireEvent.click(within(nav).getByRole('button', { name: 'Menu' }))
    expect(await screen.findByRole('dialog', { name: 'Navigation menu' })).toBeTruthy()
  })
})
