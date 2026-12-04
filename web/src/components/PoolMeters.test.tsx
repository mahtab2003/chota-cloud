import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'

afterEach(cleanup)
import PoolMeters, { Meter } from './PoolMeters'
import type { Pool } from '../api'

const pool: Pool = {
  total_cpu_percent: 100,
  total_ram_mb: 1024,
  total_disk_mb: 10240,
  used_cpu_percent: 50,
  used_ram_mb: 1024,
  used_disk_mb: 2048,
  free_cpu_percent: 50,
  free_ram_mb: 0,
  free_disk_mb: 8192,
  discord_bonus_ram_mb: 0,
}

describe('PoolMeters', () => {
  it('renders all three pool dimensions with used/total', () => {
    render(<PoolMeters pool={pool} balances={{ credits: 5, tokens: 500, funds: 200 }} />)
    expect(screen.getByText('CPU')).toBeTruthy()
    expect(screen.getByText('Memory')).toBeTruthy()
    expect(screen.getByText('Disk')).toBeTruthy()
    expect(screen.getByText('50 / 100 %')).toBeTruthy()
    expect(screen.getByText('1024 / 1024 MB')).toBeTruthy()
    expect(screen.getByText('500')).toBeTruthy() // tokens balance
    expect(screen.getByText('€2.00')).toBeTruthy() // funds are cents
  })

  it('meter fill width matches usage percentage and clamps at 100', () => {
    const { container } = render(<Meter label="CPU" used={50} total={100} unit="%" />)
    const fill = container.querySelector('.meter-fill') as HTMLElement
    expect(fill.style.width).toBe('50%')
    const { container: c2 } = render(<Meter label="RAM" used={9999} total={100} unit="MB" />)
    const fill2 = c2.querySelector('.meter-fill') as HTMLElement
    expect(fill2.style.width).toBe('100%')
    expect(fill2.className).toContain('full')
  })

  it('exposes progressbar semantics for accessibility', () => {
    render(<Meter label="Disk" used={25} total={100} unit="MB" />)
    const bar = screen.getByRole('progressbar')
    expect(bar.getAttribute('aria-valuenow')).toBe('25')
  })
})
