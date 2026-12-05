import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { paidPriceCents, type MoneyConfig, type Workload } from './api'
import { SnapshotsSection } from './pages/workloads/sections'
import WalletPage from './pages/Wallet'
import WorkloadCreatePage from './pages/workloads/Create'
import WorkloadListPage from './pages/workloads/List'
import { baseApp, renderPage } from './test-utils'

// Phase 7 panel tests, ported to the redesign: the paid builder lives
// on the create page (/workloads/new), paid badges on the list page,
// snapshots on the detail page; wallet results arrive as toasts —
// same facts and messages, new surfaces.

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

const MONEY: MoneyConfig = {
  provider: 'fake-stripe (no real payments)', fake_provider: true,
  warning: 'FAKE payment provider — no real money moves.',
  topup_packs_cents: [100, 500, 1000],
  paid_cpu_cents_per_thread_month: 100, paid_ram_cents_per_gb_month: 100,
  paid_min_cents_month: 200, paid_storage_included_mb: 102400,
  paid_period_days: 30, paid_past_due_grace_days: 3,
  snapshot_price_cents: 50, snapshot_period_days: 30,
}

describe('paidPriceCents (Phase 7)', () => {
  it('mirrors the API formula (Plan v2 §12: EUR 1/thread + EUR 1/GB, min EUR 2)', () => {
    expect(paidPriceCents(100, 1024)).toBe(200)
    expect(paidPriceCents(25, 256)).toBe(200)
    expect(paidPriceCents(200, 2048)).toBe(400)
    expect(paidPriceCents(150, 1536)).toBe(400)
  })
})

describe('WalletPage Funds top-up (Phase 7)', () => {
  function stubWallet(payments: unknown[]) {
    let topped = false
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      if (url.startsWith('/api/wallet?')) return json({ balances: { credits: 0, tokens: 0, funds: 0 }, entries: [], total: 0, page: 1, page_size: 10 })
      if (url === '/api/membership') return json({ tier: 'free', auto_renew: false, days_left: 0, price_plus_tokens: 15, price_premium_tokens: 30 })
      if (url === '/api/money') return json(MONEY)
      if (url === '/api/payments') return json({ payments: topped ? [{ id: 'p1', provider: MONEY.provider, provider_ref: 'faketopup_x', kind: 'topup', amount_cents: 500, state: 'pending', created_at: '2026-12-04T00:00:00Z' }] : payments })
      if (url === '/api/wallet/topup' && init?.method === 'POST') {
        topped = true
        return json({ payment: { id: 'p1', provider: MONEY.provider, provider_ref: 'faketopup_x', kind: 'topup', amount_cents: 500, state: 'pending', created_at: '2026-12-04T00:00:00Z' }, warning: 'FAKE' })
      }
      return { ok: false, status: 404, json: async () => ({}) } as Response
    }))
  }

  it('shows the EUR 1/5/10 packs and the FAKE warning, and starts a checkout', async () => {
    stubWallet([])
    renderPage(<WalletPage />, { app: { runtime: null } })
    const card = await screen.findByTestId('funds-topup')
    expect(card.textContent).toContain('FAKE payment provider — no real money moves')
    expect(card.textContent).toContain('fake-stripe (no real payments)')
    fireEvent.click(screen.getByRole('button', { name: 'Top up €5' }))
    // The checkout confirmation is a toast in the redesign.
    expect(await screen.findByText(/Checkout started for €5\.00/)).toBeTruthy()
    await waitFor(() => expect(screen.getByTestId('payments-list').textContent).toContain('pending'))
  })

  it('shows a blocked refund reason on the payment row', async () => {
    stubWallet([{
      id: 'p9', provider: MONEY.provider, provider_ref: 'faketopup_y', kind: 'topup',
      amount_cents: 500, state: 'paid', created_at: '2026-12-04T00:00:00Z',
      refund_blocked_reason: 'funds balance 100 EUR cents is below the top-up amount 500 — the top-up was already spent',
    }])
    renderPage(<WalletPage />, { app: { runtime: null } })
    const list = await screen.findByTestId('payments-list')
    expect(list.textContent).toContain('refund blocked')
    expect(list.textContent).toContain('already spent')
  })
})

describe('WorkloadCreatePage paid builder (Phase 7)', () => {
  function stubCatalogues() {
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url === '/api/templates') return json({ templates: [] })
      if (url === '/api/vm-templates') return json({ vm_templates: [] })
      if (url.endsWith('/snapshots')) return json({ snapshots: [], price_cents_per_month: 50 })
      if (url.endsWith('/backups')) return json({ backups: [], slots: 5 })
      return { ok: false, status: 404, json: async () => ({}) } as Response
    }))
  }

  it('quotes the live price and guards on the Funds balance', async () => {
    stubCatalogues()
    renderPage(<WorkloadCreatePage />, { app: { ...baseApp(), balances: { funds: 100 } } })
    fireEvent.click(screen.getByTestId('paid-toggle'))
    const price = await screen.findByTestId('paid-price')
    // Defaults 25% CPU / 256 MB RAM -> 1 thread + 1 GB -> EUR 2.00 floor.
    expect(price.textContent).toContain('€2.00 / month')
    expect(price.textContent).toContain('no pool, no Runtime')
    expect(price.textContent).toContain('Not enough Funds for the first month')
    const create = screen.getByRole('button', { name: /Create paid/ }) as HTMLButtonElement
    expect(create.disabled).toBe(true)
  })

  it('enables creation when Funds cover the price, and the price follows the size', async () => {
    stubCatalogues()
    renderPage(<WorkloadCreatePage />, { app: { ...baseApp(), balances: { funds: 1000 } } })
    fireEvent.click(screen.getByTestId('paid-toggle'))
    // Altare wizard: pick the custom app, walk to Resources, open
    // the Custom size inputs — the summary rail price follows.
    fireEvent.click(await screen.findByTestId('software-card-custom:app'))
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))
    fireEvent.click(screen.getByTestId('size-card-custom'))
    const cpu = screen.getByLabelText(/CPU %/) as HTMLInputElement
    fireEvent.change(cpu, { target: { value: '200' } })
    const price = await screen.findByTestId('paid-price')
    // 200% CPU (2 threads) + 256 MB (1 GB) = EUR 3.00.
    expect(price.textContent).toContain('€3.00 / month')
    const create = screen.getByRole('button', { name: /Create paid/ }) as HTMLButtonElement
    expect(create.disabled).toBe(false)
  })
})

describe('WorkloadListPage paid badges (Phase 7)', () => {
  it('badges paid workloads with price, renewal and past-due warning', async () => {
    const active = {
      id: 'w1', name: 'dedicated-1', kind: 'container', cpu_percent: 100, ram_mb: 1024, disk_mb: 10240,
      state: 'running', driver: 'mock', provider_id: 'mock-1', created_at: '',
      paid: true, price_cents: 200, billing_state: 'active', next_charge_at: '2027-01-03T00:00:00Z',
    } as Workload
    const pastDue = {
      ...active, id: 'w2', name: 'dedicated-2', state: 'stopped',
      billing_state: 'past_due', past_due_since: '2026-12-04T00:00:00Z',
    } as Workload
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.startsWith('/api/workloads?')) return json({ workloads: [active, pastDue], total: 2, page: 1, page_size: 10 })
      return { ok: false, status: 404, json: async () => ({}) } as Response
    }))
    renderPage(<WorkloadListPage />, { app: { ...baseApp(), workloads: [active, pastDue], pool: POOL } })
    const badges = await screen.findAllByTestId('paid-badge')
    expect(badges.length).toBe(2)
    const billings = screen.getAllByTestId('paid-billing')
    expect(billings[0].textContent).toContain('€2.00 / month')
    expect(billings[0].textContent).toContain('renews')
    expect(billings[1].textContent).toContain('Payment failed')
    expect(billings[1].textContent).toContain('will be deleted')
    // Only the active one offers Cancel renewal.
    expect(screen.getAllByRole('button', { name: 'Cancel renewal' }).length).toBe(1)
  })
})

describe('SnapshotsSection (Phase 7)', () => {
  it('keeps the plain free-tier sentence and shows the priced add-on', async () => {
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      if (url.endsWith('/snapshots') && (!init || init.method === undefined || init.method === 'GET')) {
        return json({
          snapshots: [{ id: 's1', workload_id: 'w1', name: 'pre-upgrade', provider_ref: 'scp-abc', price_cents: 50, next_charge_at: '2027-01-03T00:00:00Z', created_at: '2026-12-04T00:00:00Z' }],
          price_cents_per_month: 50,
        })
      }
      return { ok: false, status: 404, json: async () => ({}) } as Response
    }))
    const w = {
      id: 'w1', name: 'ct', kind: 'container', cpu_percent: 50, ram_mb: 512, disk_mb: 5120,
      state: 'running', driver: 'mock', provider_id: 'mock-1', created_at: '',
    } as Workload
    render(<SnapshotsSection workload={w} />)
    const section = await screen.findByTestId('snapshots-section')
    expect(section.textContent).toContain('Backups are not included for containers/VMs on the free tier — snapshots are a paid add-on')
    expect(section.textContent).toContain('€0.50 per snapshot per month')
    expect(section.textContent).toContain('pre-upgrade')
    expect(screen.getByRole('button', { name: /Take snapshot/ })).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Restore' })).toBeTruthy()
  })
})
