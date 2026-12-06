import { formatRuntime, type Pool, type RuntimeStatus } from '../api'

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
export default function PoolMeters({ pool, balances, runtime }: { pool: Pool; balances?: Record<string, number>; runtime?: RuntimeStatus | null }) {
  return (
    <div className="pool-box" data-testid="pool-meters">
      <h4>Your pool</h4>
      <Meter label="CPU" used={pool.used_cpu_percent} total={pool.total_cpu_percent} unit="%" />
      <Meter label="Memory" used={pool.used_ram_mb} total={pool.total_ram_mb} unit="MB" />
      <Meter label="Disk" used={pool.used_disk_mb} total={pool.total_disk_mb} unit="MB" />
      {runtime && (
        <div className="meter" data-testid="runtime-meter">
          <div className="meter-head">
            <span>Runtime</span>
            <b>{formatRuntime(runtime.balance_seconds)}</b>
          </div>
          {/* Fix pass: label/value rows like the meters above —
              the old free-text sentence wrapped mid-unit at
              sidebar width ("1 token = 1d" / "0h"). Same facts,
              one row each, values never wrap. */}
          <div className="pool-rows">
            {runtime.in_grace ? (
              <>
                <div className="pool-row">
                  <span>Status</span>
                  <b>Empty — held</b>
                </div>
                <div className="pool-row">
                  <span>Held workloads</span>
                  <b>{runtime.held_workloads}</b>
                </div>
                <div className="pool-row">
                  <span>Deleted after</span>
                  <b>{runtime.grace_ends_at ? new Date(runtime.grace_ends_at).toLocaleDateString() : 'grace period'}</b>
                </div>
              </>
            ) : runtime.burn_seconds_per_hour > 0 ? (
              <>
                <div className="pool-row">
                  <span>Burn rate</span>
                  <b>{formatRuntime(runtime.burn_seconds_per_hour)} / hour</b>
                </div>
                <div className="pool-row">
                  <span>VPS workloads</span>
                  <b>{runtime.vps_workloads}</b>
                </div>
              </>
            ) : (
              <div className="pool-row">
                <span>Burn rate</span>
                <b>Not burning</b>
              </div>
            )}
            <div className="pool-row">
              <span>Per token</span>
              <b>{formatRuntime(runtime.seconds_per_token)}</b>
            </div>
          </div>
        </div>
      )}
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
