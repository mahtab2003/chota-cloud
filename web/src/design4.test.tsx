import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { readFileSync } from 'node:fs'
import Shell from './app/Shell'

const themeCss = readFileSync('src/theme.css', 'utf8')
import { AppContext } from './app/AppContext'
import { baseApp, renderPage } from './test-utils'
import DashboardPage from './pages/Dashboard'
import SettingsPage from './pages/Settings'
import WorkloadCreatePage from './pages/workloads/Create'

// Design4: Tailwind + Halfmoon design tokens, dashboard widgets,
// mobile dedup (no top-bar hamburger; the bottom-nav Menu tab is
// the only drawer trigger; exactly five tabs), the Settings page
// theme control, and the sandbox OS catalogue in the wizard.

describe('Tailwind + ChotaCloud design tokens (Design5)', () => {
  it('theme.css is built on Tailwind v4 with the ChotaCloud config tokens', () => {
    expect(themeCss).toContain('@import "tailwindcss"')
    expect(themeCss).toContain('@theme')
    // Config radii: cards 12px, controls 8px, large surfaces 16px.
    expect(themeCss).toContain('--radius: 12px')
    expect(themeCss).toContain('--radius-sm: 8px')
    expect(themeCss).toContain('--radius-xs: 8px')
    expect(themeCss).toContain('--radius-lg: 16px')
    // The glass look is gone: no blur filters, no aurora.
    expect(themeCss).not.toContain('backdrop-filter')
    expect(themeCss).not.toContain('--aurora')
    expect(themeCss).not.toContain('--radius-tile: 20px')
    // Heat is the one brand colour, identical in both themes; the
    // Halfmoon/Altare oranges are retired.
    expect(themeCss).toContain('--heat-100: #fa5d19')
    expect(themeCss).toContain('--accent: #fa5d19')
    expect(themeCss).not.toContain('#ff7a18')
    expect(themeCss).not.toContain('#e05e00')
    // Config surfaces + semantic accents.
    expect(themeCss).toContain('--bg: #0a0a0a')
    expect(themeCss).toContain('--bg: #f9f9f9')
    expect(themeCss).toContain('--ok: #42c366')
    expect(themeCss).toContain('--warn: #ecb730')
    expect(themeCss).toContain('--danger: #eb3424')
    expect(themeCss).toContain('--info: #2a6dfb')
    expect(themeCss).toContain('--violet: #9061ff')
    // Display P3 variants ship under the wide-gamut media query.
    expect(themeCss).toContain('@media (color-gamut: p3)')
    // The primary button carries the config's warm stacked shadow.
    expect(themeCss).toContain('rgba(250, 93, 25, 0.3)')
  })
})

const ACCOUNT = { id: 'a1', username: 'demo', role: 'user', tier: 'free', discord_linked: false, created_at: '2026-01-01T00:00:00Z' }

function renderShell() {
  return render(
    <AppContext.Provider value={baseApp({ account: ACCOUNT as never })}>
      <MemoryRouter initialEntries={['/']}>
        <Shell>
          <div>page body</div>
        </Shell>
      </MemoryRouter>
    </AppContext.Provider>,
  )
}

describe('mobile dedup (Design4)', () => {
  afterEach(() => cleanup())

  it('the top bar has NO hamburger/menu button and no theme toggle', () => {
    const { container } = renderShell()
    expect(screen.queryByRole('button', { name: 'Open menu' })).toBeNull()
    expect(container.querySelector('.menu-btn')).toBeNull()
    expect(container.querySelector('header .bottom-nav-menu')).toBeNull()
    expect(screen.queryByTestId('theme-toggle')).toBeNull()
  })

  it('the bottom nav has exactly five tabs and Menu is the drawer trigger', async () => {
    renderShell()
    const nav = screen.getByTestId('bottom-nav')
    const tabs = nav.querySelectorAll('a, button')
    expect(tabs.length).toBe(5)
    const menu = within(nav).getByRole('button', { name: 'Menu' })
    fireEvent.click(menu)
    const dialog = await screen.findByRole('dialog', { name: 'Navigation menu' })
    expect(dialog).toBeTruthy()
    expect(menu.getAttribute('aria-expanded')).toBe('true')
    fireEvent.click(screen.getByTestId('drawer-backdrop'))
    expect(await screen.findByRole('button', { name: 'Menu' })).toBeTruthy()
    expect(screen.queryByRole('dialog')).toBeNull()
  })
})

describe('dashboard widgets (Design4)', () => {
  beforeEach(() => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) => {
        const json = (body: unknown) => ({ ok: true, status: 200, json: async () => body }) as Response
        if (url.startsWith('/api/audit')) return json({ items: [{ id: 1, action: 'workload.create', detail: 'srv-1 created', created_at: new Date().toISOString() }], total: 1 })
        if (url === '/api/platform')
          return json({
            strict_enabled: true, default_region: 'Default region', max_workloads_per_account: 25,
            lxc_caps: { cpu_percent: 1000, ram_mb: 65536, disk_mb: 102400, swap_mb: 0, pids_limit: 0 },
            docker_caps: { cpu_percent: 1000, ram_mb: 65536, disk_mb: 102400, swap_mb: 0, pids_limit: 512 },
            nodes: [{ id: 'n1', name: 'demo-node-1 (simulated hardware)', driver: 'agent', status: 'online', location: 'Simulated' }],
          })
        if (url === '/api/tickets')
          return json({
            tickets: [
              { id: 't1', subject: 'Help', category: 'general', status: 'open', message_count: 1, unread_count: 0, created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z' },
              { id: 't2', subject: 'Done', category: 'general', status: 'closed', message_count: 1, unread_count: 0, created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z' },
            ],
            unread_total: 0,
          })
        return { ok: false, status: 404, json: async () => ({}) } as Response
      }),
    )
  })
  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
  })

  it('renders the balanced widget set with real-shaped data', async () => {
    renderPage(<DashboardPage />, {
      app: {
        account: ACCOUNT as never,
        pool: {
          total_cpu_percent: 100, used_cpu_percent: 25, free_cpu_percent: 75,
          total_ram_mb: 2048, used_ram_mb: 512, free_ram_mb: 1536,
          total_disk_mb: 10240, used_disk_mb: 1024, free_disk_mb: 9216,
        } as never,
        balances: { tokens: 120, credits: 30, funds: 500 },
        runtime: {
          balance_seconds: 259200, balance_days: 3, burn_seconds_per_hour: 3600, vps_workloads: 1,
          tier: 'free', seconds_per_token: 3600, in_grace: false, held_workloads: 0,
        } as never,
        workloads: [
          { id: 'w1', name: 'srv-1', kind: 'container', state: 'running', cpu_percent: 25, ram_mb: 512, disk_mb: 1024, created_at: '2026-12-04T00:00:00Z' } as never,
        ],
      },
    })
    expect(await screen.findByText('Package & resources')).toBeTruthy()
    expect(screen.getByText('Runtime')).toBeTruthy()
    expect(screen.getByText('Wallet')).toBeTruthy()
    expect(screen.getByText('Quick create')).toBeTruthy()
    expect(screen.getByText('Nodes')).toBeTruthy()
    expect(screen.getByText('Support')).toBeTruthy()
    expect(screen.getByTestId('dash-pool-chart')).toBeTruthy()
    expect(screen.getByTestId('dash-activity-feed')).toBeTruthy()
    // Package widget shows the quota as used / total.
    expect(screen.getByText(/1 \/ 25/)).toBeTruthy()
    // Node widget shows the demo node online.
    expect(await screen.findByText(/demo-node-1/)).toBeTruthy()
    // Support widget counts only the open ticket.
    expect(screen.getByText('open ticket')).toBeTruthy()
    // Quick create deep-links the wizard rails.
    expect(screen.getByRole('link', { name: /Sandbox \(OS\)/ }).getAttribute('href')).toBe('/workloads/new?cat=sandboxes')
    expect(screen.getAllByRole('link', { name: /New workload/ }).length).toBeGreaterThan(0)
    expect(screen.getAllByRole('link', { name: /Claim tokens/ }).length).toBeGreaterThan(0)
  })
})

describe('settings page (Design4)', () => {
  afterEach(() => {
    cleanup()
    localStorage.clear()
    document.documentElement.dataset.theme = 'dark'
  })

  it('shows profile facts and the appearance control; System persists as a mode', () => {
    renderPage(<SettingsPage />, { app: { account: ACCOUNT as never }, route: '/settings' })
    expect(screen.getByText('Profile')).toBeTruthy()
    expect(screen.getByText('demo')).toBeTruthy()
    expect(screen.getByText('Appearance')).toBeTruthy()
    const control = screen.getByTestId('theme-control')
    fireEvent.click(within(control).getByRole('button', { name: /System/ }))
    expect(localStorage.getItem('scp_theme')).toBe('system')
    fireEvent.click(within(control).getByRole('button', { name: /Light/ }))
    expect(localStorage.getItem('scp_theme')).toBe('light')
    expect(document.documentElement.dataset.theme).toBe('light')
    // The preferences section is honest about local-only storage.
    expect(screen.getByText(/never sent to the server/)).toBeTruthy()
  })
})

const OS_TEMPLATES = [
  {
    id: 'os-debian-13', name: 'Debian 13', description: 'Debian 13 (Trixie)', family: 'debian',
    lxc_template: 'local:vztmpl/debian-13-standard_13.1-1_amd64.tar.zst', docker_image: 'debian:13',
    min_cpu_percent: 25, min_ram_mb: 512, min_disk_mb: 2048,
    default_cpu_percent: 50, default_ram_mb: 512, default_disk_mb: 4096,
  },
  {
    id: 'os-alpine-321', name: 'Alpine 3.21', description: 'Alpine Linux 3.21', family: 'alpine',
    lxc_template: 'local:vztmpl/alpine-3.21-default_20241217_amd64.tar.xz', docker_image: 'alpine:3.21',
    min_cpu_percent: 25, min_ram_mb: 256, min_disk_mb: 1024,
    default_cpu_percent: 25, default_ram_mb: 512, default_disk_mb: 2048,
  },
]

describe('sandbox OS catalogue in the wizard (Design4)', () => {
  beforeEach(() => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) => {
        const json = (body: unknown) => ({ ok: true, status: 200, json: async () => body }) as Response
        if (url === '/api/templates') return json({ templates: [] })
        if (url === '/api/vm-templates') return json({ vm_templates: [] })
        if (url === '/api/os-templates') return json({ os_templates: OS_TEMPLATES })
        if (url === '/api/platform')
          return json({
            strict_enabled: true, default_region: 'Default region', max_workloads_per_account: 25,
            lxc_caps: { cpu_percent: 1000, ram_mb: 65536, disk_mb: 102400, swap_mb: 0, pids_limit: 0 },
            docker_caps: { cpu_percent: 1000, ram_mb: 65536, disk_mb: 102400, swap_mb: 0, pids_limit: 512 },
            nodes: [],
          })
        return { ok: false, status: 404, json: async () => ({}) } as Response
      }),
    )
  })
  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
  })

  it('the Sandboxes rail shows one card per OS plus the generic container', async () => {
    renderPage(<WorkloadCreatePage />, {
      app: {
        pool: {
          total_cpu_percent: 100, total_ram_mb: 1024, total_disk_mb: 10240,
          used_cpu_percent: 0, used_ram_mb: 0, used_disk_mb: 0,
          free_cpu_percent: 100, free_ram_mb: 1024, free_disk_mb: 10240, discord_bonus_ram_mb: 0,
        } as never,
      },
    })
    fireEvent.click(await screen.findByRole('button', { name: 'Sandboxes' }))
    expect(await screen.findByTestId('software-card-os:os-debian-13')).toBeTruthy()
    expect(screen.getByTestId('software-card-os:os-alpine-321')).toBeTruthy()
    expect(screen.getByTestId('software-card-custom:lxc')).toBeTruthy()
    // Picking an OS puts its name + image refs in the summary rail.
    fireEvent.click(screen.getByTestId('software-card-os:os-debian-13'))
    const summary = await screen.findByTestId('wizard-summary')
    expect(summary.textContent).toContain('Debian 13')
  })
})
