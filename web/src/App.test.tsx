import { cleanup, render, screen } from '@testing-library/react'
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
