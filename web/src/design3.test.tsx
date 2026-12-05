// Design3 ("silk glass") tests, updated for Design4: the theme is
// a MODE (light/dark/system) persisted under the same localStorage
// key the index.html pre-paint script reads, and its control lives
// on the Settings page — the shell chrome carries no toggle. The
// decluttered dashboard shape assertions live on (widgets now).
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { getThemeMode, setTheme, setThemeMode } from './app/theme'
import { ThemeControl } from './pages/Settings'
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

  it('defaults to system mode when nothing is stored', () => {
    expect(getThemeMode()).toBe('system')
  })

  it('the Settings control pins light and dark, persisting the mode', () => {
    render(<ThemeControl />)
    const dark = screen.getByRole('button', { name: /Dark/ })
    const light = screen.getByRole('button', { name: /Light/ })
    fireEvent.click(light)
    expect(document.documentElement.dataset.theme).toBe('light')
    expect(localStorage.getItem('scp_theme')).toBe('light')
    expect(light.getAttribute('aria-pressed')).toBe('true')
    fireEvent.click(dark)
    expect(document.documentElement.dataset.theme).toBe('dark')
    expect(localStorage.getItem('scp_theme')).toBe('dark')
    expect(dark.getAttribute('aria-pressed')).toBe('true')
  })

  it('system mode stores "system" and resolves from the OS preference', () => {
    setThemeMode('system')
    expect(localStorage.getItem('scp_theme')).toBe('system')
    expect(getThemeMode()).toBe('system')
    // jsdom reports no light preference, so system resolves dark —
    // the same fall-through the pre-paint script performs.
    expect(document.documentElement.dataset.theme).toBe('dark')
  })

  it('a stored choice is what a fresh read reports (pre-paint contract)', () => {
    setTheme('light')
    // index.html's inline script resolves exactly this key before
    // first paint; the runtime store must agree with it.
    expect(localStorage.getItem('scp_theme')).toBe('light')
    expect(document.documentElement.dataset.theme).toBe('light')
    expect(getThemeMode()).toBe('light')
  })
})

describe('shell carries no theme toggle (Design4)', () => {
  afterEach(() => {
    cleanup()
    localStorage.clear()
    document.documentElement.dataset.theme = 'dark'
  })

  it('neither top bar nor drawer renders a theme toggle; Settings is linked', () => {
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
    expect(screen.queryByTestId('theme-toggle')).toBeNull()
    expect(screen.queryByTestId('theme-control')).toBeNull()
    expect(screen.getAllByRole('link', { name: 'Settings' }).length).toBeGreaterThan(0)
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
    // quick actions: create + claim (Design4: header + widget both
    // carry them on desktop; CSS keeps exactly one visible on mobile)
    expect(screen.getAllByRole('link', { name: /New workload/ }).length).toBeGreaterThan(0)
    expect(screen.getAllByRole('link', { name: /Claim tokens/ }).length).toBeGreaterThan(0)
  })
})
