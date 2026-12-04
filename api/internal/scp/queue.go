package scp

import (
	"fmt"
	"sort"
	"time"
)

// ---------- start queue (Phase 5; Plan v2 §15 Phase 3) ----------
// When the target node (or, for the mock driver, the platform) is at
// capacity, a create/start request is QUEUED instead of failing. A
// background worker releases queued workloads as capacity frees:
// highest membership priority first, then round-robin across accounts
// (one flooding account cannot starve the others), FIFO within an
// account. Queue position and state are visible on the workload.

type capacity struct{ cpu, ram, disk int }

// capacityOK reports whether w could run now on its target, counting
// the workloads already running there. For node-backed workloads the
// node's usage is the greater of the panel's own reservation sum and
// the node's heartbeat-reported usage (the heartbeat is the node's
// ground truth; the reservation sum is what the panel promised). A
// capacity dimension of 0 means "not configured" and does not gate.
// The account pool is NOT re-checked here: a workload's reservation
// is already held from creation in every non-deleted state.
func (s *Service) capacityOK(w *Workload) (bool, error) {
	c, r, d := w.Cost()
	if w.NodeID != "" {
		n, err := s.nodeByID(w.NodeID)
		if err != nil {
			return false, err
		}
		used, err := s.nodeRunningUsage(w.NodeID, w.ID)
		if err != nil {
			return false, err
		}
		if n.UsedCPU > used.cpu {
			used.cpu = n.UsedCPU
		}
		if n.UsedRAMMB > used.ram {
			used.ram = n.UsedRAMMB
		}
		if n.UsedDiskMB > used.disk {
			used.disk = n.UsedDiskMB
		}
		return fits(used, capacity{c, r, d}, capacity{n.CapacityCPU, n.CapacityRAMMB, n.CapacityDiskMB}), nil
	}
	// Mock driver: one in-process "platform" whose capacity is an
	// operator/test setting; zero = unlimited (the dev default).
	if s.MockCapacityCPU == 0 && s.MockCapacityRAMMB == 0 && s.MockCapacityDiskMB == 0 {
		return true, nil
	}
	used, err := s.driverRunningUsage("mock", w.ID)
	if err != nil {
		return false, err
	}
	return fits(used, capacity{c, r, d}, capacity{s.MockCapacityCPU, s.MockCapacityRAMMB, s.MockCapacityDiskMB}), nil
}

func fits(used, add, cap capacity) bool {
	if cap.cpu > 0 && used.cpu+add.cpu > cap.cpu {
		return false
	}
	if cap.ram > 0 && used.ram+add.ram > cap.ram {
		return false
	}
	if cap.disk > 0 && used.disk+add.disk > cap.disk {
		return false
	}
	return true
}

func (s *Service) nodeRunningUsage(nodeID, excludeID string) (capacity, error) {
	return s.usageWhere(`node_id=? AND state='running'`, nodeID, excludeID)
}

func (s *Service) driverRunningUsage(driver, excludeID string) (capacity, error) {
	return s.usageWhere(`driver=? AND state='running'`, driver, excludeID)
}

func (s *Service) usageWhere(cond, arg, excludeID string) (capacity, error) {
	rows, err := s.store.query(
		`SELECT id, kind, cpu_percent, ram_mb, disk_mb FROM workloads WHERE `+cond, arg)
	if err != nil {
		return capacity{}, err
	}
	defer rows.Close()
	var out capacity
	for rows.Next() {
		var id, kind string
		var w Workload
		if err := rows.Scan(&id, &kind, &w.CPUPercent, &w.RAMMB, &w.DiskMB); err != nil {
			return capacity{}, err
		}
		if id == excludeID {
			continue
		}
		w.Kind = kind
		c, r, d := w.Cost()
		out.cpu += c
		out.ram += r
		out.disk += d
	}
	return out, rows.Err()
}

// enqueueWorkload parks a start request in the queue (state 'queued').
// A workload queued at CREATE has no provider instance yet; a workload
// queued at START keeps its instance and is only started later.
func (s *Service) enqueueWorkload(a *Account, w *Workload, why string) (*Workload, error) {
	now := s.clock.Now()
	queuedAt := now
	if w.QueuedAt != nil {
		queuedAt = *w.QueuedAt // re-queueing keeps the original place
	}
	prio := TierPriority(a.Tier)
	if _, err := s.store.exec(
		`UPDATE workloads SET state='queued', queued_at=?, queue_priority=?, updated_at=? WHERE id=?`,
		fmtT(queuedAt), prio, fmtT(now), w.ID); err != nil {
		return nil, err
	}
	w.State, w.QueuePriority = "queued", prio
	w.QueuedAt = &queuedAt
	s.audit(a.ID, a.ID, "workload.queued", fmt.Sprintf("%s %s: %s", w.Kind, w.Name, why))
	return w, nil
}

// queuedWorkloads returns every queued workload in the platform's
// release order: priority (desc), then the fairness order computed by
// queueOrder. The same order defines the user-visible queue position.
func (s *Service) queuedWorkloads() ([]Workload, error) {
	rows, err := s.store.query(
		`SELECT ` + workloadCols + ` FROM workloads WHERE state='queued'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Workload
	for rows.Next() {
		w, err := scanWorkload(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *w)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Fairness is seeded with each account's HISTORICAL release
	// count (from the audit log), so round-robin continues across
	// worker passes: an account that already received the last
	// releases waits until the others catch up.
	served, err := s.releasedCounts()
	if err != nil {
		return nil, err
	}
	return queueOrder(out, served), nil
}

// releasedCounts counts, per account, how many workloads have ever
// been released from the queue (audit action workload.queue_released).
func (s *Service) releasedCounts() (map[string]int, error) {
	rows, err := s.store.query(
		`SELECT account_id, COUNT(*) FROM audit_log WHERE action='workload.queue_released' GROUP BY account_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

// queueOrder sorts queued workloads into release order. Priority
// groups release first (higher priority drains before lower starts);
// within a priority group, accounts are served round-robin — in each
// round every account contributes its oldest queued workload — so a
// single account flooding the queue gets no more than its fair share
// of each round. served counts releases already made this pass
// (ProcessQueue passes its running counts so fairness holds across a
// whole drain, not just within the snapshot).
func queueOrder(in []Workload, served map[string]int) []Workload {
	if served == nil {
		served = map[string]int{}
	}
	remaining := append([]Workload(nil), in...)
	sort.SliceStable(remaining, func(i, j int) bool {
		if remaining[i].QueuePriority != remaining[j].QueuePriority {
			return remaining[i].QueuePriority > remaining[j].QueuePriority
		}
		qi, qj := queuedAtOf(remaining[i]), queuedAtOf(remaining[j])
		if !qi.Equal(qj) {
			return qi.Before(qj)
		}
		return remaining[i].ID < remaining[j].ID
	})
	var out []Workload
	for len(remaining) > 0 {
		// The head of the sorted remainder fixes the priority group
		// for this round.
		prio := remaining[0].QueuePriority
		// Accounts present in this priority group, least-served first,
		// ties broken by their oldest queued workload.
		type acct struct {
			id     string
			oldest time.Time
		}
		byAcct := map[string]*acct{}
		for _, w := range remaining {
			if w.QueuePriority != prio {
				continue
			}
			a, ok := byAcct[w.AccountID]
			if !ok {
				a = &acct{id: w.AccountID, oldest: queuedAtOf(w)}
				byAcct[w.AccountID] = a
			}
			if q := queuedAtOf(w); q.Before(a.oldest) {
				a.oldest = q
			}
		}
		accts := make([]*acct, 0, len(byAcct))
		for _, a := range byAcct {
			accts = append(accts, a)
		}
		sort.Slice(accts, func(i, j int) bool {
			if served[accts[i].id] != served[accts[j].id] {
				return served[accts[i].id] < served[accts[j].id]
			}
			if !accts[i].oldest.Equal(accts[j].oldest) {
				return accts[i].oldest.Before(accts[j].oldest)
			}
			return accts[i].id < accts[j].id
		})
		// One workload per account for this round.
		progress := false
		for _, a := range accts {
			for i, w := range remaining {
				if w.AccountID == a.id && w.QueuePriority == prio {
					out = append(out, w)
					remaining = append(remaining[:i], remaining[i+1:]...)
					served[a.id]++
					progress = true
					break
				}
			}
		}
		if !progress {
			break // cannot happen (group non-empty), but never spin
		}
	}
	return out
}

func queuedAtOf(w Workload) time.Time {
	if w.QueuedAt != nil {
		return *w.QueuedAt
	}
	return w.CreatedAt
}

// QueueFor returns the account's queued workloads in release order
// with their platform-wide positions filled in.
func (s *Service) QueueFor(accountID string) ([]Workload, error) {
	all, err := s.queuedWorkloads()
	if err != nil {
		return nil, err
	}
	var out []Workload
	for i := range all {
		if all[i].AccountID == accountID {
			all[i].QueuePosition = i + 1
			out = append(out, all[i])
		}
	}
	return out, nil
}

// ProcessQueue is one queue-worker pass: it walks the release order
// and starts every queued workload that fits now, skipping (this
// pass) any that still don't — a big workload stuck at the head must
// not block smaller ones behind it forever, but fairness order is
// always tried first. Returns how many workloads were started.
func (s *Service) ProcessQueue() (int, error) {
	ordered, err := s.queuedWorkloads()
	if err != nil {
		return 0, err
	}
	started := 0
	attempted := map[string]bool{}
	// Continue the historical round-robin (same seed queuedWorkloads
	// uses), then keep counting this pass's releases on top.
	served, err := s.releasedCounts()
	if err != nil {
		return 0, err
	}
	for {
		// Recompute the order with the served counts so round-robin
		// fairness spans the whole pass.
		ordered = queueOrder(filterQueued(ordered, attempted), served)
		if len(ordered) == 0 {
			return started, nil
		}
		w := ordered[0]
		attempted[w.ID] = true
		a, err := s.AccountByID(w.AccountID)
		if err != nil {
			continue
		}
		if sus, _ := s.ActiveSuspension(a.ID); sus != nil {
			continue // suspended accounts' workloads wait out the hour
		}
		if w.Kind == "container" || w.Kind == "vm" {
			st, err := s.RuntimeStatus(a.ID) // settles the clock first
			if err != nil {
				return started, err
			}
			if st.BalanceSeconds <= 0 {
				continue
			}
		}
		s.startMu.Lock()
		ok, err := s.capacityOK(&w)
		if err != nil {
			s.startMu.Unlock()
			return started, err
		}
		if !ok {
			s.startMu.Unlock()
			continue
		}
		err = s.startViaDriver(a, &w)
		s.startMu.Unlock()
		if err != nil {
			s.audit(a.ID, "system", "workload.queue_start_failed", w.Kind+" "+w.Name+": "+err.Error())
			continue
		}
		s.audit(a.ID, "system", "workload.queue_released", w.Kind+" "+w.Name)
		served[a.ID]++
		started++
		// Loop: capacity changed, recompute from the fresh snapshot.
		fresh, err := s.queuedWorkloads()
		if err != nil {
			return started, err
		}
		ordered = fresh
	}
}

func filterQueued(in []Workload, attempted map[string]bool) []Workload {
	out := in[:0]
	for _, w := range in {
		if !attempted[w.ID] {
			out = append(out, w)
		}
	}
	return out
}

// decorateWorkload fills the computed read-model fields (queue
// position, idle age, limbo deadlines) for API responses.
func (s *Service) decorateWorkload(w *Workload) {
	now := s.clock.Now()
	if !w.LastActivityAt.IsZero() {
		if d := now.Sub(w.LastActivityAt); d > 0 {
			w.IdleSeconds = int64(d.Seconds())
		}
	}
	switch w.State {
	case "queued":
		if all, err := s.queuedWorkloads(); err == nil {
			for i := range all {
				if all[i].ID == w.ID {
					w.QueuePosition = i + 1
					break
				}
			}
		}
	case "parked":
		if w.LimboSince != nil {
			t := w.LimboSince.Add(s.LimboHibernateAfter)
			w.HibernatesAt = &t
		}
	case "hibernated":
		if w.HibernatedAt != nil {
			t := w.HibernatedAt.Add(s.LimboDeleteAfter)
			w.DeletesAt = &t
		}
	}
}
