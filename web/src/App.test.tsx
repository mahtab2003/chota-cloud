import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import App from './App'

// Regression test for the crash the Phase 1 screenshot gate caught:
// useCountdown was called after App's early returns, so the hook count
// changed when the account loaded and React tore down the whole tree
// (minified error #310, blank page after login). This test exercises the
// exact unauthenticated -> authenticated render path.
const pool = {
  total_cpu_percent: 100, total_ram_mb: 1024, total_disk_mb: 10240,
  used_cpu_percent: 0, used_ram_mb: 0, used_disk_mb: 0,
  free_cpu_percent: 100, free_ram_mb: 1024, free_disk_mb: 10240,
  discord_bonus_ram_mb: 0,
}

function mockFetch() {
  return vi.fn(async (url: string) => {
    const body =
      url === '/api/accounts/me'
        ? { id: 'a1', username: 'qa', role: 'user', discord_linked: false, created_at: '2026-12-04T00:00:00Z' }
        : url === '/api/pool'
          ? { pool, suspension: null }
          : url === '/api/workloads'
            ? { workloads: [] }
            : url === '/api/templates'
              ? { templates: [] }
              : url === '/api/vm-templates'
                ? { vm_templates: [] }
                : { balances: { credits: 0, tokens: 0, funds: 0 }, entries: [] }
    return { ok: true, status: 200, json: async () => body } as Response
  })
}

describe('App shell', () => {
  beforeEach(() => {
    localStorage.setItem('scp_token', 'test-token')
    vi.stubGlobal('fetch', mockFetch())
  })
  afterEach(() => {
    cleanup()
    localStorage.clear()
    vi.unstubAllGlobals()
  })

  it('renders the dashboard with live pool meters after session restore', async () => {
    render(<App />)
    expect(await screen.findByTestId('pool-meters')).toBeTruthy()
    expect(await screen.findByText('qa · user · free')).toBeTruthy()
    expect(screen.getByText('Your pool')).toBeTruthy()
  })

  it('shows the auth screen when there is no token', async () => {
    localStorage.removeItem('scp_token')
    render(<App />)
    expect(await screen.findByText('Create account')).toBeTruthy()
  })
})

// Mobile offcanvas sidebar (owner requirement, 2026-12-04): below
// 640px the hamburger in the topbar opens the FULL sidebar as a
// drawer — same content as the desktop sidebar (brand, nav, pool
// meters, wallet summary) — with backdrop / Escape / close-button
// dismissal, focus in on open and back to the trigger on close,
// and body scroll locked while open. jsdom has no layout, so these
// tests assert DOM/behaviour, not the visual slide (the screenshot
// gate covers that).
describe('mobile offcanvas sidebar', () => {
  beforeEach(() => {
    localStorage.setItem('scp_token', 'test-token')
    vi.stubGlobal('fetch', mockFetch())
  })
  afterEach(() => {
    cleanup()
    localStorage.clear()
    vi.unstubAllGlobals()
    document.body.style.overflow = ''
  })

  async function openDrawer() {
    render(<App />)
    expect(await screen.findByTestId('pool-meters')).toBeTruthy()
    const trigger = screen.getByRole('button', { name: 'Open menu' })
    trigger.focus()
    fireEvent.click(trigger)
    const dialog = await screen.findByRole('dialog', { name: 'Menu' })
    return { trigger, dialog }
  }

  it('opens with the full sidebar content and moves focus in', async () => {
    const { dialog } = await openDrawer()
    // Complete sidebar content, not a reduced mobile nav:
    expect(within(dialog).getByText('Single')).toBeTruthy()
    expect(within(dialog).getByTestId('pool-meters')).toBeTruthy()
    expect(within(dialog).getByText('Your pool')).toBeTruthy()
    expect(within(dialog).getByRole('button', { name: /Workloads/ })).toBeTruthy()
    expect(within(dialog).getByRole('button', { name: /Claim Centre/ })).toBeTruthy()
    // User row with Log out (the topbar's copy sits behind the backdrop).
    expect(within(dialog).getByText('qa · user · free')).toBeTruthy()
    expect(within(dialog).getByRole('button', { name: 'Log out' })).toBeTruthy()
    // Body scroll locked, focus on the drawer's close button.
    expect(document.body.style.overflow).toBe('hidden')
    expect(document.activeElement).toBe(within(dialog).getByRole('button', { name: 'Close menu' }))
    expect(screen.getByRole('button', { name: 'Open menu' }).getAttribute('aria-expanded')).toBe('true')
  })

  it('closes on backdrop tap and returns focus to the trigger', async () => {
    const { trigger } = await openDrawer()
    fireEvent.click(screen.getByTestId('drawer-backdrop'))
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(document.body.style.overflow).toBe('')
    await waitFor(() => expect(document.activeElement).toBe(trigger))
  })

  it('closes on Escape and on the close button', async () => {
    const { dialog } = await openDrawer()
    fireEvent.keyDown(document, { key: 'Escape' })
    expect(screen.queryByRole('dialog')).toBeNull()
    // Reopen, then the close button.
    fireEvent.click(screen.getByRole('button', { name: 'Open menu' }))
    const dialog2 = await screen.findByRole('dialog', { name: 'Menu' })
    fireEvent.click(within(dialog2).getByRole('button', { name: 'Close menu' }))
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(dialog).toBeTruthy()
  })

  it('navigates and closes when a drawer nav item is clicked', async () => {
    const { dialog } = await openDrawer()
    fireEvent.click(within(dialog).getByRole('button', { name: /Workloads/ }))
    expect(screen.queryByRole('dialog')).toBeNull()
    // The Workloads page is now showing (its create form heading).
    expect(await screen.findByText('Create workload')).toBeTruthy()
  })
})
