package scp

import "time"

// Phase 5 configuration defaults, each traced to Plan v2.
//
// Limbo (Plan v2 §4/§7, COPIED from the plugged.host model): game/app
// servers unused for 2 days are stopped (parked), later hibernated,
// and deleted after a week hibernated. The plan pins the first (2d)
// and last (1 week after hibernation) thresholds; the parked ->
// hibernated dwell is the one number the plan leaves open ("later"),
// set here to 3 days and kept as a config value.
const (
	DefaultLimboStopAfter      = 48 * time.Hour
	DefaultLimboHibernateAfter = 72 * time.Hour
	DefaultLimboDeleteAfter    = 7 * 24 * time.Hour
)

// Backups (Plan v2 §4, COPIED): up to 5 user backups per game/app
// server on the free tier. Containers/VMs get NO free backups (paid
// snapshot add-on is a later phase) — the panel says so plainly.
const DefaultBackupSlots = 5

// Runtime clock (Plan v2 §9, COPIED): every account starts with
// 3 days of Runtime; each VPS-kind workload burns 1 hour of Runtime
// per hour it exists (running or stopped); 1 Token = +1 day of
// Runtime (with Plus, +2 days). When Runtime lapses, VPS workloads
// stop; topped up within 3 days they restore as-left; after 3 days
// they are deleted.
const (
	RuntimeInitialSeconds = 3 * 24 * 3600
	RuntimeSecondsPerDay  = 24 * 3600
	DefaultRuntimeGrace   = 3 * 24 * time.Hour
)

// TierPriority is the start-queue priority of a membership tier
// (Plan v2 §4: free, then Plus, then Premium first). Phase 5 wires
// the hook only — accounts carry a tier (default "free") and the
// queue orders by it; the ladder itself (buying tiers with Tokens)
// is the economy phase.
func TierPriority(tier string) int {
	switch tier {
	case "premium", "ultra":
		return 2
	case "plus":
		return 1
	default:
		return 0
	}
}

// ---------- Phase 7 money configuration (Plan v2 §9/§10/§12/§15) ----------

// Funds top-up packs in EUR cents (Plan v2 §9 + §12 rail 3, COPIED):
// EUR 1 / 5 / 10, sold via the payment provider. The plan names no
// custom-amount top-up, so the packs are the whole menu.
var FundsTopupPacksEURCents = []int64{100, 500, 1000}

// Paid dedicated workloads (Plan v2 §12 rail 3, COPIED): from
// EUR 2/month — CPU EUR 1 per thread per month, memory EUR 1 per GB
// per month, 100 GB storage included. Billed monthly from Funds;
// unpaid at renewal the workload is suspended (stopped, past due)
// and deleted 3 days later (Plan v2 §10, COPIED).
const (
	PaidMinMonthlyCents   = 200    // EUR 2/month floor (COPIED "from EUR 2/month")
	PaidCPUCentsPerThread = 100    // EUR 1 per thread per month (COPIED)
	PaidRAMCentsPerGB     = 100    // EUR 1 per GB per month (COPIED)
	PaidStorageIncludedMB = 102400 // 100 GB storage included (COPIED)
	PaidPeriodDays        = 30     // one billing month
	PaidPastDueGraceDays  = 3      // "deleted 3 days later" (COPIED)
	PaidPastDueGrace      = PaidPastDueGraceDays * 24 * time.Hour
)

// Paid VPS snapshots (Plan v2 §4): "Snapshot retention is a paid
// add-on billed from Funds" (RECOMMENDED in the plan). The plan
// publishes NO snapshot price and NO billing period, so both are
// implementation choices, labelled RECOMMENDED: EUR 0.50 per
// snapshot per 30-day month, charged at creation and renewed
// monthly by the worker; a renewal that cannot be charged deletes
// the snapshot (documented in money.go).
const (
	DefaultSnapshotPriceCents = 50
	SnapshotPeriodDays        = 30
)

// runtimeDayMultiplier: how many days of Runtime one Token buys at
// this tier (Plan v2 §9: 1 day free, 2 days with Plus or above).
func runtimeDayMultiplier(tier string) int64 {
	if TierPriority(tier) >= 1 {
		return 2
	}
	return 1
}
