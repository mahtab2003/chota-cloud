package scp

import (
	"fmt"
	"time"
)

// ---------- activity + limbo / idle policy (Phase 5; Plan v2 §4) ----------
// Game/app workloads are governed by limbo, not the Runtime clock:
// idle beyond LimboStopAfter they are stopped and parked; parked
// beyond LimboHibernateAfter they are hibernated (reservation kept,
// state marked); hibernated beyond LimboDeleteAfter they are deleted.
// Every transition is audit-logged, and the workload carries its next
// deadline (HibernatesAt / DeletesAt) so the panel can count down.
// Activity = create, start, stop, console/log access, and the
// explicit activity ping (POST /api/workloads/{id}/activity).

// touchActivity stamps a workload's last-activity time with the
// service clock. Internal: no ownership check (callers checked).
func (s *Service) touchActivity(w *Workload) error {
	now := s.clock.Now()
	_, err := s.store.exec(`UPDATE workloads SET last_activity_at=? WHERE id=?`, fmtT(now), w.ID)
	if err == nil {
		w.LastActivityAt = now
	}
	return err
}

// TouchActivity is the explicit activity ping: the owner tells the
// platform "this workload is in use", resetting its limbo clock.
func (s *Service) TouchActivity(a *Account, id string) (*Workload, error) {
	w, err := s.GetWorkload(a.ID, id)
	if err != nil {
		return nil, err
	}
	if w.State == "suspended" {
		return nil, ErrSuspended
	}
	if err := s.touchActivity(w); err != nil {
		return nil, err
	}
	s.audit(a.ID, a.ID, "workload.activity", w.Kind+" "+w.Name)
	return s.GetWorkload(a.ID, id)
}

// LimboTick is one limbo-worker pass over every game workload. A
// workload makes at most one transition per pass (park, then
// hibernate, then delete are separate passes), so fake-clock tests
// can step through the exact thresholds. Returns transition counts
// by kind ("parked", "hibernated", "deleted").
func (s *Service) LimboTick() (map[string]int, error) {
	counts := map[string]int{}
	// Phase 7: paid game workloads are exempt from limbo (Plan v2
	// §12 rail 3: dedicated capacity has no limbo).
	rows, err := s.store.query(
		`SELECT ` + workloadCols + ` FROM workloads WHERE kind='game' AND paid=0 AND state IN ('running','stopped','parked','hibernated')`)
	if err != nil {
		return counts, err
	}
	var ws []Workload
	for rows.Next() {
		w, err := scanWorkload(rows)
		if err != nil {
			rows.Close()
			return counts, err
		}
		ws = append(ws, *w)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return counts, err
	}
	now := s.clock.Now()
	for i := range ws {
		w := &ws[i]
		owner, err := s.AccountByID(w.AccountID)
		if err != nil {
			continue
		}
		switch w.State {
		case "running", "stopped":
			if w.LastActivityAt.IsZero() || now.Sub(w.LastActivityAt) < s.LimboStopAfter {
				continue
			}
			if w.State == "running" && w.ProviderID != "" {
				if err := s.provFor(w).Stop(w.ProviderID); err != nil {
					s.audit(w.AccountID, "system", "limbo.park_failed", w.Name+": "+err.Error())
					continue
				}
			}
			if _, err := s.store.exec(
				`UPDATE workloads SET state='parked', limbo_since=?, updated_at=? WHERE id=?`,
				fmtT(now), fmtT(now), w.ID); err != nil {
				return counts, err
			}
			s.audit(w.AccountID, "system", "limbo.parked",
				fmt.Sprintf("%s idle for %s (>= %s) — stopped and parked", w.Name, now.Sub(w.LastActivityAt).Round(time.Minute), s.LimboStopAfter))
			counts["parked"]++
			_ = owner
		case "parked":
			if w.LimboSince == nil || now.Sub(*w.LimboSince) < s.LimboHibernateAfter {
				continue
			}
			if _, err := s.store.exec(
				`UPDATE workloads SET state='hibernated', hibernated_at=?, updated_at=? WHERE id=?`,
				fmtT(now), fmtT(now), w.ID); err != nil {
				return counts, err
			}
			s.audit(w.AccountID, "system", "limbo.hibernated",
				fmt.Sprintf("%s parked for %s — hibernated (reservation kept)", w.Name, now.Sub(*w.LimboSince).Round(time.Minute)))
			counts["hibernated"]++
		case "hibernated":
			if w.HibernatedAt == nil || now.Sub(*w.HibernatedAt) < s.LimboDeleteAfter {
				continue
			}
			if w.ProviderID != "" {
				if err := s.provFor(w).Delete(w.ProviderID); err != nil {
					s.audit(w.AccountID, "system", "limbo.delete_failed", w.Name+": "+err.Error())
					continue
				}
			}
			if bks, err := s.backupsForWorkload(w.ID); err == nil && len(bks) > 0 {
				if bd, ok := s.provFor(w).(BackupDriver); ok {
					for _, b := range bks {
						_ = bd.DeleteBackup(w.ProviderID, b.ArchiveRef)
					}
				}
				_, _ = s.store.exec(`DELETE FROM backups WHERE workload_id=?`, w.ID)
			}
			if _, err := s.store.exec(`DELETE FROM workloads WHERE id=?`, w.ID); err != nil {
				return counts, err
			}
			s.audit(w.AccountID, "system", "limbo.deleted",
				fmt.Sprintf("%s hibernated for %s — deleted, reservation released", w.Name, now.Sub(*w.HibernatedAt).Round(time.Minute)))
			counts["deleted"]++
		}
	}
	return counts, nil
}
