package scp

import (
	"context"
	"time"
)

// RestoreExpiredSuspensions lifts every suspension whose 1-hour window
// has expired, across all accounts, restoring workloads to 'stopped'.
// Phase 1 only restored lazily on the suspended account's next
// authenticated request; Phase 2 runs this from a background worker so
// restoration happens on time even if the user never comes back.
// Returns how many suspensions were lifted.
func (s *Service) RestoreExpiredSuspensions() (int, error) {
	rows, err := s.store.query(
		`SELECT DISTINCT account_id FROM suspensions WHERE lifted_at IS NULL AND ends_at<=?`,
		fmtT(s.clock.Now()))
	if err != nil {
		return 0, err
	}
	var accounts []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		accounts = append(accounts, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	lifted := 0
	for _, accountID := range accounts {
		// An account could in principle hold several expired rows;
		// CheckSuspension lifts the latest one per call.
		for i := 0; i < 10; i++ {
			ok, err := s.CheckSuspension(accountID)
			if err != nil {
				return lifted, err
			}
			if !ok {
				break
			}
			lifted++
		}
	}
	return lifted, nil
}

// Restorer is the background suspension-restoration worker. Tick performs
// one pass (used directly by fake-clock tests); Run ticks on a real
// interval until the context is cancelled (used by the server binary).
type Restorer struct {
	svc      *Service
	Interval time.Duration
}

func NewRestorer(svc *Service, interval time.Duration) *Restorer {
	if interval <= 0 {
		interval = 30 * time.Second
	}
	return &Restorer{svc: svc, Interval: interval}
}

func (r *Restorer) Tick() (int, error) {
	return r.svc.RestoreExpiredSuspensions()
}

func (r *Restorer) Run(ctx context.Context) {
	t := time.NewTicker(r.Interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			_, _ = r.Tick() // errors are transient; the next tick retries
		}
	}
}
