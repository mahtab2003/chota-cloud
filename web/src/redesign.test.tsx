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

// New tests for the redesign itself: client-side pagination, create
// page validation, and the owner additions — admin settings /
// providers / roles as honest entry-list shells (live values where an
// API exists, "configuration API arrives in the hardening phase"
// where it does not, never a fake save), and the audit before → after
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
  it('pages client-side with a size selector and prev/next', async () => {
    const workloads = Array.from({ length: 12 }, (_, i) => ({
      id: `w${i + 1}`, name: `srv-${String(i + 1).padStart(2, '0')}`, kind: 'container',
      cpu_percent: 25, ram_mb: 256, disk_mb: 1024, state: 'stopped',
      driver: 'mock', provider_id: `mock-${i + 1}`, created_at: '2026-12-04T00:00:00Z',
    }))
    renderPage(<WorkloadListPage />, { app: { ...baseApp(), workloads: workloads as never, pool: POOL } })
    expect(await screen.findByText('srv-01')).toBeTruthy()
    // Default page size 10: first page shows 10 rows.
    expect(screen.getByText(/1–10 of 12/)).toBeTruthy()
    expect(screen.queryByText('srv-11')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Next page' }))
    expect(await screen.findByText('srv-11')).toBeTruthy()
    expect(screen.getByText(/11–12 of 12/)).toBeTruthy()
    expect(screen.queryByText('srv-01')).toBeNull()
    // Page size selector re-slices from page 1.
    fireEvent.change(screen.getByLabelText('Items per page'), { target: { value: '25' } })
    expect(await screen.findByText('srv-01')).toBeTruthy()
    expect(screen.getByText(/1–12 of 12/)).toBeTruthy()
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
    fireEvent.change(screen.getByLabelText(/Kind/), { target: { value: 'game' } })
    const picker = await screen.findByTestId('template-picker')
    fireEvent.change(picker, { target: { value: 'minecraft-paper' } })
    fireEvent.change(screen.getByLabelText(/Name/), { target: { value: 'mc' } })
    fireEvent.change(screen.getByLabelText(/RAM MB/), { target: { value: '256' } })
    fireEvent.click(screen.getByRole('button', { name: 'Create workload' }))
    expect(await screen.findByText(/Template minimum is 512 MB RAM/)).toBeTruthy()
    expect(calls).toEqual([])
  })
})

const MONEY = {
  provider: 'fake-stripe (no real payments)', fake_provider: true,
  warning: 'FAKE payment provider — no real money moves.',
  topup_packs_cents: [100, 500, 1000],
  paid_cpu_cents_per_thread_month: 100, paid_ram_cents_per_gb_month: 100,
  paid_min_cents_month: 200, paid_storage_included_mb: 102400,
  paid_period_days: 30, paid_past_due_grace_days: 3,
  snapshot_price_cents: 50, snapshot_period_days: 30,
}

function stubAdminShells() {
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url === '/api/money') return json(MONEY)
    if (url === '/api/membership') return json({ tier: 'free', auto_renew: false, days_left: 0, price_plus_tokens: 15, price_premium_tokens: 30 })
    if (url === '/api/store') return json({ items: [], history: [], pool: POOL })
    if (url === '/api/claims') {
      return json({
        daily_claimed_today: false, daily_streak: 0, links_today: 0, links_cap: 10,
        link_reward_tokens: 1, boost_tokens: 500, boosts_active: 0, discord_linked: false,
        invites_pending: 0, invites_paid: 0, claims: [],
      })
    }
    if (url === '/api/runtime') {
      return json({ balance_seconds: 0, balance_days: 0, burn_seconds_per_hour: 0, vps_workloads: 0, tier: 'free', seconds_per_token: 86400, in_grace: false, held_workloads: 0 })
    }
    if (url === '/api/banners') return json({ banners: [] })
    if (url === '/api/admin/overview') {
      return json({
        stats: { accounts: 3, admins: 1, suspended_accounts: 0, open_tickets: 0, workloads_by_kind: {}, workloads_by_state: {}, nodes_total: 0, nodes_online: 0, ledger_totals: {}, ledger_entries: 0 },
        accounts: [],
      })
    }
    if (url.startsWith('/api/admin/audit')) return json({ audit: [] })
    return { ok: false, status: 404, json: async () => ({}) } as Response
  }))
}

describe('Admin settings / providers / roles shells (owner additions)', () => {
  it('settings shows live API values and the honest not-wired notice, with no enabled save', async () => {
    stubAdminShells()
    renderPage(<AdminSettingsPage />)
    expect(await screen.findByTestId('config-notice')).toBeTruthy()
    // Live entries read from the existing APIs.
    expect(await screen.findByText('Starter pool — CPU')).toBeTruthy()
    expect(screen.getByText('Paid workload — CPU')).toBeTruthy()
    expect(screen.getByText(/€1\.00 per thread/)).toBeTruthy()
    // Every Edit affordance is disabled until the config API exists.
    const edits = screen.getAllByRole('button', { name: /^Edit / })
    expect(edits.length).toBeGreaterThan(0)
    expect(edits.every((b) => (b as HTMLButtonElement).disabled)).toBe(true)
    expect(screen.queryByRole('button', { name: /save/i })).toBeNull()
  })

  it('providers lists provider entries from live APIs with the same notice', async () => {
    stubAdminShells()
    renderPage(<AdminProvidersPage />)
    expect(await screen.findByTestId('config-notice')).toBeTruthy()
    expect(await screen.findByText('Payment provider')).toBeTruthy()
    expect(screen.getByText(/fake-stripe/)).toBeTruthy()
    const edits = screen.getAllByRole('button', { name: /^Edit / })
    expect(edits.every((b) => (b as HTMLButtonElement).disabled)).toBe(true)
  })

  it('roles renders the roles list and a disabled permissions matrix', async () => {
    stubAdminShells()
    renderPage(<AdminRolesPage />)
    expect(await screen.findByTestId('config-notice')).toBeTruthy()
    // 'admin' / 'user' appear in both the roles list and the matrix header.
    expect((await screen.findAllByText('admin')).length).toBeGreaterThan(1)
    expect(screen.getAllByText('user').length).toBeGreaterThan(1)
    const boxes = screen.getAllByRole('checkbox')
    expect(boxes.length).toBeGreaterThan(5)
    expect(boxes.every((b) => (b as HTMLInputElement).disabled)).toBe(true)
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
