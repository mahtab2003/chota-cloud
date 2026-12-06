import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { formatRuntime, type RuntimeStatus, type Workload } from './api'
import PoolMeters from './components/PoolMeters'
import WorkloadDetailPage from './pages/workloads/Detail'
import WorkloadListPage from './pages/workloads/List'
import { baseApp, renderPage } from './test-utils'

// Ported to the redesign: queue/limbo/hold states live on the list
// page (/workloads); the backups section and the paid-snapshot
// sentence live on the detail page (/workloads/:id).

describe('formatRuntime (Phase 5)', () => {
  it('formats days, hours and minutes', () => {
    expect(formatRuntime(259200)).toBe('3d 0h')
    expect(formatRuntime(90000)).toBe('1d 1h')
    expect(formatRuntime(3600)).toBe('1h 0m')
    expect(formatRuntime(1500)).toBe('25m')
    expect(formatRuntime(0)).toBe('0m')
  })
})

const POOL = {
  total_cpu_percent: 100, total_ram_mb: 1024, total_disk_mb: 10240,
  used_cpu_percent: 25, used_ram_mb: 256, used_disk_mb: 1024,
  free_cpu_percent: 75, free_ram_mb: 768, free_disk_mb: 9216, discord_bonus_ram_mb: 0,
}

describe('PoolMeters Runtime meter (Phase 5)', () => {
  afterEach(cleanup)
  it('shows the balance and burn rate next to the pool meters', () => {
    const rt = {
      balance_seconds: 90000, balance_days: 1.04, burn_seconds_per_hour: 3600,
      vps_workloads: 1, tier: 'free', seconds_per_token: 86400, in_grace: false, held_workloads: 0,
    } as RuntimeStatus
    render(<PoolMeters pool={POOL} runtime={rt} />)
    const meter = screen.getByTestId('runtime-meter')
    expect(meter.textContent).toContain('1d 1h')
    // Fix pass: the runtime facts render as label/value rows (no
    // mid-unit wrapping) instead of one long sentence.
    expect(meter.textContent).toContain('Burn rate')
    expect(meter.textContent).toContain('1h 0m / hour')
    expect(meter.textContent).toContain('VPS workloads')
    expect(meter.textContent).toContain('Per token')
    expect(meter.textContent).toContain('1d 0h')
  })
  it('warns plainly when Runtime is empty and workloads are held', () => {
    const rt = {
      balance_seconds: 0, balance_days: 0, burn_seconds_per_hour: 0,
      vps_workloads: 2, tier: 'free', seconds_per_token: 86400,
      grace_ends_at: '2026-12-10T00:00:00Z', in_grace: true, held_workloads: 2,
    } as RuntimeStatus
    render(<PoolMeters pool={POOL} runtime={rt} />)
    const meter = screen.getByTestId('runtime-meter')
    expect(meter.textContent).toContain('Empty — held')
    expect(meter.textContent).toContain('Held workloads')
    expect(meter.textContent).toContain('Deleted after')
  })
})

function stubFetch(backups: unknown[] = []) {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string) => {
      if (url === '/api/templates') return { ok: true, status: 200, json: async () => ({ templates: [] }) } as Response
      if (url === '/api/vm-templates') return { ok: true, status: 200, json: async () => ({ vm_templates: [] }) } as Response
      if (url.endsWith('/backups')) return { ok: true, status: 200, json: async () => ({ backups, slots: 5 }) } as Response
      if (url.endsWith('/snapshots')) return { ok: true, status: 200, json: async () => ({ snapshots: [], price_cents_per_month: 50 }) } as Response
      return { ok: false, status: 404, json: async () => ({}) } as Response
    }),
  )
}

const base = {
  cpu_percent: 25, ram_mb: 256, disk_mb: 1024, driver: 'mock', provider_id: 'mock-1', created_at: '',
}

function renderList(workloads: Workload[]) {
  // The list pages server-side now: serve the same rows from the
  // paged endpoint the page fetches.
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string) => {
      if (url.startsWith('/api/workloads?')) {
        return { ok: true, status: 200, json: async () => ({ workloads, total: workloads.length, page: 1, page_size: 10 }) } as Response
      }
      return { ok: false, status: 404, json: async () => ({}) } as Response
    }),
  )
  return renderPage(<WorkloadListPage />, { app: { ...baseApp(), workloads, pool: POOL } })
}

function renderDetail(w: Workload) {
  return renderPage(<WorkloadDetailPage />, {
    app: { ...baseApp(), workloads: [w], pool: POOL },
    route: `/workloads/${w.id}`,
    path: '/workloads/:id',
  })
}

describe('WorkloadListPage Phase 5 states', () => {
  beforeEach(() => stubFetch())
  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
  })

  it('shows queue position on a queued workload', async () => {
    const w = { ...base, id: 'wq', name: 'queued-one', kind: 'game', state: 'queued', queue_position: 2 } as Workload
    renderList([w])
    expect(await screen.findByTestId('queue-line')).toBeTruthy()
    expect(screen.getByText(/position/)).toBeTruthy()
    expect(screen.getByText('2')).toBeTruthy()
    // A queued workload can leave the queue via the stop button.
    expect(screen.getByRole('button', { name: 'Leave queue' })).toBeTruthy()
  })

  it('shows limbo countdowns on parked and hibernated game workloads', async () => {
    const parked = {
      ...base, id: 'wp', name: 'parked-one', kind: 'game', state: 'parked', idle_seconds: 200000,
      hibernates_at: '2026-12-09T00:00:00Z',
    } as Workload
    const hib = {
      ...base, id: 'wh', name: 'hib-one', kind: 'game', state: 'hibernated', idle_seconds: 500000,
      deletes_at: '2026-12-16T00:00:00Z',
    } as Workload
    renderList([parked, hib])
    expect(await screen.findByText(/parked by the idle policy/)).toBeTruthy()
    expect(screen.getByText(/hibernated; deleted/)).toBeTruthy()
    // Start is available from both limbo states.
    const starts = screen.getAllByRole('button', { name: 'Start' })
    expect(starts.every((b) => !(b as HTMLButtonElement).disabled)).toBe(true)
  })

  it('shows the Runtime hold note on a held VPS workload', async () => {
    const ct = { ...base, id: 'wh2', name: 'held-ct', kind: 'container', state: 'stopped', runtime_hold: true } as Workload
    renderList([ct])
    expect(await screen.findByText(/Held — Runtime is empty/)).toBeTruthy()
  })
})

describe('WorkloadDetailPage Phase 5 sections', () => {
  beforeEach(() => stubFetch())
  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
  })

  it('says plainly that container backups are a paid add-on', async () => {
    const ct = { ...base, id: 'wc', name: 'ct-one', kind: 'container', state: 'running' } as Workload
    renderDetail(ct)
    // Design3: sections live behind detail-page tabs now — open the
    // Snapshots tab; the assertions themselves are unchanged.
    fireEvent.click(screen.getByRole('tab', { name: 'Snapshots' }))
    expect(await screen.findByText(/Backups are not included for containers\/VMs on the free tier — snapshots are a paid add-on/)).toBeTruthy()
    expect(screen.queryByTestId('backups-section')).toBeNull()
  })

  it('renders the backups section with slot usage for game workloads', async () => {
    stubFetch([
      { id: 'b1', workload_id: 'wg', name: 'before-upgrade', archive_ref: 'mock-archive-1', size_bytes: 2048, created_at: '2026-12-04T10:00:00Z' },
    ])
    const g = { ...base, id: 'wg', name: 'mc', kind: 'game', state: 'running' } as Workload
    renderDetail(g)
    // Design3: open the Backups tab first (see above).
    fireEvent.click(screen.getByRole('tab', { name: 'Backups' }))
    expect(await screen.findByText(/1 \/ 5 slots used/)).toBeTruthy()
    expect(screen.getByText('before-upgrade')).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Restore' })).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Create backup' })).toBeTruthy()
  })
})
