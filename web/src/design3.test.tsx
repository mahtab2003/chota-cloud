// Design3 ("silk glass") tests: the dual-theme store (toggle flips
// <html data-theme>, persists to localStorage under the same key
// the index.html pre-paint script reads), the toggle inside the
// shell, and the decluttered dashboard shape (one primary chart;
// the state donut and wallet sparkline no longer live there).
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import ThemeToggle from './app/ThemeToggle'
import { setTheme } from './app/theme'
import Shell from './app/Shell'
import { AppContext } from './app/AppContext'
import { baseApp, renderPage } from './test-utils'
import DashboardPage from './pages/Dashboard'

describe('theme store', () => {
  beforeEach(() => {
    localStorage.clear()
    document.documentElement.dataset.theme = 'dark'
  })
  afterEach(() => {
    cleanup()
    localStorage.clear()
    document.documentElement.dataset.theme = 'dark'
  })

  it('toggle flips data-theme and persists the choice', () => {
    render(<ThemeToggle />)
    const btn = screen.getByTestId('theme-toggle')
    expect(btn.getAttribute('aria-label')).toBe('Switch to light mode')
    fireEvent.click(btn)
    expect(document.documentElement.dataset.theme).toBe('light')
    expect(localStorage.getItem('scp_theme')).toBe('light')
    expect(screen.getByTestId('theme-toggle').getAttribute('aria-label')).toBe('Switch to dark mode')
    fireEvent.click(btn)
    expect(document.documentElement.dataset.theme).toBe('dark')
    expect(localStorage.getItem('scp_theme')).toBe('dark')
  })

  it('a stored choice is what a fresh read reports (pre-paint contract)', () => {
    setTheme('light')
    // index.html's inline script resolves exactly this key before
    // first paint; the runtime store must agree with it.
    expect(localStorage.getItem('scp_theme')).toBe('light')
    expect(document.documentElement.dataset.theme).toBe('light')
    render(<ThemeToggle />)
    expect(screen.getByTestId('theme-toggle').getAttribute('aria-label')).toBe('Switch to dark mode')
  })

  it('the labelled variant names the target mode', () => {
    render(<ThemeToggle labelled />)
    expect(screen.getByRole('button', { name: 'Switch to light mode' }).textContent).toContain('Light mode')
  })
})

describe('shell theme toggle', () => {
  afterEach(() => {
    cleanup()
    localStorage.clear()
    document.documentElement.dataset.theme = 'dark'
  })

  it('the top bar carries a working toggle', () => {
    render(
      <AppContext.Provider
        value={baseApp({
          account: { id: 'a1', username: 'demo', role: 'user', tier: 'free', discord_linked: false } as never,
        })}
      >
        <MemoryRouter initialEntries={['/']}>
          <Shell>
            <div>page body</div>
          </Shell>
        </MemoryRouter>
      </AppContext.Provider>,
    )
    fireEvent.click(screen.getByTestId('theme-toggle'))
    expect(document.documentElement.dataset.theme).toBe('light')
    expect(localStorage.getItem('scp_theme')).toBe('light')
  })
})

describe('dashboard declutter (Design3)', () => {
  beforeEach(() => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => ({ ok: true, status: 200, json: async () => ({ items: [], total: 0 }) }) as Response),
    )
  })
  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
  })

  it('keeps the pool chart and drops the state donut + wallet sparkline', async () => {
    renderPage(<DashboardPage />, {
      app: {
        account: { id: 'a1', username: 'demo', role: 'user', tier: 'free', discord_linked: true, discord_username: 'demo#1' } as never,
        pool: {
          total_cpu_percent: 100, used_cpu_percent: 25, free_cpu_percent: 75,
          total_ram_mb: 2048, used_ram_mb: 512, free_ram_mb: 1536,
          total_disk_mb: 10240, used_disk_mb: 1024, free_disk_mb: 9216,
        } as never,
        balances: { tokens: 12, credits: 3, funds: 500 },
        workloads: [
          { id: 'w1', name: 'srv-1', kind: 'game', state: 'running', cpu_percent: 25, ram_mb: 512, disk_mb: 1024, created_at: '2026-12-04T00:00:00Z' } as never,
        ],
      },
    })
    expect(await screen.findByTestId('dash-pool-chart')).toBeTruthy()
    expect(screen.getByTestId('dash-activity-feed')).toBeTruthy()
    expect(screen.queryByTestId('dash-state-chart')).toBeNull()
    expect(screen.queryByTestId('dash-wallet-chart')).toBeNull()
    // quick actions: create + claim
    expect(screen.getByRole('link', { name: /New workload/ })).toBeTruthy()
    expect(screen.getByRole('link', { name: /Claim tokens/ })).toBeTruthy()
  })
})
