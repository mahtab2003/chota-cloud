package scp

import (
	"context"
	"time"
)

// Worker is the Phase 5 background lifecycle worker. One Tick runs
// every periodic pass in dependency order:
//
//  1. suspension restoration (Phase 2's Restorer pass, unchanged)
//  2. Runtime settlement + grace deletion (may stop VPS workloads)
//  3. limbo transitions for idle game workloads
//  4. start-queue release (capacity may have freed in passes 2–3)
//
// Tick is called directly by fake-clock tests; Run ticks on a real
// interval in the server binary. Errors in one pass do not block the
// others — each pass is retried on the next tick.
type Worker struct {
	svc      *Service
	Interval time.Duration
}

func NewWorker(svc *Service, interval time.Duration) *Worker {
	if interval <= 0 {
		interval = 30 * time.Second
	}
	return &Worker{svc: svc, Interval: interval}
}

type TickResult struct {
	SuspensionsLifted int
	RuntimeDeleted    int
	LimboParked       int
	LimboHibernated   int
	LimboDeleted      int
	QueueStarted      int
	// Phase 6 passes.
	MembershipsSettled int
	InvitesPaid        int
	// Phase 7 passes: paid-workload billing + snapshot renewals.
	PaidRenewed        int
	PaidResumed        int
	PaidPastDue        int
	PaidDeletedUnpaid  int
	PaidCancelledEnded int
	SnapshotsRenewed   int
	SnapshotsDeleted   int
	// Altare Part B: strict-limit compliance pass.
	ComplianceChecked   int
	ComplianceCorrected int
	ComplianceStopped   int
}

func (w *Worker) Tick() TickResult {
	var res TickResult
	if n, err := w.svc.RestoreExpiredSuspensions(); err == nil {
		res.SuspensionsLifted = n
	}
	// Phase 6: membership expiry / auto-renew / downgrade-settle and
	// invite retention payouts run before the queue pass so a
	// downgrade's allowance cuts land before anything new starts.
	if n, err := w.svc.MembershipTick(); err == nil {
		res.MembershipsSettled = n
	}
	if n, err := w.svc.SettleInvites(); err == nil {
		res.InvitesPaid = n
	}
	if n, err := w.svc.RuntimeTick(); err == nil {
		res.RuntimeDeleted = n
	}
	if counts, err := w.svc.LimboTick(); err == nil {
		res.LimboParked = counts["parked"]
		res.LimboHibernated = counts["hibernated"]
		res.LimboDeleted = counts["deleted"]
	}
	if n, err := w.svc.ProcessQueue(); err == nil {
		res.QueueStarted = n
	}
	// Phase 7: money settlement runs last — renewals charge Funds,
	// failures move paid workloads to past-due (and delete after the
	// plan's 3 days), snapshot renewals charge or delete.
	if pr, err := w.svc.PaidBillingTick(); err == nil {
		res.PaidRenewed = pr.Renewed
		res.PaidResumed = pr.Resumed
		res.PaidPastDue = pr.PastDue
		res.PaidDeletedUnpaid = pr.DeletedUnpaid
		res.PaidCancelledEnded = pr.CancelledEnded
	}
	if sr, err := w.svc.SnapshotBillingTick(); err == nil {
		res.SnapshotsRenewed = sr.Renewed
		res.SnapshotsDeleted = sr.DeletedUnpaid
	}
	// Altare Part B: strict-limit compliance — re-read enforced caps
	// for running LXC/Docker workloads (throttled per workload),
	// correct drift, stop + flag what cannot be corrected.
	res.ComplianceChecked, res.ComplianceCorrected, res.ComplianceStopped = w.svc.ComplianceTick()
	return res
}

func (w *Worker) Run(ctx context.Context) {
	t := time.NewTicker(w.Interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			w.Tick()
		}
	}
}
