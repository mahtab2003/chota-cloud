import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { Account, ClaimCentreState, MembershipStatus, StoreItem } from './api'
import Banners from './components/Banners'
import ClaimsPage from './pages/Claims'
import MembershipPage from './pages/Membership'
import StorePage from './pages/Store'
import { renderPage } from './test-utils'

// Phase 6 panel tests, ported to the redesign: membership, store and
// claims are individual routes; action results now arrive as toasts
// (role=status) instead of inline text — same messages, new surface.

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

const ACCOUNT = {
  id: 'a1', username: 'tester', role: 'user', discord_linked: true,
  discord_username: 'tester_discord', tier: 'free', created_at: '',
} as Account

function json(body: unknown) {
  return { ok: true, status: 200, json: async () => body } as Response
}

describe('MembershipPage (Phase 6)', () => {
  it('shows the free plan, prices and buys Plus with tokens', async () => {
    let bought = false
    const free: MembershipStatus = { tier: 'free', source: '', auto_renew: false, price_plus_tokens: 15, price_premium_tokens: 30, days_left: 0 }
    const plus: MembershipStatus = {
      tier: 'plus', source: 'tokens', starts_at: '2026-12-04T00:00:00Z',
      ends_at: '2027-01-03T00:00:00Z', auto_renew: false, price_plus_tokens: 15, price_premium_tokens: 30, days_left: 30,
    }
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      if (url === '/api/membership' && (!init || init.method === undefined || init.method === 'GET')) return json(bought ? plus : free)
      if (url === '/api/membership/buy') {
        bought = true
        return json({ membership: plus, idempotent_replay: false })
      }
      return { ok: false, status: 404, json: async () => ({}) } as Response
    }))
    renderPage(<MembershipPage />)
    expect(await screen.findByTestId('membership-current')).toBeTruthy()
    expect(screen.getByTestId('membership-current').textContent).toContain('Current plan — free')
    expect(screen.getByTestId('tier-plus').textContent).toContain('15 tokens')
    expect(screen.getByTestId('tier-premium').textContent).toContain('30 tokens')
    fireEvent.click(screen.getByRole('button', { name: 'Buy Plus with tokens' }))
    await waitFor(() => expect(screen.getByTestId('membership-current').textContent).toContain('Current plan — plus'))
    expect(screen.getByText(/plus active for 30 days/i)).toBeTruthy()
  })

  it('labels the cash path as a fake provider', async () => {
    const free: MembershipStatus = { tier: 'free', source: '', auto_renew: false, price_plus_tokens: 15, price_premium_tokens: 30, days_left: 0 }
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url === '/api/membership') return json(free)
      if (url === '/api/membership/checkout') {
        return json({
          checkout_ref: 'fakechk_test', amount_eur_cents: 300,
          provider: 'fake-stripe (no real payments)',
          warning: 'FAKE provider — no real payment is taken.',
        })
      }
      return { ok: false, status: 404, json: async () => ({}) } as Response
    }))
    renderPage(<MembershipPage />)
    await screen.findByTestId('membership-current')
    const buttons = screen.getAllByRole('button', { name: 'Pay cash (fake provider)' })
    fireEvent.click(buttons[0])
    const box = await screen.findByTestId('cash-checkout')
    expect(box.textContent).toContain('FAKE provider')
    expect(box.textContent).toContain('€3.00')
  })
})

describe('StorePage (Phase 6)', () => {
  const items: StoreItem[] = [
    {
      id: 'cpu-50', name: '+50% CPU', cpu_percent: 50, ram_mb: 0, disk_mb: 0,
      base_price_credits: 75, purchased: 1, cap_purchases: 6, current_price_credits: 83, next_price_credits: 91, at_cap: false,
    },
    {
      id: 'ram-512', name: '+512 MB RAM', cpu_percent: 0, ram_mb: 512, disk_mb: 0,
      base_price_credits: 52, purchased: 8, cap_purchases: 8, current_price_credits: 121, next_price_credits: 0, at_cap: true,
    },
  ]
  it('shows escalating next prices, caps, and history', async () => {
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.startsWith('/api/store?')) {
        return json({
          items,
          history: [{ id: 'p1', item_id: 'cpu-50', step: 0, price_credits: 75, created_at: '2026-12-04T00:00:00Z' }],
          pool: {
            total_cpu_percent: 150, total_ram_mb: 1024, total_disk_mb: 10240, used_cpu_percent: 0, used_ram_mb: 0,
            used_disk_mb: 0, free_cpu_percent: 150, free_ram_mb: 1024, free_disk_mb: 10240, discord_bonus_ram_mb: 0,
            store_cpu_percent: 50, store_ram_mb: 4096, store_disk_mb: 0,
          },
          total: 1, page: 1, page_size: 10,
        })
      }
      return { ok: false, status: 404, json: async () => ({}) } as Response
    }))
    renderPage(<StorePage />)
    const cpu = await screen.findByTestId('store-cpu-50')
    expect(cpu.textContent).toContain('next purchase')
    expect(cpu.textContent).toContain('83 credits')
    const ram = screen.getByTestId('store-ram-512')
    expect(ram.textContent).toContain('cap reached')
    expect((screen.getByRole('button', { name: 'Cap reached' }) as HTMLButtonElement).disabled).toBe(true)
    expect(document.body.textContent).toContain('Purchase history')
  })
})

describe('ClaimsPage (Phase 6)', () => {
  const centre = (claimed: boolean): ClaimCentreState => ({
    daily_claimed_today: claimed, daily_streak: claimed ? 3 : 2,
    links_today: 1, links_cap: 10, link_reward_tokens: 1,
    boost_tokens: 500, boosts_active: 0, discord_linked: true,
    invites_pending: 0, invites_paid: 0, claims: [],
  })
  it('claims the daily token and flips to the claimed state', async () => {
    let claimed = false
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.startsWith('/api/claims?')) return json({ state: centre(claimed), claims: [], total: 0, page: 1, page_size: 10 })
      if (url === '/api/claims/offers') return json({ offers: [] })
      if (url === '/api/claims/daily') {
        claimed = true
        return json({ daily: { amount: 1, bonus: 0, streak: 3, claim_id: 'c1' }, idempotent_replay: false })
      }
      return { ok: false, status: 404, json: async () => ({}) } as Response
    }))
    renderPage(<ClaimsPage />, { app: { account: ACCOUNT } })
    const daily = await screen.findByTestId('claim-daily')
    expect(daily.textContent).toContain('Not claimed yet today')
    fireEvent.click(screen.getByRole('button', { name: 'Claim 1 token' }))
    await waitFor(() => expect(screen.getByTestId('claim-daily').textContent).toContain('Claimed for today'))
    expect(screen.getByText(/Claimed 1 token/)).toBeTruthy()
  })

  it('shows the boost rule, the link cap, and no survey anywhere', async () => {
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.startsWith('/api/claims?')) return json({ state: centre(false), claims: [], total: 0, page: 1, page_size: 10 })
      if (url === '/api/claims/offers') return json({ offers: [] })
      return { ok: false, status: 404, json: async () => ({}) } as Response
    }))
    renderPage(<ClaimsPage />, { app: { account: ACCOUNT } })
    const boost = await screen.findByTestId('claim-boost')
    expect(boost.textContent).toContain('500')
    expect(boost.textContent).toContain('14 days')
    const links = screen.getByTestId('claim-links')
    expect(links.textContent).toContain('1 of 10 completed today')
    // Owner decision: earning is links + banners + Discord only.
    expect(links.textContent).toContain('No surveys — ever.')
    expect(document.body.textContent?.toLowerCase()).not.toContain('cpx')
  })
})

describe('Banners (Phase 6)', () => {
  it('renders only the requested slot and labels the fake provider', async () => {
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url === '/api/banners') {
        return json({
          banners: [
            { slot: 'dashboard', provider: 'fake-house-ads', headline: 'Dash Ad', body: 'b', label: 'Advertisement' },
            { slot: 'start', provider: 'fake-house-ads', headline: 'Start Ad', body: 'b', label: 'Advertisement' },
          ],
        })
      }
      return { ok: false, status: 404, json: async () => ({}) } as Response
    }))
    render(<Banners slot="dashboard" />)
    const el = await screen.findByTestId('banner-dashboard')
    expect(el.textContent).toContain('Dash Ad')
    expect(el.textContent).toContain('fake-house-ads')
    expect(screen.queryByTestId('banner-start')).toBeNull()
  })
})
