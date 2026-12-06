/** Hand-rolled SVG data visualisation in the design system (no chart
 * library): donut, horizontal bars, sparkline. Every component reads
 * real API data at its call site — nothing here invents numbers.
 * Colours are chosen to read on BOTH glass themes (Design3): mid-tone
 * hues with enough saturation for the light theme and enough
 * lightness for the dark one; tracks and text ride theme tokens. */
import type { LedgerEntry } from '../api'

/* The same semantic state palette as the badge classes in
   theme.css (fix pass): running = green, stopped = neutral grey,
   queued/starting = amber, parked/hibernated = violet,
   suspended/error = red. SVG fills use the dark-theme solid of
   each family; both themes read the same hue. */
export const STATE_COLORS: Record<string, string> = {
  running: '#3fb96f',
  active: '#3fb96f',
  online: '#3fb96f',
  paid: '#3fb96f',
  stopped: '#8e8e97',
  closed: '#8e8e97',
  created: '#8e8e97',
  cancelled: '#e5534b',
  queued: '#e0a63f',
  starting: '#e0a63f',
  pending: '#e0a63f',
  open: '#e0a63f',
  awaiting_staff: '#e0a63f',
  review: '#e0a63f',
  awaiting_user: '#4cc3d9',
  parked: '#a78bfa',
  hibernated: '#a78bfa',
  resolved: '#a78bfa',
  suspended: '#e5534b',
  past_due: '#e5534b',
  offline: '#e5534b',
  failed: '#e5534b',
  terminated: '#e5534b',
}

/** Cumulative balance series for one currency from ledger entries
 * (entries arrive newest-first; the series walks oldest to newest,
 * anchored so the last point equals the current balance). */
export function balanceSeries(entries: LedgerEntry[], currency: string, current: number): number[] {
  const rows = entries
    .filter((e) => e.currency === currency)
    .slice()
    .sort((a, b) => new Date(a.created_at).getTime() - new Date(b.created_at).getTime())
  if (rows.length === 0) return []
  let bal = current - rows.reduce((a, e) => a + e.amount, 0)
  return rows.map((e) => (bal += e.amount))
}

export function stateColor(state: string): string {
  return STATE_COLORS[state] ?? '#a1a1aa'
}

export interface DonutSegment {
  label: string
  value: number
  color: string
}

/** Donut with a centred total. Segments render in order, clockwise
 * from 12 o'clock; a zero total renders an empty zinc ring. */
export function Donut({
  segments,
  size = 148,
  thickness = 17,
  centerValue,
  centerLabel,
}: {
  segments: DonutSegment[]
  size?: number
  thickness?: number
  centerValue: string
  centerLabel: string
}) {
  const total = segments.reduce((a, s) => a + s.value, 0)
  const r = (size - thickness) / 2
  const c = 2 * Math.PI * r
  let acc = 0
  return (
    <svg
      width={size}
      height={size}
      viewBox={`0 0 ${size} ${size}`}
      role="img"
      aria-label={`${centerLabel}: ${centerValue}`}
      style={{ flex: '0 0 auto' }}
    >
      <circle cx={size / 2} cy={size / 2} r={r} fill="none" stroke="var(--track)" strokeWidth={thickness} />
      {total > 0 &&
        segments
          .filter((s) => s.value > 0)
          .map((s) => {
            const frac = s.value / total
            const dash = Math.max(0, frac * c - 2.5)
            const offset = -acc * c
            acc += frac
            return (
              <circle
                key={s.label}
                cx={size / 2}
                cy={size / 2}
                r={r}
                fill="none"
                stroke={s.color}
                strokeWidth={thickness}
                strokeDasharray={`${dash} ${c - dash}`}
                strokeDashoffset={offset}
                transform={`rotate(-90 ${size / 2} ${size / 2})`}
                strokeLinecap="butt"
              />
            )
          })}
      <text x="50%" y="47%" textAnchor="middle" fill="var(--text)" fontSize="25" fontWeight="800">
        {centerValue}
      </text>
      <text x="50%" y="62%" textAnchor="middle" fill="var(--muted)" fontSize="11" fontWeight="600">
        {centerLabel}
      </text>
    </svg>
  )
}

export interface HBarItem {
  label: string
  value: number
  max: number
  display: string
  color?: string
}

/** Labelled horizontal bars (pool usage, capacity breakdowns). */
export function HBars({ items }: { items: HBarItem[] }) {
  return (
    <div>
      {items.map((it) => {
        const p = it.max > 0 ? Math.min(100, Math.round((it.value / it.max) * 100)) : 0
        return (
          <div className="hbar" key={it.label}>
            <div className="hbar-head">
              <span>{it.label}</span>
              <b>{it.display}</b>
            </div>
            <div
              className="hbar-track"
              role="progressbar"
              aria-valuenow={p}
              aria-valuemin={0}
              aria-valuemax={100}
              aria-label={it.label}
            >
              <div
                className="hbar-fill"
                style={{
                  width: `${p}%`,
                  background:
                    it.color ?? (p >= 100 ? 'linear-gradient(90deg,#c23b34,var(--danger))' : p >= 80 ? 'linear-gradient(90deg,#c98f2b,var(--warn))' : 'linear-gradient(90deg,var(--accent-deep),var(--accent))'),
                }}
              />
            </div>
          </div>
        )
      })}
    </div>
  )
}

/** Sparkline of a numeric series (e.g. a currency balance over time).
 * Renders an accent line over a soft area fill; a flat series renders
 * as a midline. Needs at least 2 points — callers show a hint instead
 * when history is too short. */
export function Sparkline({
  points,
  width = 264,
  height = 58,
  label,
}: {
  points: number[]
  width?: number
  height?: number
  label: string
}) {
  if (points.length < 2) return null
  const min = Math.min(...points)
  const max = Math.max(...points)
  const span = max - min || 1
  const pad = 4
  const stepX = (width - pad * 2) / (points.length - 1)
  const xy = points.map((v, i) => {
    const x = pad + i * stepX
    const y = pad + (1 - (v - min) / span) * (height - pad * 2)
    return [x, y] as const
  })
  const line = xy.map(([x, y], i) => `${i === 0 ? 'M' : 'L'}${x.toFixed(1)},${y.toFixed(1)}`).join(' ')
  const area = `${line} L${(width - pad).toFixed(1)},${height} L${pad},${height} Z`
  const [lx, ly] = xy[xy.length - 1]
  return (
    <svg width="100%" height={height} viewBox={`0 0 ${width} ${height}`} preserveAspectRatio="none" role="img" aria-label={label}>
      <path d={area} fill="var(--accent)" opacity={0.12} />
      <path d={line} fill="none" stroke="var(--accent)" strokeWidth={2} strokeLinejoin="round" strokeLinecap="round" />
      <circle cx={lx} cy={ly} r={3.2} fill="var(--accent-strong)" stroke="var(--glass-2)" strokeWidth={1.4} />
    </svg>
  )
}
