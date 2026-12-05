import { cleanup, fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import AdminSettingsPage from './pages/admin/Settings'
import AdminRolesPage from './pages/admin/Roles'
import ClaimsPage from './pages/Claims'
import WalletPage from './pages/Wallet'
import TicketListPage from './pages/tickets/List'
import { baseApp, renderPage } from './test-utils'

// Hardening-phase wiring tests: the config editor saves through
// the API (and shows server validation errors), the roles editor
// toggles capabilities in the matrix and saves them, the wallet
// conversion card does the ratio math and posts with an
// idempotency key, the claims page mints sponsored links on the
// spot (no link exists before minting), and list pagination is
// server-side (page params out, server total drives the pager).

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

function json(body: unknown, status = 200) {
  return { ok: status >= 200 && status < 300, status, json: async () => body } as Response
}

const ACCOUNT = {
  id: 'a1', username: 'qa', role: 'user', discord_linked: false, tier: 'free',
  created_at: '2026-12-04T00:00:00Z',
}

describe('Config editor (hardening)', () => {
  const ENTRY = {
    key: 'rewards.daily_tokens', kind: 'int', default: '1', min: 0, max: 100000,
    description: 'Tokens paid by the daily claim', value: '1', source: 'default',
  }

  it('renders entries and saves an edit via PUT /api/admin/config/{key}', async () => {
    const puts: { url: string; body?: string }[] = []
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      if (url === '/api/admin/config') return json({ config: [ENTRY] })
      if (url === '/api/admin/config/rewards.daily_tokens' && init?.method === 'PUT') {
        puts.push({ url, body: init.body as string })
        return json({ ...ENTRY, value: '4', source: 'admin', updated_by: 'admin', updated_at: '2026-12-05T10:00:00Z' })
      }
      return json({}, 404)
    }))
    renderPage(<AdminSettingsPage />)
    const input = await screen.findByLabelText('Value for rewards.daily_tokens')
    fireEvent.change(input, { target: { value: '4' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(puts.length).toBe(1))
    expect(JSON.parse(puts[0].body!)).toEqual({ value: '4' })
    expect(await screen.findByText(/source: admin/)).toBeTruthy()
  })

  it('shows the server validation error on the row', async () => {
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      if (url === '/api/admin/config') return json({ config: [ENTRY] })
      if (init?.method === 'PUT') return json({ error: 'config rewards.daily_tokens: value 999999 above max 100000' }, 400)
      return json({}, 404)
    }))
    renderPage(<AdminSettingsPage />)
    const input = await screen.findByLabelText('Value for rewards.daily_tokens')
    fireEvent.change(input, { target: { value: '999999' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(await screen.findByText(/above max 100000/)).toBeTruthy()
  })
})

describe('Roles editor (hardening)', () => {
  it('renders roles + matrix, toggles a capability, and saves via PUT', async () => {
    const puts: { url: string; body?: string }[] = []
    const roles = [
      { name: 'user', description: 'Standard customer account', caps: ['panel.use'], builtin: true },
      { name: 'support', description: 'Support helper', caps: ['panel.use', 'tickets.open'], builtin: false },
    ]
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      if (url.startsWith('/api/admin/roles/') && init?.method === 'PUT') {
        puts.push({ url, body: init.body as string })
        return json(roles[1])
      }
      if (url === '/api/admin/roles') {
        return json({ roles, capabilities: ['panel.use', 'tickets.open', 'tickets.moderate'] })
      }
      return json({}, 404)
    }))
    renderPage(<AdminRolesPage />)
    expect((await screen.findAllByText('support')).length).toBeGreaterThan(0)
    expect(screen.getAllByText('builtin').length).toBe(1)
    // Open the editor for "support" (the first Edit belongs to the
    // first row — user — so pick the second).
    const edits = screen.getAllByRole('button', { name: 'Edit' })
    fireEvent.click(edits[1])
    const box = await screen.findByLabelText('tickets.moderate for support')
    expect((box as HTMLInputElement).checked).toBe(false)
    fireEvent.click(box)
    expect((box as HTMLInputElement).checked).toBe(true)
    fireEvent.click(screen.getByRole('button', { name: 'Save role' }))
    await waitFor(() => expect(puts.length).toBe(1))
    expect(puts[0].url).toBe('/api/admin/roles/support')
    expect(JSON.parse(puts[0].body!).caps).toContain('tickets.moderate')
  })
})

describe('Wallet conversion card (hardening)', () => {
  function stubWallet(posts: { url: string; body?: string }[]) {
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      if (url.startsWith('/api/wallet?')) {
        return json({ balances: { credits: 3, tokens: 100, funds: 0 }, entries: [], total: 0, page: 1, page_size: 10 })
      }
      if (url === '/api/wallet/convert' && init?.method === 'POST') {
        posts.push({ url, body: init.body as string })
        return json({ tokens_spent: 50, credits_gained: 5, ratio: 10, replayed: false })
      }
      if (url === '/api/wallet/convert') return json({ ratio: 10, tokens_balance: 100, max_convertible_tokens: 100 })
      if (url === '/api/membership') return json({ tier: 'free', auto_renew: false, days_left: 0, price_plus_tokens: 15, price_premium_tokens: 30 })
      if (url === '/api/money') {
        return json({
          provider: 'fake-stripe', fake_provider: true, warning: 'FAKE payment provider',
          topup_packs_cents: [100, 500, 1000], paid_cpu_cents_per_thread_month: 100,
          paid_ram_cents_per_gb_month: 100, paid_min_cents_month: 200, paid_storage_included_mb: 102400,
          paid_period_days: 30, paid_past_due_grace_days: 3, snapshot_price_cents: 50, snapshot_period_days: 30,
        })
      }
      if (url === '/api/payments') return json({ payments: [] })
      return json({}, 404)
    }))
  }

  it('previews 50 tokens at 10:1 as 5 credits and converts with an idempotency key', async () => {
    const posts: { url: string; body?: string }[] = []
    stubWallet(posts)
    renderPage(<WalletPage />, { app: { ...baseApp(), account: ACCOUNT as never, runtime: null } })
    const card = await screen.findByTestId('convert-card')
    expect(card.textContent).toContain('10:1')
    const input = screen.getByLabelText('Tokens to convert')
    fireEvent.change(input, { target: { value: '50' } })
    expect(screen.getByTestId('convert-preview').textContent).toContain('50 tokens convert to 5 credits')
    fireEvent.click(screen.getByRole('button', { name: 'Convert tokens' }))
    await waitFor(() => expect(posts.length).toBe(1))
    const body = JSON.parse(posts[0].body!)
    expect(body.tokens).toBe(50)
    expect(typeof body.idempotency_key).toBe('string')
    expect(body.idempotency_key.length).toBeGreaterThan(0)
    expect(await screen.findByTestId('convert-result')).toBeTruthy()
    expect(screen.getByTestId('convert-result').textContent).toContain('Converted 50 tokens into 5 credits')
  })
})

describe('Claims mint flow (hardening)', () => {
  it('renders offers, shows no link before minting, and shows the minted URL after', async () => {
    const posts: { url: string; body?: string }[] = []
    const centre = {
      daily_claimed_today: false, daily_streak: 1, links_today: 0, links_cap: 10,
      link_reward_tokens: 1, boost_tokens: 500, boosts_active: 0, discord_linked: false,
      invites_pending: 0, invites_paid: 0, claims: [],
    }
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      if (url.startsWith('/api/claims?')) return json({ state: centre, claims: [], total: 0, page: 1, page_size: 10 })
      if (url === '/api/claims/offers') {
        return json({
          offers: [{ id: 'fake-link', name: 'FakeLink (dev provider)', type: 'fake', payout_tokens: 2, daily_cap: 10, enabled: true }],
        })
      }
      if (url === '/api/claims/link/mint' && init?.method === 'POST') {
        posts.push({ url, body: init.body as string })
        return json({
          token: 'tok123', url: '/api/claims/link/go/tok123', provider_id: 'fake-link',
          reward_tokens: 2, expires_at: new Date(Date.now() + 300_000).toISOString(),
        }, 201)
      }
      return json({}, 404)
    }))
    renderPage(<ClaimsPage />, { app: { ...baseApp(), account: ACCOUNT as never } })
    const offers = await screen.findByTestId('claim-offers')
    expect(offers.textContent).toContain('FakeLink (dev provider)')
    expect(offers.textContent).toContain('Pays 2 token(s)')
    // No pre-generated link anywhere before minting.
    expect(screen.queryByTestId('minted-link')).toBeNull()
    expect(document.body.textContent).not.toContain('/api/claims/link/go/')
    fireEvent.click(screen.getByRole('button', { name: 'Generate link' }))
    await waitFor(() => expect(posts.length).toBe(1))
    expect(JSON.parse(posts[0].body!)).toEqual({ provider_id: 'fake-link' })
    const minted = await screen.findByTestId('minted-link')
    expect(minted.textContent).toContain('/api/claims/link/go/tok123')
    expect(minted.textContent).toContain('Expires in')
    expect(screen.getByRole('button', { name: /Open link in new tab/ })).toBeTruthy()
  })
})

describe('Server-side pagination (hardening)', () => {
  it('tickets list requests page params and the server total drives the pager', async () => {
    const urls: string[] = []
    const all = Array.from({ length: 25 }, (_, i) => ({
      id: `t${i + 1}`, subject: `Issue ${i + 1}`, category: 'general', status: 'open',
      priority: 'normal', message_count: 1, unread_count: 0,
      created_at: '2026-12-04T00:00:00Z', updated_at: '2026-12-04T00:00:00Z',
    }))
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      urls.push(url)
      if (url.startsWith('/api/tickets?')) {
        const q = new URLSearchParams(url.split('?')[1])
        const page = Number(q.get('page') ?? 1)
        const size = Number(q.get('page_size') ?? 10)
        return json({
          tickets: all.slice((page - 1) * size, page * size),
          unread_total: 0, total: all.length, page, page_size: size,
        })
      }
      return json({}, 404)
    }))
    renderPage(<TicketListPage />)
    expect(await screen.findByText('Issue 1')).toBeTruthy()
    expect(urls[0]).toBe('/api/tickets?page=1&page_size=10')
    expect(screen.getByText(/1–10 of 25/)).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Next page' }))
    expect(await screen.findByText('Issue 11')).toBeTruthy()
    expect(urls).toContain('/api/tickets?page=2&page_size=10')
    expect(screen.getByText(/11–20 of 25/)).toBeTruthy()
  })
})
