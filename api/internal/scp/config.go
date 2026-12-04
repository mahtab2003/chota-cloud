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

// runtimeDayMultiplier: how many days of Runtime one Token buys at
// this tier (Plan v2 §9: 1 day free, 2 days with Plus or above).
func runtimeDayMultiplier(tier string) int64 {
	if TierPriority(tier) >= 1 {
		return 2
	}
	return 1
}
