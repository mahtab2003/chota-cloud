package scp

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

// Phase 7 tests: Funds top-up (exactly-once webhook crediting,
// refunds), paid dedicated workloads (pricing, atomic create,
// monthly renewal, past-due suspend/delete, cancel), paid VPS
// snapshots (mock + fake Proxmox), and the paid exemptions. The
// payment provider is the FAKE provider throughout — no real money
// moves anywhere in this file.

// topupPaid runs a full top-up through the signed webhook and
// returns the completed payment.
func topupPaid(t *testing.T, s *Service, a *Account, amountCents int64, paymentID string) *Payment {
	t.Helper()
	p, err := s.StartFundsTopup(a, amountCents)
	if err != nil {
		t.Fatalf("start topup: %v", err)
	}
	payload := fmt.Sprintf(`{"payment_id":%q,"status":"paid"}`, paymentID)
	fake := FakePaymentProvider{}
	done, _, err := s.CompleteFundsTopup(p.ProviderRef, []byte(payload), fake.Sign(p.ProviderRef, []byte(payload)))
	if err != nil {
		t.Fatalf("complete topup: %v", err)
	}
	if done.State != "paid" {
		t.Fatalf("payment state = %q, want paid", done.State)
	}
	return done
}

func webhook(t *testing.T, s *Service, ref, paymentID, status string) (*Payment, bool, error) {
	t.Helper()
	payload := fmt.Sprintf(`{"payment_id":%q,"status":%q}`, paymentID, status)
	fake := FakePaymentProvider{}
	return s.CompleteFundsTopup(ref, []byte(payload), fake.Sign(ref, []byte(payload)))
}

// ---------- pricing (Plan v2 §12 rail 3, COPIED figures) ----------

func TestPaidPriceMathAgainstPlanFigures(t *testing.T) {
	cases := []struct {
		cpu, ram, disk int
		want           int64
	}{
		{100, 1024, 10240, 200},   // 1 thread + 1 GB = EUR 2 — the plan's "from EUR 2/month"
		{50, 512, 5120, 200},      // sub-unit sizes round up to 1 thread / 1 GB, floor EUR 2
		{200, 2048, 10240, 400},   // 2 threads + 2 GB
		{150, 1536, 10240, 400},   // ceil: 2 threads, 2 GB
		{300, 3072, 102400, 600},  // 3 + 3, storage at the included 100 GB ceiling
		{1000, 10240, 102400, 2000},
	}
	for _, c := range cases {
		got, err := PaidMonthlyPriceCents(c.cpu, c.ram, c.disk)
		if err != nil {
			t.Fatalf("price(%d,%d,%d): %v", c.cpu, c.ram, c.disk, err)
		}
		if got != c.want {
			t.Fatalf("price(%d,%d,%d) = %d, want %d (Plan v2 §12: EUR 1/thread + EUR 1/GB, min EUR 2)", c.cpu, c.ram, c.disk, got, c.want)
		}
	}
	if _, err := PaidMonthlyPriceCents(100, 1024, PaidStorageIncludedMB+1); !errors.Is(err, ErrValidation) {
		t.Fatalf("disk above the included 100 GB: err = %v, want ErrValidation", err)
	}
}

// ---------- Funds top-up ----------

func TestFundsTopupCreditsExactlyOnce(t *testing.T) {
	s, _ := newSvc(t)
	a := mustAccount(t, s, "topup1")
	p, err := s.StartFundsTopup(a, 500)
	if err != nil {
		t.Fatal(err)
	}
	if p.State != "pending" || p.AmountCents != 500 {
		t.Fatalf("payment = %+v, want pending 500", p)
	}
	done, replay, err := webhook(t, s, p.ProviderRef, "pay_t1", "paid")
	if err != nil {
		t.Fatal(err)
	}
	if replay || done.State != "paid" || done.ProviderPaymentID != "pay_t1" {
		t.Fatalf("completed = %+v replay=%v", done, replay)
	}
	if b := balance(t, s, a, "funds"); b != 500 {
		t.Fatalf("funds = %d, want 500", b)
	}
	// Webhook retries (providers retry) must never double-credit.
	for i := 0; i < 3; i++ {
		again, replay, err := webhook(t, s, p.ProviderRef, "pay_t1", "paid")
		if err != nil {
			t.Fatal(err)
		}
		if !replay || again.State != "paid" {
			t.Fatalf("retry %d: replay=%v state=%q, want replay of the paid payment", i, replay, again.State)
		}
	}
	if b := balance(t, s, a, "funds"); b != 500 {
		t.Fatalf("funds after webhook retries = %d, want exactly 500 (exactly-once)", b)
	}
}

func TestFundsTopupBadSignatureRejected(t *testing.T) {
	s, _ := newSvc(t)
	a := mustAccount(t, s, "topup2")
	p, _ := s.StartFundsTopup(a, 100)
	payload := []byte(`{"payment_id":"pay_forged","status":"paid"}`)
	if _, _, err := s.CompleteFundsTopup(p.ProviderRef, payload, "deadbeef"); !errors.Is(err, ErrClaimToken) {
		t.Fatalf("forged signature err = %v, want ErrClaimToken", err)
	}
	if b := balance(t, s, a, "funds"); b != 0 {
		t.Fatalf("funds = %d after forged webhook, want 0", b)
	}
	got, _ := s.paymentByRef(p.ProviderRef)
	if got.State != "pending" {
		t.Fatalf("payment state = %q after forged webhook, want pending", got.State)
	}
}

func TestFundsTopupFailedAndCancelledCreditNothing(t *testing.T) {
	s, _ := newSvc(t)
	a := mustAccount(t, s, "topup3")
	p1, _ := s.StartFundsTopup(a, 1000)
	done, _, err := webhook(t, s, p1.ProviderRef, "pay_f1", "failed")
	if err != nil || done.State != "failed" {
		t.Fatalf("failed outcome = %+v, %v", done, err)
	}
	p2, _ := s.StartFundsTopup(a, 100)
	done, _, err = webhook(t, s, p2.ProviderRef, "pay_c1", "cancelled")
	if err != nil || done.State != "cancelled" {
		t.Fatalf("cancelled outcome = %+v, %v", done, err)
	}
	if b := balance(t, s, a, "funds"); b != 0 {
		t.Fatalf("funds = %d, want 0 — failed/cancelled credit nothing", b)
	}
	// A terminal checkout cannot be resurrected by a later "paid".
	again, _, err := webhook(t, s, p1.ProviderRef, "pay_f1", "paid")
	if err != nil {
		t.Fatal(err)
	}
	if again.State != "failed" {
		t.Fatalf("state = %q after paid-on-failed, want failed (terminal)", again.State)
	}
	if b := balance(t, s, a, "funds"); b != 0 {
		t.Fatalf("funds = %d after paid-on-failed, want 0", b)
	}
}

func TestFundsTopupSecondPaymentIDRejected(t *testing.T) {
	s, _ := newSvc(t)
	a := mustAccount(t, s, "topup4")
	p := topupPaid(t, s, a, 500, "pay_first")
	if _, _, err := webhook(t, s, p.ProviderRef, "pay_second", "paid"); !errors.Is(err, ErrValidation) {
		t.Fatalf("second payment id err = %v, want ErrValidation (one checkout = one payment)", err)
	}
	if b := balance(t, s, a, "funds"); b != 500 {
		t.Fatalf("funds = %d, want 500", b)
	}
}

func TestFundsTopupPackValidation(t *testing.T) {
	s, _ := newSvc(t)
	a := mustAccount(t, s, "topup5")
	for _, amt := range []int64{0, 200, 300, 999, -100} {
		if _, err := s.StartFundsTopup(a, amt); !errors.Is(err, ErrValidation) {
			t.Fatalf("amount %d: err = %v, want ErrValidation (packs are EUR 1/5/10)", amt, err)
		}
	}
	for _, amt := range FundsTopupPacksEURCents {
		if _, err := s.StartFundsTopup(a, amt); err != nil {
			t.Fatalf("pack %d: %v", amt, err)
		}
	}
}

func TestFundsTopupConcurrentWebhooksCreditOnce(t *testing.T) {
	s, _ := newSvc(t)
	a := mustAccount(t, s, "topup6")
	p, _ := s.StartFundsTopup(a, 500)
	payload := []byte(`{"payment_id":"pay_race","status":"paid"}`)
	fake := FakePaymentProvider{}
	sig := fake.Sign(p.ProviderRef, payload)
	var wg sync.WaitGroup
	errs := make([]error, 16)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, _, errs[i] = s.CompleteFundsTopup(p.ProviderRef, payload, sig)
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("goroutine %d: %v", i, err)
		}
	}
	if b := balance(t, s, a, "funds"); b != 500 {
		t.Fatalf("funds = %d after 16 concurrent identical webhooks, want exactly 500", b)
	}
}

// ---------- refunds ----------

func TestRefundTopupReverses(t *testing.T) {
	s, _ := newSvc(t)
	admin := mustAccount(t, s, "refundadmin")
	a := mustAccount(t, s, "refund1")
	p := topupPaid(t, s, a, 1000, "pay_r1")
	out, err := s.RefundFundsTopup(admin.ID, p.ProviderRef)
	if err != nil {
		t.Fatal(err)
	}
	if out.State != "refunded" || out.RefundedAt == nil {
		t.Fatalf("payment = %+v, want refunded with a timestamp", out)
	}
	if b := balance(t, s, a, "funds"); b != 0 {
		t.Fatalf("funds = %d after refund, want 0", b)
	}
	// Append-only: BOTH the credit and the reversal are in history.
	entries, _ := s.LedgerEntries(a.ID, 50)
	var credit, reversal bool
	for _, e := range entries {
		if e.IdempotencyKey == "funds-topup-pay_r1" && e.Amount == 1000 {
			credit = true
		}
		if e.IdempotencyKey == "funds-topup-refund-pay_r1" && e.Amount == -1000 {
			reversal = true
		}
	}
	if !credit || !reversal {
		t.Fatalf("ledger must show credit AND compensating reversal (credit=%v reversal=%v)", credit, reversal)
	}
	// Refunding again is an idempotent no-op.
	out, err = s.RefundFundsTopup(admin.ID, p.ProviderRef)
	if err != nil || out.State != "refunded" {
		t.Fatalf("second refund = %+v, %v", out, err)
	}
	if b := balance(t, s, a, "funds"); b != 0 {
		t.Fatalf("funds = %d after second refund, want 0", b)
	}
}

func TestRefundBlockedWhenFundsSpent(t *testing.T) {
	s, _ := newSvc(t)
	admin := mustAccount(t, s, "refundadmin2")
	a := mustAccount(t, s, "refund2")
	p := topupPaid(t, s, a, 500, "pay_r2")
	// Spend 400 of the 500 on a paid workload: balance 100 < 500.
	if _, err := s.CreateWorkloadOpts(a, CreateOpts{Name: "paid-ct", Kind: "container", CPUPercent: 200, RAMMB: 2048, DiskMB: 10240, Paid: true}); err != nil {
		t.Fatal(err)
	}
	if b := balance(t, s, a, "funds"); b != 100 {
		t.Fatalf("funds = %d, want 100 after the 400-cent paid create", b)
	}
	out, err := s.RefundFundsTopup(admin.ID, p.ProviderRef)
	if !errors.Is(err, ErrRefundBlocked) {
		t.Fatalf("refund err = %v, want ErrRefundBlocked (documented rule)", err)
	}
	if out == nil || out.State != "paid" || !strings.Contains(out.RefundBlockedReason, "already spent") {
		t.Fatalf("blocked payment = %+v, want state paid + recorded block reason", out)
	}
	if b := balance(t, s, a, "funds"); b != 100 {
		t.Fatalf("funds = %d after blocked refund, want 100 (nothing moved)", b)
	}
	// The block is visible on the user's standing record too.
	standing, _ := s.StandingFor(a.ID, 10)
	found := false
	for _, e := range standing {
		if strings.Contains(e.Reason, "refund") && strings.Contains(e.Reason, "blocked") {
			found = true
		}
	}
	if !found {
		t.Fatal("blocked refund must be standing-visible")
	}
	// Top the balance back up and the refund unblocks.
	topupPaid(t, s, a, 500, "pay_r3")
	out, err = s.RefundFundsTopup(admin.ID, p.ProviderRef)
	if err != nil || out.State != "refunded" || out.RefundBlockedReason != "" {
		t.Fatalf("unblocked refund = %+v, %v", out, err)
	}
	if b := balance(t, s, a, "funds"); b != 100 {
		t.Fatalf("funds = %d after refund, want 100 (600 - 500)", b)
	}
}

// ---------- paid dedicated workloads ----------

func TestPaidCreateAtomicity(t *testing.T) {
	s, _, prov := newTestService(t)
	a := mustAccount(t, s, "paid1")
	// Insufficient Funds: nothing charged, nothing created.
	if _, err := s.CreateWorkloadOpts(a, CreateOpts{Name: "nope", Kind: "container", CPUPercent: 100, RAMMB: 1024, DiskMB: 10240, Paid: true}); !errors.Is(err, ErrInsufficientFunds) {
		t.Fatalf("err = %v, want ErrInsufficientFunds", err)
	}
	if ws, _ := s.ListWorkloads(a.ID); len(ws) != 0 {
		t.Fatalf("workloads = %d after rejected paid create, want 0", len(ws))
	}
	if len(prov.Calls()) != 0 {
		t.Fatalf("driver calls = %v after rejected paid create, want none", prov.Calls())
	}
	// Funded: charge + create land together.
	grant(t, s, a, "funds", 1000, "seed-funds")
	w, err := s.CreateWorkloadOpts(a, CreateOpts{Name: "dedicated", Kind: "container", CPUPercent: 100, RAMMB: 1024, DiskMB: 10240, Paid: true})
	if err != nil {
		t.Fatal(err)
	}
	if !w.Paid || w.PriceCents != 200 || w.BillingState != "active" || w.NextChargeAt == nil {
		t.Fatalf("workload = paid:%v price:%d billing:%q next:%v, want true/200/active/set", w.Paid, w.PriceCents, w.BillingState, w.NextChargeAt)
	}
	if got := w.NextChargeAt.Sub(w.CreatedAt); got != PaidPeriodDays*24*time.Hour {
		t.Fatalf("first renewal in %s, want %d days", got, PaidPeriodDays)
	}
	if b := balance(t, s, a, "funds"); b != 800 {
		t.Fatalf("funds = %d, want 800 (1000 - 200 first month)", b)
	}
}

func TestPaidCreateDriverFailureRefundsCharge(t *testing.T) {
	s, _, prov := newTestService(t)
	a := mustAccount(t, s, "paid2")
	grant(t, s, a, "funds", 1000, "seed-funds")
	prov.FailNext = true
	if _, err := s.CreateWorkloadOpts(a, CreateOpts{Name: "boom", Kind: "container", CPUPercent: 100, RAMMB: 1024, DiskMB: 10240, Paid: true}); err == nil {
		t.Fatal("create should fail with the injected driver failure")
	}
	if b := balance(t, s, a, "funds"); b != 1000 {
		t.Fatalf("funds = %d after failed paid create, want 1000 (charge refunded)", b)
	}
	if ws, _ := s.ListWorkloads(a.ID); len(ws) != 0 {
		t.Fatalf("workloads = %d, want 0", len(ws))
	}
	entries, _ := s.LedgerEntries(a.ID, 50)
	var charge, refund bool
	for _, e := range entries {
		if strings.HasPrefix(e.IdempotencyKey, "paid-first-") && e.Amount == -200 {
			charge = true
		}
		if strings.HasPrefix(e.IdempotencyKey, "paid-first-refund-") && e.Amount == 200 {
			refund = true
		}
	}
	if !charge || !refund {
		t.Fatalf("ledger must show the charge AND its compensating refund (charge=%v refund=%v)", charge, refund)
	}
}

func TestPaidCreateConcurrentRaceForFunds(t *testing.T) {
	s, _ := newSvc(t)
	a := mustAccount(t, s, "paid3")
	grant(t, s, a, "funds", 200, "seed-funds") // exactly one workload's worth
	var wg sync.WaitGroup
	ok := make([]bool, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := s.CreateWorkloadOpts(a, CreateOpts{Name: fmt.Sprintf("race-%d", i), Kind: "container", CPUPercent: 100, RAMMB: 1024, DiskMB: 10240, Paid: true})
			ok[i] = err == nil
		}(i)
	}
	wg.Wait()
	wins := 0
	for _, o := range ok {
		if o {
			wins++
		}
	}
	if wins != 1 {
		t.Fatalf("concurrent paid creates won %d times, want exactly 1 (funds cover one)", wins)
	}
	if b := balance(t, s, a, "funds"); b != 0 {
		t.Fatalf("funds = %d, want 0 — never negative, never double-spent", b)
	}
	if ws, _ := s.ListWorkloads(a.ID); len(ws) != 1 {
		t.Fatalf("workloads = %d, want 1", len(ws))
	}
}

func TestPaidRenewalChargesMonthly(t *testing.T) {
	s, fc := newSvc(t)
	a := mustAccount(t, s, "paid4")
	grant(t, s, a, "funds", 1000, "seed-funds")
	w, err := s.CreateWorkloadOpts(a, CreateOpts{Name: "ded", Kind: "vm", CPUPercent: 100, RAMMB: 1024, DiskMB: 10240, Paid: true})
	if err != nil {
		t.Fatal(err)
	}
	fc.Advance(29 * 24 * time.Hour)
	res, err := s.PaidBillingTick()
	if err != nil || res.Renewed != 0 {
		t.Fatalf("tick at 29d = %+v, %v — nothing due yet", res, err)
	}
	fc.Advance(24 * time.Hour) // day 30: first renewal
	res, err = s.PaidBillingTick()
	if err != nil || res.Renewed != 1 {
		t.Fatalf("tick at 30d = %+v, %v, want Renewed=1", res, err)
	}
	if b := balance(t, s, a, "funds"); b != 600 {
		t.Fatalf("funds = %d, want 600 (1000 - 200 create - 200 renewal)", b)
	}
	fresh, _ := s.GetWorkload(a.ID, w.ID)
	if fresh.BillingState != "active" || fresh.NextChargeAt == nil {
		t.Fatalf("after renewal: billing=%q next=%v", fresh.BillingState, fresh.NextChargeAt)
	}
	// A second tick at the same moment must not double-charge.
	res, _ = s.PaidBillingTick()
	if res.Renewed != 0 {
		t.Fatalf("immediate re-tick renewed again: %+v", res)
	}
	if b := balance(t, s, a, "funds"); b != 600 {
		t.Fatalf("funds = %d after re-tick, want 600", b)
	}
}

func TestPaidPastDueSuspendThenDeleteAfter3Days(t *testing.T) {
	s, fc := newSvc(t)
	a := mustAccount(t, s, "paid5")
	grant(t, s, a, "funds", 200, "seed-funds") // exactly the first month
	w, err := s.CreateWorkloadOpts(a, CreateOpts{Name: "ded", Kind: "container", CPUPercent: 100, RAMMB: 1024, DiskMB: 10240, Paid: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartWorkload(a, w.ID); err != nil {
		t.Fatal(err)
	}
	fc.Advance(PaidPeriodDays * 24 * time.Hour) // renewal day, balance 0
	res, err := s.PaidBillingTick()
	if err != nil || res.PastDue != 1 {
		t.Fatalf("tick = %+v, %v, want PastDue=1", res, err)
	}
	fresh, _ := s.GetWorkload(a.ID, w.ID)
	if fresh.BillingState != "past_due" || fresh.State != "stopped" || fresh.PastDueSince == nil {
		t.Fatalf("past-due workload = billing:%q state:%q since:%v, want past_due/stopped/set (Plan v2 §10: unpaid -> suspended)", fresh.BillingState, fresh.State, fresh.PastDueSince)
	}
	fc.Advance(2 * 24 * time.Hour) // 2 of the 3 grace days
	res, _ = s.PaidBillingTick()
	if res.DeletedUnpaid != 0 {
		t.Fatalf("deleted inside the grace window: %+v", res)
	}
	if _, err := s.GetWorkload(a.ID, w.ID); err != nil {
		t.Fatalf("workload should still exist at +2d: %v", err)
	}
	fc.Advance(24 * time.Hour) // day 3 after past-due
	res, _ = s.PaidBillingTick()
	if res.DeletedUnpaid != 1 {
		t.Fatalf("tick at +3d = %+v, want DeletedUnpaid=1 (Plan v2 §10: deleted 3 days later)", res)
	}
	if _, err := s.GetWorkload(a.ID, w.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("workload after delete: err = %v, want ErrNotFound", err)
	}
}

func TestPaidPastDueResumesAfterTopup(t *testing.T) {
	s, fc := newSvc(t)
	a := mustAccount(t, s, "paid6")
	grant(t, s, a, "funds", 200, "seed-funds")
	w, err := s.CreateWorkloadOpts(a, CreateOpts{Name: "ded", Kind: "container", CPUPercent: 100, RAMMB: 1024, DiskMB: 10240, Paid: true})
	if err != nil {
		t.Fatal(err)
	}
	fc.Advance(PaidPeriodDays * 24 * time.Hour)
	if res, _ := s.PaidBillingTick(); res.PastDue != 1 {
		t.Fatalf("want PastDue=1, got %+v", res)
	}
	topupPaid(t, s, a, 500, "pay_resume")
	fc.Advance(24 * time.Hour) // 1 day into the grace — retry succeeds
	res, err := s.PaidBillingTick()
	if err != nil || res.Resumed != 1 {
		t.Fatalf("tick = %+v, %v, want Resumed=1", res, err)
	}
	fresh, _ := s.GetWorkload(a.ID, w.ID)
	if fresh.BillingState != "active" || fresh.PastDueSince != nil {
		t.Fatalf("resumed workload = billing:%q since:%v, want active/cleared", fresh.BillingState, fresh.PastDueSince)
	}
	if b := balance(t, s, a, "funds"); b != 300 {
		t.Fatalf("funds = %d, want 300 (500 top-up - 200 resumed renewal)", b)
	}
}

func TestPaidCancelRunsToPeriodEndThenDeletes(t *testing.T) {
	s, fc := newSvc(t)
	a := mustAccount(t, s, "paid7")
	grant(t, s, a, "funds", 1000, "seed-funds")
	w, err := s.CreateWorkloadOpts(a, CreateOpts{Name: "ded", Kind: "container", CPUPercent: 100, RAMMB: 1024, DiskMB: 10240, Paid: true})
	if err != nil {
		t.Fatal(err)
	}
	cancelled, err := s.CancelPaidWorkload(a, w.ID)
	if err != nil || cancelled.BillingState != "cancelled" {
		t.Fatalf("cancel = %+v, %v", cancelled, err)
	}
	// Cancelling again is idempotent; cancelling a FREE workload errors.
	if _, err := s.CancelPaidWorkload(a, w.ID); err != nil {
		t.Fatalf("second cancel: %v", err)
	}
	free, _ := s.CreateWorkload(a, "freebie", "container", 25, 256, 1024)
	if _, err := s.CancelPaidWorkload(a, free.ID); !errors.Is(err, ErrValidation) {
		t.Fatalf("cancel free workload err = %v, want ErrValidation", err)
	}
	fc.Advance(29 * 24 * time.Hour)
	if res, _ := s.PaidBillingTick(); res.CancelledEnded != 0 {
		t.Fatal("cancelled workload ended before its paid period did")
	}
	if _, err := s.GetWorkload(a.ID, w.ID); err != nil {
		t.Fatalf("cancelled workload should run to period end: %v", err)
	}
	fc.Advance(24 * time.Hour) // period end
	res, _ := s.PaidBillingTick()
	if res.CancelledEnded != 1 {
		t.Fatalf("tick = %+v, want CancelledEnded=1", res)
	}
	if _, err := s.GetWorkload(a.ID, w.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after period end: err = %v, want ErrNotFound", err)
	}
	if b := balance(t, s, a, "funds"); b != 800 {
		t.Fatalf("funds = %d, want 800 — a cancelled workload is never charged again", b)
	}
}

func TestPaidWorkloadExemptions(t *testing.T) {
	s, fc, _ := newTestService(t)
	admin := mustAccount(t, s, "exadmin")
	a := mustAccount(t, s, "exempt1")
	grant(t, s, a, "funds", 1000, "seed-funds")
	paid, err := s.CreateWorkloadOpts(a, CreateOpts{Name: "paid-ct", Kind: "container", CPUPercent: 100, RAMMB: 1024, DiskMB: 10240, Paid: true})
	if err != nil {
		t.Fatal(err)
	}
	free, err := s.CreateWorkload(a, "free-ct", "container", 50, 512, 5120)
	if err != nil {
		t.Fatal(err)
	}
	// Pool: only the free workload reserves.
	pool, _ := s.PoolFor(a)
	if pool.UsedCPU != 50 || pool.UsedRAMMB != 512 || pool.UsedDiskMB != 5120 {
		t.Fatalf("pool used = %d/%d/%d, want the free workload only (50/512/5120) — paid reserves nothing", pool.UsedCPU, pool.UsedRAMMB, pool.UsedDiskMB)
	}
	// Runtime: only the free VPS workload burns.
	rt, _ := s.RuntimeStatus(a.ID)
	if rt.VPSWorkloads != 1 {
		t.Fatalf("runtime vps workloads = %d, want 1 (paid excluded)", rt.VPSWorkloads)
	}
	// Game workloads for the limbo check below (created BEFORE the
	// flag: an account-level suspension blocks NEW creates — what it
	// must not do is suspend the paid workloads that already exist).
	paidGame, err := s.CreateWorkloadOpts(a, CreateOpts{Name: "paid-game", Kind: "game", CPUPercent: 50, RAMMB: 512, DiskMB: 1024, Paid: true})
	if err != nil {
		t.Fatal(err)
	}
	freeGame, err := s.CreateWorkload(a, "free-game", "game", 25, 256, 1024)
	if err != nil {
		t.Fatal(err)
	}
	// Enforcement suspension: the free workload suspends, the paid
	// one does not (Plan v2: paid workloads are not suspended).
	if _, err := s.StartWorkload(a, paid.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FlagSuspicious(admin.ID, a.ID, "test flag"); err != nil {
		t.Fatal(err)
	}
	freshFree, _ := s.GetWorkload(a.ID, free.ID)
	freshPaid, _ := s.GetWorkload(a.ID, paid.ID)
	if freshFree.State != "suspended" {
		t.Fatalf("free workload state = %q, want suspended", freshFree.State)
	}
	if freshPaid.State != "running" {
		t.Fatalf("paid workload state = %q, want running — paid workloads are not suspended", freshPaid.State)
	}
	// Limbo: a paid game workload idles forever without parking.
	// (The suspension lifts on its own after 1h of fake time; the
	// 8-day advance below is far past it, and limbo only looks at
	// game workloads in running/stopped/parked/hibernated states.)
	fc.Advance(8 * 24 * time.Hour)
	// The 1-hour suspension expired long ago in fake time; lift it
	// (the restorer's job in production) so the free game workload
	// is back in a limbo-eligible state ('stopped').
	if _, err := s.CheckSuspension(a.ID); err != nil {
		t.Fatal(err)
	}
	counts, err := s.LimboTick()
	if err != nil {
		t.Fatal(err)
	}
	if counts["parked"] != 1 {
		t.Fatalf("limbo parked %d workloads, want exactly 1 (the free game)", counts["parked"])
	}
	gotPaid, _ := s.GetWorkload(a.ID, paidGame.ID)
	gotFree, _ := s.GetWorkload(a.ID, freeGame.ID)
	if gotPaid.State == "parked" || gotPaid.State == "hibernated" {
		t.Fatalf("paid game state = %q — limbo must not touch paid workloads", gotPaid.State)
	}
	if gotFree.State != "parked" {
		t.Fatalf("free game state = %q, want parked", gotFree.State)
	}
}

// ---------- paid VPS snapshots ----------

func TestSnapshotLifecycleOnMock(t *testing.T) {
	s, _, prov := newTestService(t)
	a := mustAccount(t, s, "snap1")
	grant(t, s, a, "funds", 1000, "seed-funds")
	w, err := s.CreateWorkload(a, "ct", "container", 50, 512, 5120)
	if err != nil {
		t.Fatal(err)
	}
	sn, replay, err := s.CreateSnapshot(a, w.ID, "pre-upgrade", "snap-key-1")
	if err != nil {
		t.Fatal(err)
	}
	if replay || sn.PriceCents != DefaultSnapshotPriceCents || sn.NextChargeAt == nil {
		t.Fatalf("snapshot = %+v replay=%v, want price %d with a renewal date", sn, replay, DefaultSnapshotPriceCents)
	}
	if b := balance(t, s, a, "funds"); b != 1000-DefaultSnapshotPriceCents {
		t.Fatalf("funds = %d, want %d after the first month's charge", b, 1000-DefaultSnapshotPriceCents)
	}
	if got := prov.SnapshotCount(w.ProviderID); got != 1 {
		t.Fatalf("mock holds %d snapshots, want 1", got)
	}
	// Replay: same snapshot, no second charge, no second node snapshot.
	again, replay, err := s.CreateSnapshot(a, w.ID, "pre-upgrade", "snap-key-1")
	if err != nil || !replay || again.ID != sn.ID {
		t.Fatalf("replay = %+v replay=%v err=%v", again, replay, err)
	}
	if b := balance(t, s, a, "funds"); b != 1000-DefaultSnapshotPriceCents {
		t.Fatalf("funds = %d after replay, want unchanged", b)
	}
	if got := prov.SnapshotCount(w.ProviderID); got != 1 {
		t.Fatalf("mock holds %d snapshots after replay, want 1", got)
	}
	list, err := s.ListSnapshots(a, w.ID)
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %v, %v", list, err)
	}
	if _, err := s.RestoreSnapshot(a, w.ID, sn.ID); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if err := s.DeleteSnapshot(a, w.ID, sn.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if got := prov.SnapshotCount(w.ProviderID); got != 0 {
		t.Fatalf("mock holds %d snapshots after delete, want 0", got)
	}
	if list, _ := s.ListSnapshots(a, w.ID); len(list) != 0 {
		t.Fatalf("list after delete = %d, want 0", len(list))
	}
	// Cross-account access is not found, not leaked.
	other := mustAccount(t, s, "snap-other")
	if _, err := s.ListSnapshots(other, w.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-account list err = %v, want ErrNotFound", err)
	}
}

func TestSnapshotInsufficientFundsCreatesNothing(t *testing.T) {
	s, _, prov := newTestService(t)
	a := mustAccount(t, s, "snap2")
	w, _ := s.CreateWorkload(a, "ct", "container", 50, 512, 5120)
	if _, _, err := s.CreateSnapshot(a, w.ID, "nope", "k1"); !errors.Is(err, ErrInsufficientFunds) {
		t.Fatalf("err = %v, want ErrInsufficientFunds", err)
	}
	if got := prov.SnapshotCount(w.ProviderID); got != 0 {
		t.Fatalf("mock holds %d snapshots, want 0", got)
	}
	if list, _ := s.ListSnapshots(a, w.ID); len(list) != 0 {
		t.Fatalf("snapshot rows = %d, want 0", len(list))
	}
}

func TestSnapshotRenewalAndUnpaidDeletion(t *testing.T) {
	s, fc, prov := newTestService(t)
	a := mustAccount(t, s, "snap3")
	grant(t, s, a, "funds", 100, "seed-funds") // two months of snapshot
	w, _ := s.CreateWorkload(a, "ct", "container", 50, 512, 5120)
	sn, _, err := s.CreateSnapshot(a, w.ID, "monthly", "k1")
	if err != nil {
		t.Fatal(err)
	}
	fc.Advance(SnapshotPeriodDays * 24 * time.Hour)
	res, err := s.SnapshotBillingTick()
	if err != nil || res.Renewed != 1 {
		t.Fatalf("tick = %+v, %v, want Renewed=1", res, err)
	}
	if b := balance(t, s, a, "funds"); b != 0 {
		t.Fatalf("funds = %d, want 0 after the renewal", b)
	}
	fresh, _ := s.snapshotRowByID(sn.ID)
	if fresh.NextChargeAt == nil || !fresh.NextChargeAt.After(fc.Now()) {
		t.Fatalf("next charge = %v, want advanced past now", fresh.NextChargeAt)
	}
	fc.Advance(SnapshotPeriodDays * 24 * time.Hour) // balance is 0 now
	res, _ = s.SnapshotBillingTick()
	if res.DeletedUnpaid != 1 {
		t.Fatalf("tick = %+v, want DeletedUnpaid=1 (documented rule: unpaid snapshot is deleted)", res)
	}
	if list, _ := s.ListSnapshots(a, w.ID); len(list) != 0 {
		t.Fatalf("snapshots after unpaid deletion = %d, want 0", len(list))
	}
	if got := prov.SnapshotCount(w.ProviderID); got != 0 {
		t.Fatalf("mock holds %d snapshots after unpaid deletion, want 0", got)
	}
}

func TestSnapshotOnGameWorkloadRejected(t *testing.T) {
	s, _ := newSvc(t)
	a := mustAccount(t, s, "snap4")
	grant(t, s, a, "funds", 1000, "seed-funds")
	g, _ := s.CreateWorkload(a, "game", "game", 50, 512, 5120)
	if _, _, err := s.CreateSnapshot(a, g.ID, "nope", "k1"); !errors.Is(err, ErrValidation) || !strings.Contains(err.Error(), "backups") {
		t.Fatalf("err = %v, want ErrValidation pointing at backups", err)
	}
}

func TestSnapshotAgainstFakeProxmox(t *testing.T) {
	s, _ := newSvc(t)
	f := newFakeProxmox(t)
	defer f.Close()
	admin := mustAccount(t, s, "snapadmin")
	onlineProxmoxNode(t, s, admin, f)
	a := mustAccount(t, s, "snap5")
	grant(t, s, a, "funds", 1000, "seed-funds")
	w, err := s.CreateWorkloadOpts(a, CreateOpts{Name: "pve-ct", Kind: "container", CPUPercent: 50, RAMMB: 512, DiskMB: 5120, DriverPref: "proxmox"})
	if err != nil {
		t.Fatal(err)
	}
	_, vmid, err := parsePVEProviderID(w.ProviderID)
	if err != nil {
		t.Fatal(err)
	}
	sn, _, err := s.CreateSnapshot(a, w.ID, "before-change", "k1")
	if err != nil {
		t.Fatalf("snapshot on fake proxmox: %v", err)
	}
	if names := f.SnapshotNames("lxc", vmid); len(names) != 1 || names[0] != sn.ProviderRef {
		t.Fatalf("fake node snapshots = %v, want [%s]", names, sn.ProviderRef)
	}
	// The driver's own list read-back agrees.
	p := tokenDriver(f)
	infos, err := p.ListSnapshots(w.ProviderID)
	if err != nil || len(infos) != 1 || infos[0].Name != sn.ProviderRef {
		t.Fatalf("driver list = %+v, %v", infos, err)
	}
	// Restore hits the node's rollback endpoint.
	if _, err := s.RestoreSnapshot(a, w.ID, sn.ID); err != nil {
		t.Fatalf("restore: %v", err)
	}
	found := false
	for _, r := range f.Requests() {
		if strings.Contains(r, "/snapshot/"+sn.ProviderRef+"/rollback") {
			found = true
		}
	}
	if !found {
		t.Fatalf("fake node never saw a rollback request; requests: %v", f.Requests())
	}
	if err := s.DeleteSnapshot(a, w.ID, sn.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if names := f.SnapshotNames("lxc", vmid); len(names) != 0 {
		t.Fatalf("fake node snapshots after delete = %v, want none", names)
	}
	// Node failure: the charge is refunded and nothing is kept.
	f.FailSnapshot = true
	before := balance(t, s, a, "funds")
	if _, _, err := s.CreateSnapshot(a, w.ID, "will-fail", "k2"); err == nil {
		t.Fatal("snapshot should fail when the node fails")
	}
	if b := balance(t, s, a, "funds"); b != before {
		t.Fatalf("funds = %d after failed snapshot, want %d (refunded)", b, before)
	}
	if list, _ := s.ListSnapshots(a, w.ID); len(list) != 0 {
		t.Fatalf("snapshot rows after failure = %d, want 0", len(list))
	}
}

// ---------- HTTP surface ----------

func TestPhase7HTTPSurface(t *testing.T) {
	c, svc, _ := newHTTPTest(t)
	tok := c.register("moneyuser")
	code0, out0 := c.do("POST", "/api/auth/login", "", map[string]string{"username": "admin", "password": "admin-dev-password"})
	if code0 != 200 {
		t.Fatalf("admin login = %d (%v)", code0, out0)
	}
	adminTok, _ := out0["token"].(string)

	// Money config serves the plan figures + the FAKE warning.
	code, body := c.do("GET", "/api/money", tok, nil)
	if code != 200 {
		t.Fatalf("GET /api/money = %d (%v)", code, body)
	}
	packs, _ := body["topup_packs_cents"].([]any)
	if len(packs) != 3 || packs[0] != float64(100) || packs[1] != float64(500) || packs[2] != float64(1000) {
		t.Fatalf("packs = %v, want [100 500 1000] (EUR 1/5/10, Plan v2 §9)", packs)
	}
	if body["fake_provider"] != true {
		t.Fatalf("fake_provider = %v, want true — no real provider exists", body["fake_provider"])
	}

	// A non-pack amount is a 400; a pack opens a pending payment.
	code, _ = c.do("POST", "/api/wallet/topup", tok, map[string]any{"amount_cents": 300})
	if code != 400 {
		t.Fatalf("topup 300 = %d, want 400", code)
	}
	code, body = c.do("POST", "/api/wallet/topup", tok, map[string]any{"amount_cents": 500})
	if code != 201 {
		t.Fatalf("topup 500 = %d (%v)", code, body)
	}
	pay, _ := body["payment"].(map[string]any)
	ref, _ := pay["provider_ref"].(string)
	if ref == "" || pay["state"] != "pending" {
		t.Fatalf("payment = %v, want pending with a ref", pay)
	}

	// Forged webhook: 400, no credit.
	payload := `{"payment_id":"pay_http1","status":"paid"}`
	code, _ = c.do("POST", "/api/providers/fake-pay/webhook", "", map[string]any{"ref": ref, "payload": payload, "signature": "forged"})
	if code != 400 {
		t.Fatalf("forged webhook = %d, want 400", code)
	}
	// Signed webhook: credits exactly 500.
	fake := FakePaymentProvider{}
	code, body = c.do("POST", "/api/providers/fake-pay/webhook", "", map[string]any{"ref": ref, "payload": payload, "signature": fake.Sign(ref, []byte(payload))})
	if code != 200 {
		t.Fatalf("signed webhook = %d (%v)", code, body)
	}
	code, body = c.do("GET", "/api/wallet", tok, nil)
	bals, _ := body["balances"].(map[string]any)
	if bals["funds"] != float64(500) {
		t.Fatalf("wallet funds = %v, want 500", bals["funds"])
	}
	code, body = c.do("GET", "/api/payments", tok, nil)
	payments, _ := body["payments"].([]any)
	if len(payments) != 1 {
		t.Fatalf("payments = %v, want the one top-up", payments)
	}

	// Paid create over HTTP: 200 of the 500 is charged, paid fields set.
	code, body = c.do("POST", "/api/workloads", tok, map[string]any{
		"name": "http-paid", "kind": "container", "cpu_percent": 100, "ram_mb": 1024, "disk_mb": 10240, "paid": true,
	})
	if code != 201 {
		t.Fatalf("paid create = %d (%v)", code, body)
	}
	if body["paid"] != true || body["price_cents"] != float64(200) || body["billing_state"] != "active" || body["next_charge_at"] == nil {
		t.Fatalf("paid workload body = %v", body)
	}
	wid, _ := body["id"].(string)

	// Snapshot over HTTP on the paid container.
	code, body = c.do("POST", "/api/workloads/"+wid+"/snapshots", tok, map[string]any{"name": "http-snap", "idempotency_key": "http-snap-1"})
	if code != 201 {
		t.Fatalf("snapshot create = %d (%v)", code, body)
	}
	snap, _ := body["snapshot"].(map[string]any)
	snapID, _ := snap["id"].(string)
	code, body = c.do("GET", "/api/workloads/"+wid+"/snapshots", tok, nil)
	snaps, _ := body["snapshots"].([]any)
	if code != 200 || len(snaps) != 1 || body["price_cents_per_month"] != float64(DefaultSnapshotPriceCents) {
		t.Fatalf("snapshot list = %d %v", code, body)
	}

	// Refund of the 500 top-up is BLOCKED while the balance (250)
	// is below it — 409 with the recorded reason.
	code, body = c.do("POST", "/api/admin/payments/"+ref+"/refund", adminTok, nil)
	if code != 409 {
		t.Fatalf("blocked refund = %d (%v), want 409", code, body)
	}
	blockedPay, _ := body["payment"].(map[string]any)
	if reason, _ := blockedPay["refund_blocked_reason"].(string); !strings.Contains(reason, "already spent") {
		t.Fatalf("blocked reason = %q", reason)
	}
	// Grant the balance back up (admin grant), refund succeeds.
	if _, _, err := svc.LedgerPost(mustAccountID(t, svc, "moneyuser"), adminID(t, svc), "funds", 1000, "test grant", "http-grant-1"); err != nil {
		t.Fatal(err)
	}
	code, body = c.do("POST", "/api/admin/payments/"+ref+"/refund", adminTok, nil)
	if code != 200 {
		t.Fatalf("refund after top-up of balance = %d (%v)", code, body)
	}
	rp, _ := body["payment"].(map[string]any)
	if rp["state"] != "refunded" {
		t.Fatalf("payment after refund = %v", rp)
	}
	// Cancel route over HTTP.
	code, body = c.do("POST", "/api/workloads/"+wid+"/cancel", tok, nil)
	if code != 200 || body["billing_state"] != "cancelled" {
		t.Fatalf("cancel = %d (%v)", code, body)
	}
	// Snapshot delete over HTTP.
	code, _ = c.do("DELETE", "/api/workloads/"+wid+"/snapshots/"+snapID, tok, nil)
	if code != 200 {
		t.Fatalf("snapshot delete = %d", code)
	}
}

func mustAccountID(t *testing.T, s *Service, username string) string {
	t.Helper()
	a, err := s.accountByUsername(username)
	if err != nil {
		t.Fatal(err)
	}
	return a.ID
}

func adminID(t *testing.T, s *Service) string {
	t.Helper()
	return mustAccountID(t, s, "admin")
}
