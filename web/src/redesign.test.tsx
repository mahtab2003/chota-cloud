import { cleanup, fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { parseChangeDetail } from './pages/admin/Audit'
import AdminAuditPage from './pages/admin/Audit'
import AdminProvidersPage from './pages/admin/Providers'
import AdminRolesPage from './pages/admin/Roles'
import AdminSettingsPage from './pages/admin/Settings'
import WorkloadCreatePage from './pages/workloads/Create'
import WorkloadListPage from './pages/workloads/List'
import { baseApp, renderPage } from './test-utils'

// New tests for the redesign itself: pagination (server-side since
// the hardening phase — the list endpoint takes ?page=&page_size=
// and its total drives the pager), create page validation, the
// admin settings / providers / roles pages (shells in the redesign,
// fully wired in the hardening phase — the wired behaviour is
// covered in hardening.test.tsx), and the audit before → after
// diff view.

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

function json(body: unknown) {
  return { ok: true, status: 200, json: async () => body } as Response
}

const POOL = {
  total_cpu_percent: 100, total_ram_mb: 1024, total_disk_mb: 10240,
  used_cpu_percent: 0, used_ram_mb: 0, used_disk_mb: 0,
  free_cpu_percent: 100, free_ram_mb: 1024, free_disk_mb: 10240, discord_bonus_ram_mb: 0,
}

describe('Workload list pagination (redesign)', () => {
  it('pages server-side: requests carry page params and total drives the pager', async () => {
    const workloads = Array.from({ length: 12 }, (_, i) => ({
      id: `w${i + 1}`, name: `srv-${String(i + 1).padStart(2, '0')}`, kind: 'container',
      cpu_percent: 25, ram_mb: 256, disk_mb: 1024, state: 'stopped',
      driver: 'mock', provider_id: `mock-${i + 1}`, created_at: '2026-12-04T00:00:00Z',
    }))
    const urls: string[] = []
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      urls.push(url)
      if (url.startsWith('/api/workloads?')) {
        const q = new URLSearchParams(url.split('?')[1])
        const page = Number(q.get('page') ?? 1)
        const size = Number(q.get('page_size') ?? 10)
        return json({
          workloads: workloads.slice((page - 1) * size, page * size),
          total: workloads.length, page, page_size: size,
        })
      }
      return { ok: false, status: 404, json: async () => ({}) } as Response
    }))
    renderPage(<WorkloadListPage />, { app: { ...baseApp(), workloads: workloads as never, pool: POOL } })
    expect(await screen.findByText('srv-01')).toBeTruthy()
    // Default page size 10: first page shows 10 rows, total from server.
    expect(screen.getByText(/1–10 of 12/)).toBeTruthy()
    expect(screen.queryByText('srv-11')).toBeNull()
    expect(urls.some((u) => u === '/api/workloads?page=1&page_size=10')).toBe(true)
    fireEvent.click(screen.getByRole('button', { name: 'Next page' }))
    expect(await screen.findByText('srv-11')).toBeTruthy()
    expect(screen.getByText(/11–12 of 12/)).toBeTruthy()
    expect(urls.some((u) => u === '/api/workloads?page=2&page_size=10')).toBe(true)
    // Page size selector re-fetches with the new size, back on page 1.
    fireEvent.change(screen.getByLabelText('Items per page'), { target: { value: '25' } })
    expect(await screen.findByText('srv-01')).toBeTruthy()
    expect(screen.getByText(/1–12 of 12/)).toBeTruthy()
    expect(urls.some((u) => u === '/api/workloads?page=1&page_size=25')).toBe(true)
  })
})

describe('Workload create validation (redesign)', () => {
  function stubCatalogues(calls: string[]) {
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      if (init?.method === 'POST') calls.push(url)
      if (url === '/api/templates') {
        return json({
          templates: [{
            id: 'minecraft-paper', name: 'Minecraft Paper', description: 'Paper server', image: 'itzg/minecraft-server:latest',
            kind: 'game', container_port: 25565, container_ports: [25565], default_cpu_percent: 50, default_ram_mb: 1024, default_disk_mb: 5120,
            min_cpu_percent: 25, min_ram_mb: 512, min_disk_mb: 1024,
          }],
        })
      }
      if (url === '/api/vm-templates') return json({ vm_templates: [] })
      return { ok: false, status: 404, json: async () => ({}) } as Response
    }))
  }

  it('blocks submit with inline errors and never posts', async () => {
    const calls: string[] = []
    stubCatalogues(calls)
    renderPage(<WorkloadCreatePage />, { app: { ...baseApp(), pool: POOL } })
    fireEvent.click(await screen.findByRole('button', { name: 'Create workload' }))
    expect(await screen.findByText('Give the workload a name.')).toBeTruthy()
    expect(calls).toEqual([])
  })

  it('flags sizes below the template minimum', async () => {
    const calls: string[] = []
    stubCatalogues(calls)
    renderPage(<WorkloadCreatePage />, { app: { ...baseApp(), pool: POOL } })
    // Altare wizard: pick the template card, walk to Resources,
    // open Custom and drop RAM below the template minimum.
    fireEvent.click(await screen.findByTestId('software-card-game:minecraft-paper'))
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))
    fireEvent.click(screen.getByTestId('size-card-custom'))
    fireEvent.change(screen.getByLabelText(/RAM MB/), { target: { value: '256' } })
    fireEvent.click(screen.getByRole('button', { name: 'Create workload' }))
    // Shown both as the field error and in the summary rail's error list.
    expect((await screen.findAllByText(/Template minimum is 512 MB RAM/)).length).toBeGreaterThan(0)
    expect(calls).toEqual([])
  })
})

const CONFIG = [
  { key: 'pool.starter_cpu', kind: 'int', default: '100', min: 1, max: 100000, description: 'Starter pool CPU percent granted at signup', value: '100', source: 'default' },
  { key: 'rewards.boost_tokens', kind: 'int', default: '500', min: 0, max: 1000000, description: 'Tokens per verified Discord server boost (DECIDED)', value: '500', source: 'admin', updated_by: 'admin', updated_at: '2026-12-05T00:00:00Z' },
]

function stubAdminPages() {
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url === '/api/admin/config') return json({ config: CONFIG })
    if (url === '/api/admin/providers') {
      return json({
        providers: [{ id: 'fake-link', name: 'FakeLink (dev provider)', type: 'fake', payout_tokens: 1, daily_cap: 0, enabled: true, config: 'FAKE provider' }],
      })
    }
    if (url === '/api/admin/roles') {
      return json({
        roles: [
          { name: 'admin', description: 'Full platform control', caps: ['panel.use', 'config.manage'], builtin: true },
          { name: 'user', description: 'Standard customer account', caps: ['panel.use'], builtin: true },
        ],
        capabilities: ['panel.use', 'config.manage'],
      })
    }
    if (url.startsWith('/api/admin/audit')) return json({ audit: [], total: 0, page: 1, page_size: 25 })
    return { ok: false, status: 404, json: async () => ({}) } as Response
  }))
}

describe('Admin settings / providers / roles (hardening-wired)', () => {
  it('settings renders config entries grouped by prefix with save buttons', async () => {
    stubAdminPages()
    renderPage(<AdminSettingsPage />)
    expect(await screen.findByText('pool.starter_cpu')).toBeTruthy()
    expect(screen.getByText('rewards.boost_tokens')).toBeTruthy()
    expect(screen.getByText(/source: admin/)).toBeTruthy()
    expect(screen.queryByTestId('config-notice')).toBeNull()
    const saves = screen.getAllByRole('button', { name: 'Save' })
    expect(saves.length).toBe(2)
    // Nothing dirty yet: saves start disabled.
    expect(saves.every((b) => (b as HTMLButtonElement).disabled)).toBe(true)
  })

  it('providers lists provider entries from the providers API', async () => {
    stubAdminPages()
    renderPage(<AdminProvidersPage />)
    expect(await screen.findByText('FakeLink (dev provider)')).toBeTruthy()
    expect(screen.queryByTestId('config-notice')).toBeNull()
    expect(screen.getByRole('button', { name: 'Create provider' })).toBeTruthy()
  })

  it('roles renders the roles list and the capability matrix', async () => {
    stubAdminPages()
    renderPage(<AdminRolesPage />)
    expect((await screen.findAllByText('admin')).length).toBeGreaterThan(1)
    expect(screen.getAllByText('user').length).toBeGreaterThan(1)
    expect(screen.getAllByText('builtin').length).toBe(2)
    expect(screen.queryByTestId('config-notice')).toBeNull()
    // The read-only matrix reflects the caps; the editor enables its boxes.
    const boxes = screen.getAllByRole('checkbox')
    expect(boxes.length).toBeGreaterThan(3)
    expect(boxes.some((b) => (b as HTMLInputElement).disabled)).toBe(true)
  })
})

describe('Audit diff view (owner additions)', () => {
  it('parses before → after change details', () => {
    const changes = parseChangeDetail('starter_ram_mb: 1024 → 2048; boost_tokens: 250 → 500')
    expect(changes).toEqual([
      { field: 'starter_ram_mb', before: '1024', after: '2048' },
      { field: 'boost_tokens', before: '250', after: '500' },
    ])
    expect(parseChangeDetail('general: hi')).toEqual([])
  })

  it('expands an entry into a before/after table', async () => {
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.startsWith('/api/admin/audit')) {
        return json({
          audit: [{
            id: 9, account_id: 'a1', username: 'admin', actor_id: 'a1', action: 'config.updated',
            detail: 'starter_ram_mb: 1024 → 2048', created_at: '2026-12-04T00:00:00Z',
          }],
        })
      }
      return { ok: false, status: 404, json: async () => ({}) } as Response
    }))
    renderPage(<AdminAuditPage />)
    fireEvent.click(await screen.findByRole('button', { name: 'Show entry details' }))
    const details = await screen.findByTestId('audit-entry-details')
    expect(details.textContent).toContain('starter_ram_mb')
    expect(details.textContent).toContain('1024')
    expect(details.textContent).toContain('2048')
    await waitFor(() => expect(screen.getByRole('button', { name: 'Hide entry details' })).toBeTruthy())
  })
})
