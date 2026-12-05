package scp

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"
)

// ---------- Phase 7: money (Plan v2 §15 Phase 7) ----------
// Plan mapping: §9/§10 (Funds ledger: real-money top-up in EUR 1/5/10
// packs; paid workloads "unpaid at month end: suspended, deleted
// 3 days later"), §12 rail 3 (paid dedicated workloads from
// EUR 2/month: CPU EUR 1/thread, memory EUR 1/GB, 100 GB storage
// included), §4 (VPS snapshot retention = paid add-on billed from
// Funds, RECOMMENDED in the plan — price/period are ours, see
// config.go), §11/§12 rail 5 (cash memberships — built in Phase 6).
//
// What is REAL here: the whole money state machine — top-up
// checkouts and exactly-once webhook crediting, refunds with the
// spent-funds block, paid-workload pricing/charging/renewal/
// past-due/cancel lifecycle, snapshot charging/renewal — all
// through the append-only Funds ledger with idempotency keys, all
// audit-logged.
//
// What is FAKE here: the payment provider. No Stripe account exists
// (owner gate), so checkouts and webhooks run through the Phase 6
// PaymentProvider interface with FakePaymentProvider — HMAC-signed,
// Stripe-shaped, and it moves NO real money. It says so in its name
// and in every panel surface. Swapping in real Stripe is a provider
// implementation + config, not a redesign.

var ErrRefundBlocked = errors.New("refund blocked")

// PaidMonthlyPriceCents prices a paid dedicated workload for one
// 30-day month (Plan v2 §12 rail 3, COPIED): EUR 1 per CPU thread
// (100% = 1 thread, rounded up), EUR 1 per GB of RAM (rounded up),
// 100 GB of storage included — asking for more storage than the
// included 100 GB is a validation error, because the plan's builder
// includes it rather than metering it. The total is floored at the
// plan's "from EUR 2/month": EUR 2.00.
func PaidMonthlyPriceCents(cpuPercent, ramMB, diskMB int) (int64, error) {
	if diskMB > PaidStorageIncludedMB {
		return 0, fmt.Errorf("%w: paid workloads include %d MB of storage; %d MB requested (Plan v2 §12)",
			ErrValidation, PaidStorageIncludedMB, diskMB)
	}
	threads := int64(math.Ceil(float64(cpuPercent) / 100))
	if threads < 1 {
		threads = 1
	}
	ramGB := int64(math.Ceil(float64(ramMB) / 1024))
	if ramGB < 1 {
		ramGB = 1
	}
	price := threads*PaidCPUCentsPerThread + ramGB*PaidRAMCentsPerGB
	if price < PaidMinMonthlyCents {
		price = PaidMinMonthlyCents
	}
	return price, nil
}

// paidPrice is the config-backed twin of PaidMonthlyPriceCents used
// by the live create path (hardening: rates are admin-editable).
func (s *Service) paidPrice(cpuPercent, ramMB, diskMB int) (int64, error) {
	if diskMB > int(s.cfgI("paid.storage_included_mb", PaidStorageIncludedMB)) {
		return 0, fmt.Errorf("%w: paid workloads include %d MB of storage; %d MB requested",
			ErrValidation, s.cfgI("paid.storage_included_mb", PaidStorageIncludedMB), diskMB)
	}
	threads := int64(math.Ceil(float64(cpuPercent) / 100))
	if threads < 1 {
		threads = 1
	}
	ramGB := int64(math.Ceil(float64(ramMB) / 1024))
	if ramGB < 1 {
		ramGB = 1
	}
	price := threads*s.cfgI("paid.cpu_cents_per_thread", PaidCPUCentsPerThread) + ramGB*s.cfgI("paid.ram_cents_per_gb", PaidRAMCentsPerGB)
	if price < s.cfgI("paid.min_cents", PaidMinMonthlyCents) {
		price = s.cfgI("paid.min_cents", PaidMinMonthlyCents)
	}
	return price, nil
}

// MoneyConfig is the read model the panel prices against: the pack
// menu, the paid-builder rates and the snapshot price, all served
// from the same constants the service charges with, plus the
// provider identity and its FAKE warning.
type MoneyConfig struct {
	Provider              string  `json:"provider"`
	FakeProvider          bool    `json:"fake_provider"`
	Warning               string  `json:"warning"`
	TopupPacksCents       []int64 `json:"topup_packs_cents"`
	PaidCPURateCents      int64   `json:"paid_cpu_cents_per_thread_month"`
	PaidRAMRateCents      int64   `json:"paid_ram_cents_per_gb_month"`
	PaidMinCents          int64   `json:"paid_min_cents_month"`
	PaidStorageIncludedMB int     `json:"paid_storage_included_mb"`
	PaidPeriodDays        int     `json:"paid_period_days"`
	PaidPastDueGraceDays  int     `json:"paid_past_due_grace_days"`
	SnapshotPriceCents    int64   `json:"snapshot_price_cents"`
	SnapshotPeriodDays    int     `json:"snapshot_period_days"`
}

func (s *Service) MoneyConfig() MoneyConfig {
	provider := "none"
	if s.Payments != nil {
		provider = s.Payments.Name()
	}
	return MoneyConfig{
		Provider:              provider,
		FakeProvider:          true, // no real provider exists yet (owner gate)
		Warning:               "FAKE payment provider — no real money moves. The owner connects the real provider (Stripe) before launch.",
		TopupPacksCents:       s.topupPacks(),
		PaidCPURateCents:      s.cfgI("paid.cpu_cents_per_thread", PaidCPUCentsPerThread),
		PaidRAMRateCents:      s.cfgI("paid.ram_cents_per_gb", PaidRAMCentsPerGB),
		PaidMinCents:          s.cfgI("paid.min_cents", PaidMinMonthlyCents),
		PaidStorageIncludedMB: int(s.cfgI("paid.storage_included_mb", PaidStorageIncludedMB)),
		PaidPeriodDays:        int(s.cfgI("paid.period_days", PaidPeriodDays)),
		PaidPastDueGraceDays:  int(s.cfgI("paid.grace_days", PaidPastDueGraceDays)),
		SnapshotPriceCents:    s.SnapshotPriceCents,
		SnapshotPeriodDays:    int(s.cfgI("snapshot.period_days", SnapshotPeriodDays)),
	}
}

// ---------- payments table helpers ----------

const paymentCols = `id, account_id, provider, provider_ref, provider_payment_id, kind, amount_cents, state, refund_blocked_reason, created_at, paid_at, refunded_at`

func scanPayment(r scanner) (*Payment, error) {
	var p Payment
	var ca, pa, ra string
	if err := r.Scan(&p.ID, &p.AccountID, &p.Provider, &p.ProviderRef, &p.ProviderPaymentID, &p.Kind,
		&p.AmountCents, &p.State, &p.RefundBlockedReason, &ca, &pa, &ra); err != nil {
		return nil, err
	}
	p.CreatedAt = parseT(ca)
	if pa != "" {
		t := parseT(pa)
		p.PaidAt = &t
	}
	if ra != "" {
		t := parseT(ra)
		p.RefundedAt = &t
	}
	return &p, nil
}

func (s *Service) paymentByRef(ref string) (*Payment, error) {
	row := s.store.queryRow(`SELECT `+paymentCols+` FROM payments WHERE provider_ref=?`, ref)
	p, err := scanPayment(row)
	if err != nil {
		return nil, ErrNotFound
	}
	return p, nil
}

// PaymentsFor lists an account's payments, newest first — the Wallet
// page's top-up history, including pending and blocked refunds.
func (s *Service) PaymentsFor(accountID string) ([]Payment, error) {
	rows, err := s.store.query(
		`SELECT `+paymentCols+` FROM payments WHERE account_id=? ORDER BY created_at DESC, id DESC`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Payment
	for rows.Next() {
		p, err := scanPayment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	if out == nil {
		out = []Payment{}
	}
	return out, rows.Err()
}

// ---------- Funds top-up ----------

// StartFundsTopup opens a provider checkout for one of the plan's
// EUR packs (1/5/10 — COPIED; the plan names no custom amount) and
// records the pending payment row BEFORE any money can arrive: the
// webhook can only ever complete a row that already exists.
func (s *Service) StartFundsTopup(a *Account, amountCents int64) (*Payment, error) {
	valid := false
	for _, pack := range s.topupPacks() {
		if amountCents == pack {
			valid = true
		}
	}
	if !valid {
		return nil, fmt.Errorf("%w: top-up packs are EUR 1 / 5 / 10 (Plan v2 §9)", ErrValidation)
	}
	if s.Payments == nil {
		return nil, errors.New("no payment provider configured")
	}
	ref, err := s.Payments.CreateTopupCheckout(a.ID, amountCents)
	if err != nil {
		return nil, err
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	now := s.clock.Now()
	p := &Payment{
		ID: newID(), AccountID: a.ID, Provider: s.Payments.Name(), ProviderRef: ref,
		Kind: "topup", AmountCents: amountCents, State: "pending", CreatedAt: now,
	}
	if _, err := s.store.exec(
		`INSERT INTO payments(id, account_id, provider, provider_ref, provider_payment_id, kind, amount_cents, state, refund_blocked_reason, created_at, paid_at, refunded_at)
		 VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
		p.ID, p.AccountID, p.Provider, p.ProviderRef, "", p.Kind, p.AmountCents, p.State, "", fmtT(now), "", ""); err != nil {
		return nil, err
	}
	s.audit(a.ID, a.ID, "funds.topup_started",
		fmt.Sprintf("%d EUR cents via %s, ref %s (FAKE provider — no real money)", amountCents, p.Provider, ref))
	return p, nil
}

// TopupWebhookPayload is what the provider's webhook carries: the
// checkout ref, the provider's own payment id, and the outcome.
type TopupWebhookPayload struct {
	PaymentID string `json:"payment_id"`
	Status    string `json:"status"` // paid | failed | cancelled
}

// CompleteFundsTopup is the provider webhook for top-ups:
// signature-verified, no session (providers have none), and the
// credit is EXACTLY ONCE per provider payment id — the Funds ledger
// entry's idempotency key IS the payment id, so a replayed webhook
// (providers retry) can never double-credit. Failed/cancelled
// outcomes credit nothing. A "paid" outcome for a checkout that
// already completed under a DIFFERENT payment id is rejected: one
// checkout is one payment.
func (s *Service) CompleteFundsTopup(ref string, payload []byte, signature string) (*Payment, bool, error) {
	if s.Payments == nil || !s.Payments.VerifyCallback(ref, payload, signature) {
		s.audit("", "payment-provider", "funds.topup_bad_signature", "webhook rejected for ref "+ref)
		return nil, false, fmt.Errorf("%w: bad provider signature", ErrClaimToken)
	}
	var pl TopupWebhookPayload
	if err := json.Unmarshal(payload, &pl); err != nil || pl.PaymentID == "" ||
		(pl.Status != "paid" && pl.Status != "failed" && pl.Status != "cancelled") {
		return nil, false, fmt.Errorf("%w: webhook payload must carry payment_id and status paid|failed|cancelled", ErrValidation)
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	p, err := s.paymentByRef(ref)
	if err != nil {
		return nil, false, err
	}
	now := s.clock.Now()
	switch p.State {
	case "paid":
		if pl.Status == "paid" && pl.PaymentID == p.ProviderPaymentID {
			return p, true, nil // webhook retry: already credited, exactly once
		}
		if pl.Status == "paid" {
			s.audit(p.AccountID, "payment-provider", "funds.topup_second_payment_rejected",
				fmt.Sprintf("checkout %s already paid by %s; second payment %s refused", ref, p.ProviderPaymentID, pl.PaymentID))
			return nil, false, fmt.Errorf("%w: checkout already completed with payment %s", ErrValidation, p.ProviderPaymentID)
		}
		// A late failure notice for a paid payment changes nothing.
		s.audit(p.AccountID, "payment-provider", "funds.topup_late_failure_ignored",
			fmt.Sprintf("status %s for already-paid checkout %s ignored", pl.Status, ref))
		return p, true, nil
	case "failed", "cancelled", "refunded":
		// Terminal: a later outcome (even "paid") does not resurrect
		// the checkout. A real retry is a NEW checkout.
		s.audit(p.AccountID, "payment-provider", "funds.topup_terminal_callback",
			fmt.Sprintf("status %s for %s checkout %s ignored", pl.Status, p.State, ref))
		return p, true, nil
	}
	// state == pending
	if pl.Status != "paid" {
		if _, err := s.store.exec(`UPDATE payments SET state=? WHERE id=?`, pl.Status, p.ID); err != nil {
			return nil, false, err
		}
		s.audit(p.AccountID, "payment-provider", "funds.topup_"+pl.Status,
			fmt.Sprintf("checkout %s %s — no Funds credited", ref, pl.Status))
		p.State = pl.Status
		return p, false, nil
	}
	// The credit. The ledger idempotency key is the provider payment
	// id: even if two checkouts somehow carried the same payment id,
	// the second credit is a ledger replay, not a second credit.
	_, replay, err := s.ledgerPostLocked(p.AccountID, "payment-provider", "funds", p.AmountCents,
		"funds top-up (provider payment "+pl.PaymentID+")", "funds-topup-"+pl.PaymentID)
	if err != nil {
		return nil, false, err
	}
	if _, err := s.store.exec(
		`UPDATE payments SET state='paid', provider_payment_id=?, paid_at=? WHERE id=?`,
		pl.PaymentID, fmtT(now), p.ID); err != nil {
		return nil, false, err
	}
	if replay {
		s.audit(p.AccountID, "payment-provider", "funds.topup_duplicate_payment_id",
			fmt.Sprintf("payment id %s was already credited on another checkout — no second credit (ledger idempotency)", pl.PaymentID))
	} else {
		s.audit(p.AccountID, "payment-provider", "funds.topup_paid",
			fmt.Sprintf("+%d EUR cents (payment %s, ref %s)", p.AmountCents, pl.PaymentID, ref))
	}
	fresh, err := s.paymentByRef(ref)
	if err != nil {
		return nil, false, err
	}
	return fresh, replay, nil
}

// RefundFundsTopup reverses a completed top-up: a compensating
// Funds ledger entry (the top-up credit stays in history; the
// reversal is its own row, Plan v2 §9 append-only rule).
//
// DOCUMENTED REFUND RULE: a refund is BLOCKED while the account's
// Funds balance is below the top-up amount — the money was already
// spent (e.g. on a paid workload) and a reversal must not drive the
// ledger negative or claw back a running paid service silently.
// The block is recorded on the payment row
// (refund_blocked_reason), in the audit log and on the user's
// standing record, so an admin can see exactly why and retry once
// the balance covers it again. Refunds are an admin action (support
// flow); the endpoint is admin-only.
func (s *Service) RefundFundsTopup(actorID, ref string) (*Payment, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	p, err := s.paymentByRef(ref)
	if err != nil {
		return nil, err
	}
	if p.Kind != "topup" {
		return nil, fmt.Errorf("%w: only top-up payments can be refunded here", ErrValidation)
	}
	if p.State == "refunded" {
		return p, nil // idempotent: already reversed
	}
	if p.State != "paid" {
		return nil, fmt.Errorf("%w: cannot refund a %s payment", ErrValidation, p.State)
	}
	bal, err := s.Balance(p.AccountID, "funds")
	if err != nil {
		return nil, err
	}
	if bal < p.AmountCents {
		reason := fmt.Sprintf("funds balance %d EUR cents is below the top-up amount %d — the top-up was already spent; refund unblocks when the balance covers it", bal, p.AmountCents)
		if _, err := s.store.exec(`UPDATE payments SET refund_blocked_reason=? WHERE id=?`, reason, p.ID); err != nil {
			return nil, err
		}
		_, _ = s.store.exec(
			`INSERT INTO standing_entries(account_id, kind, reason, created_at) VALUES(?,?,?,?)`,
			p.AccountID, "note", "refund of EUR top-up blocked: "+reason, fmtT(s.clock.Now()))
		s.audit(p.AccountID, actorID, "funds.refund_blocked", reason+" (ref "+ref+")")
		p.RefundBlockedReason = reason
		return p, fmt.Errorf("%w: %s", ErrRefundBlocked, reason)
	}
	if _, _, err := s.ledgerPostLocked(p.AccountID, actorID, "funds", -p.AmountCents,
		"funds top-up refund (payment "+p.ProviderPaymentID+")", "funds-topup-refund-"+p.ProviderPaymentID); err != nil {
		return nil, err
	}
	now := s.clock.Now()
	if _, err := s.store.exec(
		`UPDATE payments SET state='refunded', refunded_at=?, refund_blocked_reason='' WHERE id=?`,
		fmtT(now), p.ID); err != nil {
		return nil, err
	}
	s.audit(p.AccountID, actorID, "funds.refunded",
		fmt.Sprintf("-%d EUR cents (payment %s, ref %s)", p.AmountCents, p.ProviderPaymentID, ref))
	return s.paymentByRef(ref)
}

// ---------- paid dedicated workloads: cancel + billing worker ----------

// CancelPaidWorkload stops the monthly renewal of a paid workload.
// The workload keeps running until the end of the period it already
// paid for (NextChargeAt); the billing worker then stops and
// deletes it — cancellation is never an instant kill of a paid
// service, and never another charge.
func (s *Service) CancelPaidWorkload(a *Account, id string) (*Workload, error) {
	w, err := s.GetWorkload(a.ID, id)
	if err != nil {
		return nil, err
	}
	if !w.Paid {
		return nil, fmt.Errorf("%w: only paid workloads have a renewal to cancel", ErrValidation)
	}
	if w.BillingState == "cancelled" {
		return w, nil // idempotent
	}
	if w.BillingState != "active" {
		return nil, fmt.Errorf("%w: workload is %s — nothing to cancel (top up Funds to resume billing, or delete it)", ErrValidation, w.BillingState)
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if _, err := s.store.exec(`UPDATE workloads SET billing_state='cancelled', updated_at=? WHERE id=?`,
		fmtT(s.clock.Now()), w.ID); err != nil {
		return nil, err
	}
	s.audit(a.ID, a.ID, "paid.cancelled",
		fmt.Sprintf("%s %s: renewal cancelled; runs until the paid period ends %s, then stops and is deleted", w.Kind, w.Name, fmtT(*w.NextChargeAt)))
	w.BillingState = "cancelled"
	return w, nil
}

// PaidTickResult counts what one billing pass did.
type PaidTickResult struct {
	Renewed        int
	Resumed        int
	PastDue        int
	DeletedUnpaid  int
	CancelledEnded int
}

// workloadByID loads a workload without an account filter (worker
// passes iterate across accounts).
func (s *Service) workloadByID(id string) (*Workload, error) {
	row := s.store.queryRow(`SELECT `+workloadCols+` FROM workloads WHERE id=?`, id)
	w, err := scanWorkload(row)
	if err != nil {
		return nil, ErrNotFound
	}
	return w, nil
}

// deleteWorkloadFully removes a workload end-to-end for worker
// paths (billing, where the user-facing DeleteWorkload's state
// checks do not apply): driver delete, backup + snapshot cleanup,
// then the row. Callers audit the reason.
func (s *Service) deleteWorkloadFully(w *Workload) error {
	if w.ProviderID != "" {
		if err := s.provFor(w).Delete(w.ProviderID); err != nil {
			return err
		}
		if bks, err := s.backupsForWorkload(w.ID); err == nil {
			if bd, ok := s.provFor(w).(BackupDriver); ok {
				for _, b := range bks {
					_ = bd.DeleteBackup(w.ProviderID, b.ArchiveRef)
				}
			}
		}
	}
	_, _ = s.store.exec(`DELETE FROM backups WHERE workload_id=?`, w.ID)
	s.deleteSnapshotsForWorkload(w)
	_, err := s.store.exec(`DELETE FROM workloads WHERE id=?`, w.ID)
	return err
}

// PaidBillingTick is the worker's monthly-settlement pass over paid
// workloads whose renewal moment has arrived (Plan v2 §10/§12):
//
//   - active: charge the monthly price from Funds (idempotency key
//     derived from the period, so a re-tick never double-charges).
//     Success advances the renewal one period. Insufficient Funds
//     moves the workload to past_due: stopped, with the plan's
//     3-day delete clock started.
//   - past_due: the charge is retried every pass — a top-up in the
//     meantime resumes billing for a fresh period from now. After
//     PaidPastDueGrace (3 days, COPIED) unpaid, the workload is
//     deleted.
//   - cancelled: the paid period has ended — stop + delete.
//
// Every transition is audit-logged; past-due and deletion also land
// on the user's standing record.
func (s *Service) PaidBillingTick() (PaidTickResult, error) {
	var res PaidTickResult
	now := s.clock.Now()
	rows, err := s.store.query(
		`SELECT id FROM workloads WHERE paid=1 AND billing_state IN ('active','past_due','cancelled') AND next_charge_at != '' AND next_charge_at<=?`,
		fmtT(now))
	if err != nil {
		return res, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return res, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return res, err
	}
	for _, id := range ids {
		if err := s.settlePaidWorkload(id, now, &res); err != nil {
			return res, err
		}
	}
	return res, nil
}

func (s *Service) settlePaidWorkload(id string, now time.Time, res *PaidTickResult) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	w, err := s.workloadByID(id)
	if err != nil {
		return nil // deleted between the scan and now — nothing to settle
	}
	if !w.Paid || w.NextChargeAt == nil || w.NextChargeAt.After(now) {
		return nil
	}
	switch w.BillingState {
	case "cancelled":
		if err := s.deleteWorkloadFully(w); err != nil {
			s.audit(w.AccountID, "system", "paid.cancel_delete_failed", w.Name+": "+err.Error())
			return nil
		}
		s.audit(w.AccountID, "system", "paid.period_ended",
			fmt.Sprintf("%s %s deleted: renewal was cancelled and the paid period ended", w.Kind, w.Name))
		res.CancelledEnded++
	case "active":
		key := fmt.Sprintf("paid-renew-%s-%s", w.ID, fmtT(*w.NextChargeAt))
		_, _, err := s.ledgerPostLocked(w.AccountID, "system", "funds", -w.PriceCents,
			fmt.Sprintf("paid workload %s (monthly renewal)", w.Name), key)
		if errors.Is(err, ErrInsufficientFunds) {
			if w.State == "running" && w.ProviderID != "" {
				_ = s.provFor(w).Stop(w.ProviderID)
			}
			if _, err := s.store.exec(
				`UPDATE workloads SET state='stopped', billing_state='past_due', past_due_since=?, updated_at=? WHERE id=?`,
				fmtT(now), fmtT(now), w.ID); err != nil {
				return err
			}
			_, _ = s.store.exec(
				`INSERT INTO standing_entries(account_id, kind, reason, created_at) VALUES(?,?,?,?)`,
				w.AccountID, "note",
				fmt.Sprintf("paid workload %s could not renew (insufficient Funds) — stopped; deleted in %d days unless Funds are topped up", w.Name, int(s.cfgI("paid.grace_days", PaidPastDueGraceDays))),
				fmtT(now))
			s.audit(w.AccountID, "system", "paid.past_due",
				fmt.Sprintf("%s %s: renewal of %d EUR cents failed (insufficient Funds) — stopped, %d-day delete clock started", w.Kind, w.Name, w.PriceCents, int(s.cfgI("paid.grace_days", PaidPastDueGraceDays))))
			res.PastDue++
			return nil
		}
		if err != nil {
			return err
		}
		next := w.NextChargeAt.Add(time.Duration(s.cfgI("paid.period_days", PaidPeriodDays)) * 24 * time.Hour)
		if _, err := s.store.exec(`UPDATE workloads SET next_charge_at=?, updated_at=? WHERE id=?`,
			fmtT(next), fmtT(now), w.ID); err != nil {
			return err
		}
		s.audit(w.AccountID, "system", "paid.renewed",
			fmt.Sprintf("%s %s renewed for %d EUR cents; next renewal %s", w.Kind, w.Name, w.PriceCents, fmtT(next)))
		res.Renewed++
	case "past_due":
		if w.PastDueSince != nil && !now.Before(w.PastDueSince.Add(time.Duration(s.cfgI("paid.grace_days", PaidPastDueGraceDays)) * 24 * time.Hour)) {
			if err := s.deleteWorkloadFully(w); err != nil {
				s.audit(w.AccountID, "system", "paid.delete_failed", w.Name+": "+err.Error())
				return nil
			}
			_, _ = s.store.exec(
				`INSERT INTO standing_entries(account_id, kind, reason, created_at) VALUES(?,?,?,?)`,
				w.AccountID, "note",
				fmt.Sprintf("paid workload %s deleted: Funds stayed insufficient for %d days after the failed renewal", w.Name, int(s.cfgI("paid.grace_days", PaidPastDueGraceDays))),
				fmtT(now))
			s.audit(w.AccountID, "system", "paid.deleted_unpaid",
				fmt.Sprintf("%s %s deleted after %s past due (Plan v2 §10: suspended, deleted 3 days later)", w.Kind, w.Name, time.Duration(s.cfgI("paid.grace_days", PaidPastDueGraceDays))*24*time.Hour))
			res.DeletedUnpaid++
			return nil
		}
		// Retry the charge: a top-up since the failure resumes
		// billing for a fresh period starting now.
		since := ""
		if w.PastDueSince != nil {
			since = fmtT(*w.PastDueSince)
		}
		_, _, err := s.ledgerPostLocked(w.AccountID, "system", "funds", -w.PriceCents,
			fmt.Sprintf("paid workload %s (renewal resumed after top-up)", w.Name),
			"paid-resume-"+w.ID+"-"+since)
		if err != nil {
			if errors.Is(err, ErrInsufficientFunds) {
				return nil // still unpaid; the grace clock keeps running
			}
			return err
		}
		next := now.Add(time.Duration(s.cfgI("paid.period_days", PaidPeriodDays)) * 24 * time.Hour)
		if _, err := s.store.exec(
			`UPDATE workloads SET billing_state='active', past_due_since='', next_charge_at=?, updated_at=? WHERE id=?`,
			fmtT(next), fmtT(now), w.ID); err != nil {
			return err
		}
		s.audit(w.AccountID, "system", "paid.resumed",
			fmt.Sprintf("%s %s: renewal charged after top-up (%d EUR cents); billing active, next renewal %s. The workload stays stopped until started.", w.Kind, w.Name, w.PriceCents, fmtT(next)))
		res.Resumed++
	}
	return nil
}

// ---------- paid VPS snapshots (Plan v2 §4 add-on) ----------

// SnapshotDriver is the optional driver capability for VPS
// snapshots. Proxmox implements it with the node's native snapshot
// endpoints; the mock records fake snapshots. Game/app workloads do
// not use it — they have backups (Phase 5).
type SnapshotDriver interface {
	CreateSnapshot(providerID, name string) (ref string, err error)
	RestoreSnapshot(providerID, ref string) error
	DeleteSnapshot(providerID, ref string) error
}

const snapshotCols = `id, account_id, workload_id, name, provider_ref, price_cents, next_charge_at, created_at`

func scanSnapshot(r scanner) (*Snapshot, error) {
	var sn Snapshot
	var ca, nca string
	if err := r.Scan(&sn.ID, &sn.AccountID, &sn.WorkloadID, &sn.Name, &sn.ProviderRef, &sn.PriceCents, &nca, &ca); err != nil {
		return nil, err
	}
	sn.CreatedAt = parseT(ca)
	if nca != "" {
		t := parseT(nca)
		sn.NextChargeAt = &t
	}
	return &sn, nil
}

func (s *Service) snapshotsForWorkload(workloadID string) ([]Snapshot, error) {
	rows, err := s.store.query(
		`SELECT `+snapshotCols+` FROM snapshots WHERE workload_id=? ORDER BY created_at`, workloadID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Snapshot
	for rows.Next() {
		sn, err := scanSnapshot(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *sn)
	}
	return out, rows.Err()
}

func (s *Service) snapshotRowByID(id string) (*Snapshot, error) {
	row := s.store.queryRow(`SELECT `+snapshotCols+` FROM snapshots WHERE id=?`, id)
	sn, err := scanSnapshot(row)
	if err != nil {
		return nil, ErrNotFound
	}
	return sn, nil
}

// deleteSnapshotsForWorkload removes a workload's snapshot rows and
// their driver-side snapshots (best effort on the driver side: the
// workload itself is going away).
func (s *Service) deleteSnapshotsForWorkload(w *Workload) {
	snaps, err := s.snapshotsForWorkload(w.ID)
	if err != nil {
		return
	}
	if sd, ok := s.provFor(w).(SnapshotDriver); ok && w.ProviderID != "" {
		for _, sn := range snaps {
			_ = sd.DeleteSnapshot(w.ProviderID, sn.ProviderRef)
		}
	}
	_, _ = s.store.exec(`DELETE FROM snapshots WHERE workload_id=?`, w.ID)
}

// snapshotTarget resolves a container/VM workload + its snapshot
// driver, with the plan's plain language for the wrong kind.
func (s *Service) snapshotTarget(a *Account, workloadID string) (*Workload, SnapshotDriver, error) {
	w, err := s.GetWorkload(a.ID, workloadID)
	if err != nil {
		return nil, nil, err
	}
	if w.Kind == "game" {
		return nil, nil, fmt.Errorf("%w: game/app workloads use backups (free, Phase 5) — snapshots are the paid add-on for containers/VMs (Plan v2 §4)", ErrValidation)
	}
	sd, ok := s.provFor(w).(SnapshotDriver)
	if !ok {
		return nil, nil, fmt.Errorf("%w: the %s driver does not support snapshots", ErrValidation, w.Driver)
	}
	return w, sd, nil
}

// ListSnapshots returns a container/VM workload's paid snapshots.
func (s *Service) ListSnapshots(a *Account, workloadID string) ([]Snapshot, error) {
	if _, _, err := s.snapshotTarget(a, workloadID); err != nil {
		return nil, err
	}
	snaps, err := s.snapshotsForWorkload(workloadID)
	if err != nil {
		return nil, err
	}
	if snaps == nil {
		snaps = []Snapshot{}
	}
	return snaps, nil
}

// CreateSnapshot takes a snapshot of a container/VM workload and
// charges the first month from Funds, atomically from the user's
// point of view: insufficient Funds creates nothing; a driver
// failure refunds the charge with a compensating ledger entry.
// Replaying the idempotency key returns the original snapshot
// without a second charge or a second node snapshot.
func (s *Service) CreateSnapshot(a *Account, workloadID, name, idemKey string) (*Snapshot, bool, error) {
	if len(name) < 1 || len(name) > 64 {
		return nil, false, fmt.Errorf("%w: snapshot name must be 1-64 chars", ErrValidation)
	}
	if idemKey == "" || len(idemKey) > 128 {
		return nil, false, fmt.Errorf("%w: idempotency_key required (max 128)", ErrValidation)
	}
	w, sd, err := s.snapshotTarget(a, workloadID)
	if err != nil {
		return nil, false, err
	}
	if w.State == "suspended" {
		return nil, false, ErrSuspended
	}
	if w.ProviderID == "" {
		return nil, false, fmt.Errorf("%w: workload is queued and not provisioned yet — snapshots start once it exists on a node", ErrValidation)
	}
	snapID := claimRowID("snap", a.ID, idemKey)
	if existing, err := s.snapshotRowByID(snapID); err == nil && existing != nil && existing.WorkloadID == workloadID {
		return existing, true, nil
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if existing, err := s.snapshotRowByID(snapID); err == nil && existing != nil && existing.WorkloadID == workloadID {
		return existing, true, nil
	}
	price := s.SnapshotPriceCents
	if _, _, err := s.ledgerPostLocked(a.ID, a.ID, "funds", -price,
		fmt.Sprintf("vps snapshot %q of %s (first month)", name, w.Name), "snap-first-"+snapID); err != nil {
		return nil, false, err // insufficient Funds -> no snapshot, no charge
	}
	ref, err := sd.CreateSnapshot(w.ProviderID, "scp-"+snapID[:12])
	if err != nil {
		_, _, _ = s.ledgerPostLocked(a.ID, a.ID, "funds", price,
			fmt.Sprintf("vps snapshot %q of %s (create failed — refunded)", name, w.Name), "snap-first-refund-"+snapID)
		s.audit(a.ID, a.ID, "snapshot.create_failed", w.Name+": "+err.Error())
		return nil, false, err
	}
	now := s.clock.Now()
	next := now.Add(time.Duration(s.cfgI("snapshot.period_days", SnapshotPeriodDays)) * 24 * time.Hour)
	sn := &Snapshot{ID: snapID, AccountID: a.ID, WorkloadID: w.ID, Name: name, ProviderRef: ref,
		PriceCents: price, NextChargeAt: &next, CreatedAt: now}
	if _, err := s.store.exec(
		`INSERT INTO snapshots(id, account_id, workload_id, name, provider_ref, price_cents, next_charge_at, created_at) VALUES(?,?,?,?,?,?,?,?)`,
		sn.ID, sn.AccountID, sn.WorkloadID, sn.Name, sn.ProviderRef, sn.PriceCents, fmtT(next), fmtT(now)); err != nil {
		_ = sd.DeleteSnapshot(w.ProviderID, ref)
		_, _, _ = s.ledgerPostLocked(a.ID, a.ID, "funds", price,
			fmt.Sprintf("vps snapshot %q of %s (create failed — refunded)", name, w.Name), "snap-first-refund-"+snapID)
		return nil, false, err
	}
	s.audit(a.ID, a.ID, "snapshot.create",
		fmt.Sprintf("%s snapshot %q (%d EUR cents/month, renews %s)", w.Name, name, price, fmtT(next)))
	return sn, false, nil
}

func (s *Service) snapshotByID(a *Account, workloadID, snapID string) (*Workload, *Snapshot, error) {
	w, _, err := s.snapshotTarget(a, workloadID)
	if err != nil {
		return nil, nil, err
	}
	snaps, err := s.snapshotsForWorkload(workloadID)
	if err != nil {
		return nil, nil, err
	}
	for i := range snaps {
		if snaps[i].ID == snapID {
			return w, &snaps[i], nil
		}
	}
	return nil, nil, ErrNotFound
}

// RestoreSnapshot rolls a container/VM workload back to a snapshot.
// A running workload is stopped first (Proxmox rollback requires a
// stopped guest) and STAYS stopped afterwards — restoring data under
// a running guest is never safe; the user starts it when ready.
func (s *Service) RestoreSnapshot(a *Account, workloadID, snapID string) (*Snapshot, error) {
	w, sn, err := s.snapshotByID(a, workloadID, snapID)
	if err != nil {
		return nil, err
	}
	if w.State == "suspended" {
		return nil, ErrSuspended
	}
	sd, _ := s.provFor(w).(SnapshotDriver)
	prov := s.provFor(w)
	if w.State == "running" {
		if err := prov.Stop(w.ProviderID); err != nil {
			return nil, err
		}
		if _, err := s.setWorkloadState(a, w, "stopped", "workload.stop"); err != nil {
			return nil, err
		}
	}
	if err := sd.RestoreSnapshot(w.ProviderID, sn.ProviderRef); err != nil {
		s.audit(a.ID, a.ID, "snapshot.restore_failed", w.Name+": "+err.Error())
		return nil, err
	}
	s.audit(a.ID, a.ID, "snapshot.restore",
		fmt.Sprintf("%s rolled back to snapshot %q (left stopped)", w.Name, sn.Name))
	return sn, nil
}

// DeleteSnapshot removes a snapshot from the node and stops its
// billing immediately (no refund of the current month — documented
// in the panel copy).
func (s *Service) DeleteSnapshot(a *Account, workloadID, snapID string) error {
	w, sn, err := s.snapshotByID(a, workloadID, snapID)
	if err != nil {
		return err
	}
	if sd, ok := s.provFor(w).(SnapshotDriver); ok && w.ProviderID != "" {
		if err := sd.DeleteSnapshot(w.ProviderID, sn.ProviderRef); err != nil {
			return err
		}
	}
	if _, err := s.store.exec(`DELETE FROM snapshots WHERE id=?`, sn.ID); err != nil {
		return err
	}
	s.audit(a.ID, a.ID, "snapshot.delete", fmt.Sprintf("%s snapshot %q deleted; billing stopped", w.Name, sn.Name))
	return nil
}

// SnapshotTickResult counts what one snapshot-billing pass did.
type SnapshotTickResult struct {
	Renewed       int
	DeletedUnpaid int
}

// SnapshotBillingTick renews paid snapshots monthly from Funds.
// DOCUMENTED RULE for a failed renewal (the plan prices snapshots
// but names no grace for them): the snapshot is deleted on the
// node and its billing stops — an add-on the user can re-create in
// one click is not held hostage, and the platform never keeps
// charging for storage it stopped keeping. The deletion is
// audit-logged and standing-noted BEFORE it happens in the same
// pass, so the record survives the snapshot.
func (s *Service) SnapshotBillingTick() (SnapshotTickResult, error) {
	var res SnapshotTickResult
	now := s.clock.Now()
	rows, err := s.store.query(
		`SELECT id FROM snapshots WHERE next_charge_at != '' AND next_charge_at<=?`, fmtT(now))
	if err != nil {
		return res, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return res, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return res, err
	}
	for _, id := range ids {
		if err := s.settleSnapshot(id, now, &res); err != nil {
			return res, err
		}
	}
	return res, nil
}

func (s *Service) settleSnapshot(id string, now time.Time, res *SnapshotTickResult) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	sn, err := s.snapshotRowByID(id)
	if err != nil {
		return nil // deleted between the scan and now
	}
	if sn.NextChargeAt == nil || sn.NextChargeAt.After(now) {
		return nil
	}
	key := fmt.Sprintf("snap-renew-%s-%s", sn.ID, fmtT(*sn.NextChargeAt))
	_, _, err = s.ledgerPostLocked(sn.AccountID, "system", "funds", -sn.PriceCents,
		fmt.Sprintf("vps snapshot %q (monthly renewal)", sn.Name), key)
	if errors.Is(err, ErrInsufficientFunds) {
		w, werr := s.workloadByID(sn.WorkloadID)
		if werr == nil {
			if sd, ok := s.provFor(w).(SnapshotDriver); ok && w.ProviderID != "" {
				_ = sd.DeleteSnapshot(w.ProviderID, sn.ProviderRef)
			}
		}
		_, _ = s.store.exec(`DELETE FROM snapshots WHERE id=?`, sn.ID)
		_, _ = s.store.exec(
			`INSERT INTO standing_entries(account_id, kind, reason, created_at) VALUES(?,?,?,?)`,
			sn.AccountID, "note",
			fmt.Sprintf("paid snapshot %q was deleted: the monthly renewal could not be charged (insufficient Funds)", sn.Name),
			fmtT(now))
		s.audit(sn.AccountID, "system", "snapshot.deleted_unpaid",
			fmt.Sprintf("snapshot %q: renewal of %d EUR cents failed (insufficient Funds) — snapshot deleted, billing stopped", sn.Name, sn.PriceCents))
		res.DeletedUnpaid++
		return nil
	}
	if err != nil {
		return err
	}
	next := sn.NextChargeAt.Add(time.Duration(s.cfgI("snapshot.period_days", SnapshotPeriodDays)) * 24 * time.Hour)
	if _, err := s.store.exec(`UPDATE snapshots SET next_charge_at=? WHERE id=?`, fmtT(next), sn.ID); err != nil {
		return err
	}
	s.audit(sn.AccountID, "system", "snapshot.renewed",
		fmt.Sprintf("snapshot %q renewed for %d EUR cents; next renewal %s", sn.Name, sn.PriceCents, fmtT(next)))
	res.Renewed++
	return nil
}
