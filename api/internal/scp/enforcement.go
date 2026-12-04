package scp

import (
	"fmt"
	"time"
)

// ---------- Phase 6: enforcement wiring (Plan v2 §8) ----------
// Level 1 is DECIDED and unchanged from Phase 1: crossing a limit or
// suspicious activity suspends ALL of the account's workloads for
// 1 hour, automatically, with audit + standing entries. The ladder
// above it is Plan v2 §8 RECOMMENDED:
//
//	Level 1  first offence                 -> 1-hour suspension
//	Level 2  repeat offence within 30 days -> 24-hour suspension
//	Level 3  third offence, or a critical finding -> account review:
//	         workloads stay suspended until a human resolves it
//	Level 4  illegal abuse or ban evasion  -> termination
//
// Abuse signals feeding the ladder: repeated over-allocation probing
// (Phase 1 counter, now routed here), claim-fraud signals (forged /
// expired / replayed claim tokens — FraudSignalThreshold inside the
// window make one offence), abuse-scan classes reported by admins or
// future node scanners (RecordOffence), and alt-account signals
// (recorded on the account's placeholder AltSignal field).
//
// Every transition writes audit + standing entries; the standing
// record is user-visible, and levels 2-4 are appealable by ticket
// (Plan v2 §8) — tickets are a later phase; the standing/appeals
// page explains the route.

// reviewSuspensionDuration stands in for "until a human reviews":
// far enough out that the automatic restorer never lifts it.
const reviewSuspensionDuration = 100 * 365 * 24 * time.Hour

// suspendLocked creates a suspension of the given level and suspends
// the account's workloads. Caller must hold writeMu and have checked
// that no suspension is active (or use RecordOffence, which handles
// escalation over an active one).
func (s *Service) suspendLocked(actorID, accountID, reason string, level int, duration time.Duration) (*Suspension, error) {
	now := s.clock.Now()
	sus := &Suspension{ID: newID(), AccountID: accountID, Reason: reason, Level: level,
		StartedAt: now, EndsAt: now.Add(duration)}
	if _, err := s.store.exec(
		`INSERT INTO suspensions(id, account_id, reason, level, started_at, ends_at) VALUES(?,?,?,?,?,?)`,
		sus.ID, accountID, reason, level, fmtT(sus.StartedAt), fmtT(sus.EndsAt)); err != nil {
		return nil, err
	}
	// Phase 7 (Plan v2 §7/§12): PAID workloads are not suspended —
	// they are billed in Funds, not governed by the free tier's
	// enforcement. The account-level suspension still applies (the
	// user cannot log in and act); only the paid workloads keep
	// running.
	if _, err := s.store.exec(
		`UPDATE workloads SET state='suspended', suspended_by=?, updated_at=? WHERE account_id=? AND paid=0 AND state IN ('creating','running','stopped','queued','parked','hibernated')`,
		sus.ID, fmtT(now), accountID); err != nil {
		return nil, err
	}
	_, _ = s.store.exec(
		`INSERT INTO standing_entries(account_id, kind, reason, created_at) VALUES(?,?,?,?)`,
		accountID, "suspension", fmt.Sprintf("level %d: %s", level, reason), fmtT(now))
	s.audit(accountID, actorID, "enforcement.suspension_started",
		fmt.Sprintf("level %d (%s): %s", level, duration, reason))
	return sus, nil
}

// liftSuspensionLocked manually lifts a suspension (admin review
// resolution), restoring its workloads to stopped. Caller holds
// writeMu.
func (s *Service) liftSuspensionLocked(actorID string, sus *Suspension, note string) error {
	now := s.clock.Now()
	if _, err := s.store.exec(`UPDATE suspensions SET lifted_at=? WHERE id=?`, fmtT(now), sus.ID); err != nil {
		return err
	}
	if _, err := s.store.exec(
		`UPDATE workloads SET state='stopped', suspended_by='', updated_at=? WHERE suspended_by=?`,
		fmtT(now), sus.ID); err != nil {
		return err
	}
	_, _ = s.store.exec(
		`INSERT INTO standing_entries(account_id, kind, reason, created_at) VALUES(?,?,?,?)`,
		sus.AccountID, "suspension_lifted", note, fmtT(now))
	s.audit(sus.AccountID, actorID, "enforcement.suspension_lifted", note+" ("+sus.ID+")")
	return nil
}

// offenceCount counts ladder offences (standing kind='offence') for
// an account inside the ladder window.
func (s *Service) offenceCount(accountID string) (int, error) {
	cutoff := fmtT(s.clock.Now().Add(-s.OffenceWindow))
	var n int
	err := s.store.queryRow(
		`SELECT COUNT(*) FROM standing_entries WHERE account_id=? AND kind='offence' AND created_at>=?`,
		accountID, cutoff).Scan(&n)
	return n, err
}

// RecordOffence records one abuse offence and applies the ladder.
// class is the trigger class (limit_probing | claim_fraud |
// abuse_scan | alt_signal | illegal | admin). An "illegal" class
// goes straight to level 4 (termination), per Plan v2 §8.
func (s *Service) RecordOffence(actorID, accountID, class, detail string) (*Suspension, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	return s.recordOffenceLocked(actorID, accountID, class, detail)
}

func (s *Service) recordOffenceLocked(actorID, accountID, class, detail string) (*Suspension, error) {
	now := s.clock.Now()
	prior, err := s.offenceCount(accountID)
	if err != nil {
		return nil, err
	}
	level := prior + 1
	if class == "illegal" {
		level = 4
	}
	if level > 3 && class != "illegal" {
		level = 3
	}
	reason := fmt.Sprintf("%s: %s", class, detail)
	_, _ = s.store.exec(
		`INSERT INTO standing_entries(account_id, kind, reason, created_at) VALUES(?,?,?,?)`,
		accountID, "offence", fmt.Sprintf("level %d offence (%s)", level, reason), fmtT(now))
	s.audit(accountID, actorID, "enforcement.offence", fmt.Sprintf("level %d: %s", level, reason))

	if level >= 4 {
		return s.terminateLocked(actorID, accountID, reason)
	}
	var duration time.Duration
	switch level {
	case 1:
		duration = s.SuspensionDuration // DECIDED: exactly 1 hour
	case 2:
		duration = s.Level2Duration // RECOMMENDED: 24 hours
	default: // 3: until human review
		duration = reviewSuspensionDuration
		if _, err := s.store.exec(`UPDATE accounts SET review_state='review' WHERE id=?`, accountID); err != nil {
			return nil, err
		}
	}
	// Escalation over an active suspension: extend the existing row
	// (workloads are already suspended under its id) instead of
	// stacking a second suspension the restorer could lift early.
	if existing, err := s.ActiveSuspension(accountID); err != nil {
		return nil, err
	} else if existing != nil {
		ends := now.Add(duration)
		if ends.After(existing.EndsAt) {
			if _, err := s.store.exec(`UPDATE suspensions SET ends_at=?, level=?, reason=? WHERE id=?`,
				fmtT(ends), level, reason, existing.ID); err != nil {
				return nil, err
			}
			existing.EndsAt = ends
			existing.Level = level
			existing.Reason = reason
		}
		_, _ = s.store.exec(
			`INSERT INTO standing_entries(account_id, kind, reason, created_at) VALUES(?,?,?,?)`,
			accountID, "suspension", fmt.Sprintf("level %d (escalated): %s", level, reason), fmtT(now))
		s.audit(accountID, actorID, "enforcement.suspension_escalated",
			fmt.Sprintf("level %d until %s: %s", level, fmtT(existing.EndsAt), reason))
		return existing, nil
	}
	return s.suspendLocked(actorID, accountID, reason, level, duration)
}

// terminateLocked is ladder level 4: the account is terminated —
// indefinite suspension, review_state='terminated' (Authenticate
// and Login refuse it), standing + audit written.
func (s *Service) terminateLocked(actorID, accountID, reason string) (*Suspension, error) {
	if _, err := s.store.exec(`UPDATE accounts SET review_state='terminated' WHERE id=?`, accountID); err != nil {
		return nil, err
	}
	_, _ = s.store.exec(
		`INSERT INTO standing_entries(account_id, kind, reason, created_at) VALUES(?,?,?,?)`,
		accountID, "note", "account terminated (level 4): "+reason, fmtT(s.clock.Now()))
	s.audit(accountID, actorID, "enforcement.terminated", reason)
	if existing, err := s.ActiveSuspension(accountID); err != nil {
		return nil, err
	} else if existing != nil {
		if _, err := s.store.exec(`UPDATE suspensions SET ends_at=?, level=4, reason=? WHERE id=?`,
			fmtT(s.clock.Now().Add(reviewSuspensionDuration)), reason, existing.ID); err != nil {
			return nil, err
		}
		existing.Level = 4
		existing.Reason = reason
		return existing, nil
	}
	return s.suspendLocked(actorID, accountID, reason, 4, reviewSuspensionDuration)
}

// ResolveReview is the human end of levels 3-4: "clear" lifts the
// suspension and clears the review state (the offence history stays
// — an admin may strike individual standing entries separately,
// Plan v2 §8); "terminate" applies level 4.
func (s *Service) ResolveReview(actorID, accountID, action string) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	switch action {
	case "clear":
		if sus, err := s.ActiveSuspension(accountID); err != nil {
			return err
		} else if sus != nil {
			if err := s.liftSuspensionLocked(actorID, sus, "suspension lifted by admin review"); err != nil {
				return err
			}
		}
		if _, err := s.store.exec(`UPDATE accounts SET review_state='' WHERE id=?`, accountID); err != nil {
			return err
		}
		_, _ = s.store.exec(
			`INSERT INTO standing_entries(account_id, kind, reason, created_at) VALUES(?,?,?,?)`,
			accountID, "note", "account review cleared by admin", fmtT(s.clock.Now()))
		s.audit(accountID, actorID, "enforcement.review_cleared", "")
		return nil
	case "terminate":
		_, err := s.terminateLocked(actorID, accountID, "terminated by admin review")
		return err
	default:
		return fmt.Errorf("%w: action must be clear|terminate", ErrValidation)
	}
}

// RecordClaimFraudSignal records one claim-fraud signal (forged /
// expired / replayed claim token, provider reversal). Signals are
// standing-visible; FraudSignalThreshold of them inside the window
// become a ladder offence, so one stray expired link never suspends
// anyone but a pattern does.
func (s *Service) RecordClaimFraudSignal(accountID, detail string) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	return s.recordClaimFraudSignalLocked(accountID, detail)
}

func (s *Service) recordClaimFraudSignalLocked(accountID, detail string) error {
	now := s.clock.Now()
	_, _ = s.store.exec(
		`INSERT INTO standing_entries(account_id, kind, reason, created_at) VALUES(?,?,?,?)`,
		accountID, "claim_fraud_signal", detail, fmtT(now))
	s.audit(accountID, "system", "claim.fraud_signal", detail)
	cutoff := fmtT(now.Add(-s.FraudSignalWindow))
	var n int
	if err := s.store.queryRow(
		`SELECT COUNT(*) FROM standing_entries WHERE account_id=? AND kind='claim_fraud_signal' AND created_at>=?`,
		accountID, cutoff).Scan(&n); err != nil {
		return err
	}
	if s.FraudSignalThreshold > 0 && n%s.FraudSignalThreshold == 0 {
		_, err := s.recordOffenceLocked("system", accountID, "claim_fraud",
			fmt.Sprintf("%d claim-fraud signals in %s (latest: %s)", n, s.FraudSignalWindow, detail))
		return err
	}
	return nil
}

// RecordAltSignal stores an alt-account signal on the account's
// placeholder field and feeds it to the ladder as an offence —
// the signal source (device/network fingerprinting) is a later
// phase; the field and the wiring are Phase 6.
func (s *Service) RecordAltSignal(actorID, accountID, signal string) (*Suspension, error) {
	if signal == "" || len(signal) > 200 {
		return nil, fmt.Errorf("%w: signal required (max 200)", ErrValidation)
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if _, err := s.store.exec(`UPDATE accounts SET alt_signal=? WHERE id=?`, signal, accountID); err != nil {
		return nil, err
	}
	s.audit(accountID, actorID, "enforcement.alt_signal", signal)
	return s.recordOffenceLocked(actorID, accountID, "alt_signal", signal)
}
