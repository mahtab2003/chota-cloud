// Design2 ("zinc app") tests: the hand-rolled chart components, the
// dashboard balance-series maths, and the topbar quick-jump search.
import { describe, expect, it } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { Donut, HBars, Sparkline } from './components/charts'
import { balanceSeries } from './pages/Dashboard'
import Shell from './app/Shell'
import { AppContext } from './app/AppContext'
import { baseApp } from './test-utils'
import type { LedgerEntry } from './api'

describe('charts', () => {
  it('Donut renders one arc per non-zero segment plus the centre total', () => {
    const { container } = render(
      <Donut
        segments={[
          { label: 'running', value: 3, color: '#3fb96f' },
          { label: 'stopped', value: 1, color: '#e0a63f' },
          { label: 'queued', value: 0, color: '#6d8dff' },
        ]}
        centerValue="4"
        centerLabel="workloads"
      />,
    )
    // background ring + 2 non-zero arcs
    expect(container.querySelectorAll('circle')).toHaveLength(3)
    expect(screen.getByText('4')).toBeTruthy()
    expect(screen.getByLabelText('workloads: 4')).toBeTruthy()
  })

  it('Donut with a zero total renders just the empty ring', () => {
    const { container } = render(<Donut segments={[]} centerValue="0" centerLabel="workloads" />)
    expect(container.querySelectorAll('circle')).toHaveLength(1)
  })

  it('HBars clamps to 100% and exposes progressbar values', () => {
    render(<HBars items={[{ label: 'CPU', value: 150, max: 100, display: '150 / 100%' }]} />)
    const bar = screen.getByRole('progressbar', { name: 'CPU' })
    expect(bar.getAttribute('aria-valuenow')).toBe('100')
    expect(screen.getByText('150 / 100%')).toBeTruthy()
  })

  it('Sparkline draws a line for 2+ points and nothing for fewer', () => {
    const { container, rerender } = render(<Sparkline points={[1, 4, 2, 8]} label="trend" />)
    expect(container.querySelectorAll('path')).toHaveLength(2) // area + line
    rerender(<Sparkline points={[5]} label="trend" />)
    expect(container.querySelector('svg')).toBeNull()
  })
})

describe('balanceSeries', () => {
  const entry = (amount: number, day: string): LedgerEntry => ({
    id: amount,
    currency: 'tokens',
    amount,
    reason: 'test',
    created_at: `2026-12-${day}T10:00:00Z`,
  })

  it('walks oldest to newest and lands exactly on the current balance', () => {
    const entries = [entry(-30, '03'), entry(100, '01'), entry(10, '02'), { ...entry(999, '02'), currency: 'credits' }]
    // tokens only: +100, +10, -30 -> ends at 80 when current is 80
    expect(balanceSeries(entries, 'tokens', 80)).toEqual([100, 110, 80])
  })

  it('returns an empty series without history', () => {
    expect(balanceSeries([], 'tokens', 0)).toEqual([])
  })
})

describe('Shell quick jump', () => {
  it('finds a workload by name and navigates on Enter', () => {
    render(
      <AppContext.Provider
        value={baseApp({
          account: { id: 'a1', username: 'demo', role: 'user', tier: 'free', discord_linked: false } as never,
          pool: { total_cpu_percent: 100, used_cpu_percent: 0, free_cpu_percent: 100, total_ram_mb: 1024, used_ram_mb: 0, free_ram_mb: 1024, total_disk_mb: 10240, used_disk_mb: 0, free_disk_mb: 10240 } as never,
          workloads: [
            { id: 'w9', name: 'zebra-server', kind: 'game', state: 'running', cpu_percent: 50, ram_mb: 512, disk_mb: 1024 } as never,
          ],
        })}
      >
        <MemoryRouter initialEntries={['/']}>
          <Shell>
            <div>page body</div>
          </Shell>
        </MemoryRouter>
      </AppContext.Provider>,
    )
    const input = screen.getByLabelText('Quick jump to a page or workload')
    fireEvent.change(input, { target: { value: 'zebra' } })
    const hit = screen.getByRole('option', { name: /zebra-server/ })
    expect(hit).toBeTruthy()
    fireEvent.keyDown(input, { key: 'Enter' })
    // navigation happened: the combobox cleared and closed
    expect((input as HTMLInputElement).value).toBe('')
  })
})
