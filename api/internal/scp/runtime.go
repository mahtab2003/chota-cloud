package scp

import (
	"fmt"
	"time"
)

// ---------- Runtime clock (Phase 5; Plan v2 §9) ----------
// One account-wide Runtime balance (seconds) governs the VPS kinds
// (container/vm): every such workload burns 1 hour of Runtime per
// hour it EXISTS (running or stopped), exactly as Plan v2 §9
// specifies. Game/app workloads never burn Runtime — limbo governs
// them instead. New accounts start with 3 days (COPIED). Tokens top
// Runtime up at 1 Token = 1 day (2 days with Plus or above), spent
// through the tokens ledger atomically and idempotently. At zero,
// VPS workloads stop and a 3-day grace starts: top up in time and
// held workloads restore as-left; let the grace lapse and the VPS
// workloads are deleted.
//
// Accounting is materialised: a settlement pass converts elapsed
// time into burn whenever the clock is read, topped up, or ticked,
// so the balance is exact at every observation without a per-second
// writer. Settlement is approximate only across workload-count
// changes inside one unsettled interval (bounded by the worker's
// tick cadence and by settlement on every create/delete).

type RuntimeStatus struct {
	BalanceSeconds  int64      `json:"balance_seconds"`
	BalanceDays     float64    `json:"balance_days"`
	BurnPerHour     int64      `json:"burn_seconds_per_hour"`
	VPSWorkloads    int        `json:"vps_workloads"`
	Tier            string     `json:"tier"`
	SecondsPerToken int64      `json:"seconds_per_token"`
	LapsedAt        *time.Time `json:"lapsed_at,omitempty"`
	GraceEndsAt     *time.Time `json:"grace_ends_at,omitempty"`
	InGrace         bool       `json:"in_grace"`
	HeldWorkloads   int        `json:"held_workloads"`
}

func (s *Service) vpsWorkloads(accountID string) ([]Workload, error) {
	// Phase 7: paid VPS workloads are excluded — they burn no
	// Runtime (Plan v2 §12 rail 3) and are never lapse-held.
	rows, err := s.store.query(
		`SELECT `+workloadCols+` FROM workloads WHERE account_id=? AND kind IN ('container','vm') AND paid=0 ORDER BY created_at`, accountID)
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
	return out, rows.Err()
}

func (s *Service) persistRuntime(a *Account) error {
	lapsed := ""
	if !a.runtimeLapsedAt.IsZero() {
		lapsed = fmtT(a.runtimeLapsedAt)
	}
	_, err := s.store.exec(
		`UPDATE accounts SET runtime_seconds=?, runtime_updated_at=?, runtime_lapsed_at=? WHERE id=?`,
		a.runtimeSeconds, fmtT(a.runtimeUpdated), lapsed, a.ID)
	return err
}

// settleRuntimeLocked converts elapsed time into Runtime burn for
// one account and persists the result, firing the lapse (stop +
// hold) exactly once when the balance crosses zero. Caller must hold
// writeMu (or be the only writer, e.g. a test).
func (s *Service) settleRuntimeLocked(accountID string) error {
	a, err := s.AccountByID(accountID)
	if err != nil {
		return err
	}
	now := s.clock.Now()
	if a.runtimeUpdated.IsZero() {
		a.runtimeUpdated = now
		return s.persistRuntime(a)
	}
	elapsed := now.Sub(a.runtimeUpdated)
	if elapsed <= 0 {
		return nil
	}
	vps, err := s.vpsWorkloads(accountID)
	if err != nil {
		return err
	}
	rate := int64(len(vps))
	a.runtimeUpdated = now
	if rate == 0 || a.runtimeSeconds <= 0 {
		if a.runtimeSeconds < 0 {
			a.runtimeSeconds = 0
		}
		return s.persistRuntime(a)
	}
	burn := int64(elapsed.Seconds()) * rate
	if burn < a.runtimeSeconds {
		a.runtimeSeconds -= burn
		return s.persistRuntime(a)
	}
	// The balance crosses zero inside this interval: the exact lapse
	// moment is when the remaining seconds would have run out.
	zeroAt := a.runtimeUpdated.Add(-elapsed).Add(time.Duration(float64(a.runtimeSeconds) / float64(rate) * float64(time.Second)))
	a.runtimeSeconds = 0
	if err := s.persistRuntime(a); err != nil {
		return err
	}
	if a.runtimeLapsedAt.IsZero() {
		a.runtimeLapsedAt = zeroAt
		if err := s.persistRuntime(a); err != nil {
			return err
		}
		s.applyRuntimeLapse(a, vps, zeroAt)
	}
	return nil
}

// applyRuntimeLapse stops the account's running VPS workloads and
// marks every existing VPS workload as held by the lapse, so a
// top-up can restore them as-left (was_running remembers which ones
// to start again).
func (s *Service) applyRuntimeLapse(a *Account, vps []Workload, at time.Time) {
	for i := range vps {
		w := &vps[i]
		wasRunning := w.State == "running"
		if wasRunning && w.ProviderID != "" {
			_ = s.provFor(w).Stop(w.ProviderID)
		}
		state := w.State
		if wasRunning {
			state = "stopped"
		}
		_, _ = s.store.exec(
			`UPDATE workloads SET state=?, runtime_hold=1, was_running=?, updated_at=? WHERE id=?`,
			state, boolInt(wasRunning), fmtT(s.clock.Now()), w.ID)
	}
	_, _ = s.store.exec(
		`INSERT INTO standing_entries(account_id, kind, reason, created_at) VALUES(?,?,?,?)`,
		a.ID, "note", "runtime exhausted — VPS workloads stopped; 3-day grace started", fmtT(at))
	s.audit(a.ID, "system", "runtime.lapsed",
		fmt.Sprintf("runtime reached zero at %s; %d VPS workload(s) held", fmtT(at), len(vps)))
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// runtimeStatusLocked reads the (already settled) clock state.
// Caller must have settled first (see RuntimeStatus).
func (s *Service) runtimeStatusLocked(accountID string) (*RuntimeStatus, error) {
	a, err := s.AccountByID(accountID)
	if err != nil {
		return nil, err
	}
	vps, err := s.vpsWorkloads(accountID)
	if err != nil {
		return nil, err
	}
	held := 0
	for _, w := range vps {
		if w.RuntimeHold {
			held++
		}
	}
	st := &RuntimeStatus{
		BalanceSeconds:  a.runtimeSeconds,
		BalanceDays:     float64(a.runtimeSeconds) / RuntimeSecondsPerDay,
		BurnPerHour:     int64(len(vps)) * 3600,
		VPSWorkloads:    len(vps),
		Tier:            a.Tier,
		SecondsPerToken: RuntimeSecondsPerDay * runtimeDayMultiplier(a.Tier),
		HeldWorkloads:   held,
	}
	if !a.runtimeLapsedAt.IsZero() {
		lapsed := a.runtimeLapsedAt
		graceEnd := lapsed.Add(s.RuntimeGrace)
		st.LapsedAt = &lapsed
		st.GraceEndsAt = &graceEnd
		st.InGrace = a.runtimeSeconds <= 0 && s.clock.Now().Before(graceEnd)
	}
	return st, nil
}

// RuntimeStatus settles the account's clock and returns its state.
func (s *Service) RuntimeStatus(accountID string) (*RuntimeStatus, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if err := s.settleRuntimeLocked(accountID); err != nil {
		return nil, err
	}
	return s.runtimeStatusLocked(accountID)
}

// TopUpRuntime spends tokens from the tokens ledger and credits
// Runtime in the same locked section: the spend and the credit are
// atomic, and replaying the same idempotency key returns the
// original result WITHOUT crediting Runtime twice.
func (s *Service) TopUpRuntime(a *Account, tokens int64, idemKey string) (*RuntimeStatus, bool, error) {
	if tokens <= 0 || tokens > 100000 {
		return nil, false, fmt.Errorf("%w: tokens must be 1..100000", ErrValidation)
	}
	if idemKey == "" || len(idemKey) > 128 {
		return nil, false, fmt.Errorf("%w: idempotency_key required (max 128)", ErrValidation)
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if err := s.settleRuntimeLocked(a.ID); err != nil {
		return nil, false, err
	}
	_, replay, err := s.ledgerPostLocked(a.ID, a.ID, "tokens", -tokens, "runtime top-up", idemKey)
	if err != nil {
		return nil, false, err
	}
	if replay {
		st, err := s.runtimeStatusLocked(a.ID)
		return st, true, err
	}
	acct, err := s.AccountByID(a.ID)
	if err != nil {
		return nil, false, err
	}
	add := tokens * RuntimeSecondsPerDay * runtimeDayMultiplier(acct.Tier)
	acct.runtimeSeconds += add
	acct.runtimeUpdated = s.clock.Now()
	wasLapsed := !acct.runtimeLapsedAt.IsZero()
	if acct.runtimeSeconds > 0 {
		acct.runtimeLapsedAt = time.Time{}
	}
	if err := s.persistRuntime(acct); err != nil {
		return nil, false, err
	}
	s.audit(a.ID, a.ID, "runtime.topup",
		fmt.Sprintf("%d token(s) -> +%ds runtime (balance %ds)", tokens, add, acct.runtimeSeconds))
	if wasLapsed && acct.runtimeSeconds > 0 {
		s.restoreRuntimeHeld(acct)
	}
	st, err := s.runtimeStatusLocked(a.ID)
	return st, false, err
}

// restoreRuntimeHeld lifts the lapse hold after a top-up: workloads
// that were running at the lapse start again; the rest stay stopped
// — restored as-left (Plan v2 §9).
func (s *Service) restoreRuntimeHeld(a *Account) {
	vps, err := s.vpsWorkloads(a.ID)
	if err != nil {
		return
	}
	for i := range vps {
		w := &vps[i]
		if !w.RuntimeHold {
			continue
		}
		_, _ = s.store.exec(`UPDATE workloads SET runtime_hold=0, was_running=0 WHERE id=?`, w.ID)
		if w.wasRunning && w.ProviderID != "" {
			if err := s.provFor(w).Start(w.ProviderID); err == nil {
				now := s.clock.Now()
				_, _ = s.store.exec(
					`UPDATE workloads SET state='running', last_activity_at=?, updated_at=? WHERE id=?`,
					fmtT(now), fmtT(now), w.ID)
			} else {
				s.audit(a.ID, "system", "runtime.restore_failed", w.Name+": "+err.Error())
			}
		}
	}
	s.audit(a.ID, "system", "runtime.restored", "held VPS workloads restored after top-up")
}

// RuntimeTick is one runtime-worker pass over all accounts: settle
// every clock (firing lapses), then delete the VPS workloads of any
// account whose grace has expired with the clock still at zero.
// Returns how many workloads were deleted.
func (s *Service) RuntimeTick() (int, error) {
	rows, err := s.store.query(`SELECT id FROM accounts`)
	if err != nil {
		return 0, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	deleted := 0
	now := s.clock.Now()
	for _, id := range ids {
		if _, err := s.RuntimeStatus(id); err != nil { // settles + may lapse
			return deleted, err
		}
		a, err := s.AccountByID(id)
		if err != nil {
			return deleted, err
		}
		if a.runtimeLapsedAt.IsZero() || a.runtimeSeconds > 0 {
			continue
		}
		if now.Before(a.runtimeLapsedAt.Add(s.RuntimeGrace)) {
			continue // still in grace
		}
		vps, err := s.vpsWorkloads(id)
		if err != nil {
			return deleted, err
		}
		for i := range vps {
			w := &vps[i]
			if w.ProviderID != "" {
				_ = s.provFor(w).Delete(w.ProviderID)
			}
			if _, err := s.store.exec(`DELETE FROM workloads WHERE id=?`, w.ID); err != nil {
				return deleted, err
			}
			s.audit(id, "system", "runtime.grace_deleted",
				fmt.Sprintf("%s %s deleted: runtime grace (%s) expired with the clock at zero", w.Kind, w.Name, s.RuntimeGrace))
			deleted++
		}
		_, _ = s.store.exec(
			`INSERT INTO standing_entries(account_id, kind, reason, created_at) VALUES(?,?,?,?)`,
			id, "note", "runtime grace expired — VPS workloads deleted", fmtT(now))
		a.runtimeLapsedAt = time.Time{}
		a.runtimeUpdated = now
		if err := s.persistRuntime(a); err != nil {
			return deleted, err
		}
	}
	return deleted, nil
}

// SetAccountTier sets an account's membership tier (admin action).
// Phase 6: an admin grant is recorded as membership source "admin"
// with no expiry; lowering a tier runs the allowance-cut settler
// because the tier pool bonus shrinks with it.
func (s *Service) SetAccountTier(actorID, accountID, tier string) (*Account, error) {
	if tier != "free" && tier != "plus" && tier != "premium" {
		return nil, fmt.Errorf("%w: tier must be free|plus|premium", ErrValidation)
	}
	s.writeMu.Lock()
	if _, err := s.store.exec(
		`UPDATE accounts SET tier=?, membership_source='admin', membership_starts_at=?, membership_ends_at='', membership_auto_renew=0 WHERE id=?`,
		tier, fmtT(s.clock.Now()), accountID); err != nil {
		s.writeMu.Unlock()
		return nil, err
	}
	s.audit(accountID, actorID, "account.tier", "tier set to "+tier+" (admin grant)")
	s.writeMu.Unlock()
	_ = s.SettlePool(accountID)
	return s.AccountByID(accountID)
}
