import type { Pool } from '../api'

function pct(used: number, total: number): number {
  if (total <= 0) return 0
  return Math.min(100, Math.round((used / total) * 100))
}

function fillClass(p: number): string {
  if (p >= 100) return 'meter-fill full'
  if (p >= 80) return 'meter-fill hot'
  return 'meter-fill'
}

export function Meter({ label, used, total, unit }: { label: string; used: number; total: number; unit: string }) {
  const p = pct(used, total)
  return (
    <div className="meter">
      <div className="meter-head">
        <span>{label}</span>
        <b>
          {used} / {total} {unit}
        </b>
      </div>
      <div className="meter-track" role="progressbar" aria-valuenow={p} aria-valuemin={0} aria-valuemax={100} aria-label={label}>
        <div className={fillClass(p)} style={{ width: `${p}%` }} data-testid={`meter-${label}`} />
      </div>
    </div>
  )
}

/** Live pool meters — the pool is always visible (Plan §5 hard UI rule). */
export default function PoolMeters({ pool, balances }: { pool: Pool; balances?: Record<string, number> }) {
  return (
    <div className="pool-box" data-testid="pool-meters">
      <h4>Your pool</h4>
      <Meter label="CPU" used={pool.used_cpu_percent} total={pool.total_cpu_percent} unit="%" />
      <Meter label="Memory" used={pool.used_ram_mb} total={pool.total_ram_mb} unit="MB" />
      <Meter label="Disk" used={pool.used_disk_mb} total={pool.total_disk_mb} unit="MB" />
      {balances && (
        <div className="wallet-mini">
          <span>Credits <b>{balances.credits ?? 0}</b></span>
          <span>Tokens <b>{balances.tokens ?? 0}</b></span>
          <span>Funds <b>€{((balances.funds ?? 0) / 100).toFixed(2)}</b></span>
        </div>
      )}
    </div>
  )
}
