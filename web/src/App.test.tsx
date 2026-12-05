import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import App from './App'

// Ported to the routed redesign: auth screens are separate routes
// (/login, /register), navigation is NavLinks, and the offcanvas
// drawer keeps its behaviour (shared sidebar render, backdrop /
// Escape / close button, focus in on open and back to the trigger on
// close). Assertions were adapted to link roles where the old UI used
// buttons; nothing was dropped.

const ACCOUNT = {
  id: 'a1',
  username: 'qa',
  role: 'user',
  discord_linked: false,
  tier: 'free',
  created_at: '2026-12-04T00:00:00Z',
}

const POOL = {
  total_cpu_percent: 100,
  total_ram_mb: 1024,
  total_disk_mb: 10240,
  used_cpu_percent: 0,
  used_ram_mb: 0,
  used_disk_mb: 0,
  free_cpu_percent: 100,
  free_ram_mb: 1024,
  free_disk_mb: 10240,
  discord_bonus_ram_mb: 0,
}

function mockFetch() {
  return vi.fn(async (url: string) => {
    let body: unknown = {}
    if (url === '/api/accounts/me') body = ACCOUNT
    else if (url === '/api/pool') body = { pool: POOL, suspension: null, runtime: null }
    else if (url === '/api/workloads') body = { workloads: [] }
    else if (url === '/api/wallet') body = { balances: { credits: 0, tokens: 0, funds: 0 }, entries: [] }
    return { ok: true, status: 200, json: async () => body } as Response
  })
}

describe('App shell', () => {
  beforeEach(() => {
    localStorage.clear()
    window.history.pushState(null, '', '/')
    vi.stubGlobal('fetch', mockFetch())
  })
  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
  })

  it('renders the auth screens when signed out', async () => {
    render(<App />)
    // Signed out users land on /login; the register form is one link away.
    expect(await screen.findByRole('button', { name: 'Log in' })).toBeTruthy()
    fireEvent.click(screen.getByRole('link', { name: 'Create an account' }))
    expect(await screen.findByRole('button', { name: 'Create account' })).toBeTruthy()
    expect(screen.getByLabelText(/Username/)).toBeTruthy()
    expect(screen.getByLabelText(/Password/)).toBeTruthy()
  })

  it('renders pool meters and the user chip when signed in', async () => {
    localStorage.setItem('scp_token', 'test-token')
    render(<App />)
    expect(await screen.findByTestId('pool-meters')).toBeTruthy()
    expect(screen.getByText('Your pool')).toBeTruthy()
    expect(screen.getByText('qa · user · free')).toBeTruthy()
  })
})

describe('Mobile offcanvas drawer', () => {
  beforeEach(() => {
    localStorage.clear()
    localStorage.setItem('scp_token', 'test-token')
    window.history.pushState(null, '', '/')
    vi.stubGlobal('fetch', mockFetch())
  })
  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
  })

  async function openDrawer() {
    render(<App />)
    const trigger = await screen.findByRole('button', { name: 'Open menu' })
    fireEvent.click(trigger)
    const dialog = await screen.findByRole('dialog', { name: 'Navigation menu' })
    return { trigger, dialog }
  }

  it('opens with brand, full navigation and user chip inside a dialog', async () => {
    const { trigger, dialog } = await openDrawer()
    expect(trigger.getAttribute('aria-expanded')).toBe('true')
    expect(within(dialog).getByText('Single')).toBeTruthy()
    expect(within(dialog).getByRole('link', { name: /Workloads/ })).toBeTruthy()
    expect(within(dialog).getByRole('link', { name: /Claim Centre/ })).toBeTruthy()
    expect(within(dialog).getByText('qa · user · free')).toBeTruthy()
    expect(within(dialog).getByRole('button', { name: 'Log out' })).toBeTruthy()
    // Focus moves into the drawer (its close button) when it opens.
    expect(document.activeElement).toBe(within(dialog).getByRole('button', { name: 'Close menu' }))
  })

  it('closes on backdrop click and returns focus to the trigger', async () => {
    const { trigger } = await openDrawer()
    fireEvent.click(screen.getByTestId('drawer-backdrop'))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(trigger.getAttribute('aria-expanded')).toBe('false')
    expect(document.activeElement).toBe(trigger)
  })

  it('closes on Escape and on the close button', async () => {
    const { dialog } = await openDrawer()
    fireEvent.keyDown(document, { key: 'Escape' })
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())

    fireEvent.click(screen.getByRole('button', { name: 'Open menu' }))
    const dialog2 = await screen.findByRole('dialog', { name: 'Navigation menu' })
    fireEvent.click(within(dialog2).getByRole('button', { name: 'Close menu' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(dialog).toBeTruthy()
  })

  it('navigating from the drawer closes it and shows the target page', async () => {
    const { dialog } = await openDrawer()
    fireEvent.click(within(dialog).getByRole('link', { name: /Workloads/ }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(await screen.findByText('No workloads yet')).toBeTruthy()
  })
})
