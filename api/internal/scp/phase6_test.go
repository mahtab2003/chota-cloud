package scp

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

// Phase 6 tests: memberships, Resource Store, claim centre,
// enforcement ladder. Everything runs on the fake clock and the FAKE
// providers — no real payment, link-network or Discord account is
// involved anywhere in this file.

func grant(t *testing.T, s *Service, a *Account, currency string, amount int64, key string) {
	t.Helper()
	if _, _, err := s.LedgerPost(a.ID, "admin", currency, amount, "test grant", key); err != nil {
		t.Fatalf("grant %s %d: %v", currency, amount, err)
	}
}

func balance(t *testing.T, s *Service, a *Account, currency string) int64 {
	t.Helper()
	b, err := s.Balance(a.ID, currency)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// ---------- memberships ----------

func TestMembershipBuyWithTokens(t *testing.T) {
	s, _, _ := newTestService(t)
	a := mustAccount(t, s, "member1")
	grant(t, s, a, "tokens", 100, "g1")
	st, replay, err := s.BuyMembership(a, "plus", false, "buy-1")
	if err != nil {
		t.Fatal(err)
	}
	if replay || st.Tier != "plus" || st.Source != "tokens" || st.EndsAt == nil {
		t.Fatalf("status = %+v replay=%v, want plus/tokens with an end", st, replay)
	}
	if got := st.EndsAt.Sub(*st.StartsAt); got != 30*24*time.Hour {
		t.Fatalf("membership length = %s, want 30 days", got)
	}
	if b := balance(t, s, a, "tokens"); b != 85 {
		t.Fatalf("tokens = %d, want 85 (100 - 15 Plus price)", b)
	}
	// The Phase 5 hooks now read the REAL tier.
	rt, err := s.RuntimeStatus(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if rt.Tier != "plus" || rt.SecondsPerToken != 2*RuntimeSecondsPerDay {
		t.Fatalf("runtime hook: tier %q rate %d, want plus at 2 days/token", rt.Tier, rt.SecondsPerToken)
	}
	// Replay: no double spend, no stacked extension.
	st2, replay, err := s.BuyMembership(a, "plus", false, "buy-1")
	if err != nil || !replay {
		t.Fatalf("replay = %v, %v — want replay=true", replay, err)
	}
	if !st2.EndsAt.Equal(*st.EndsAt) || balance(t, s, a, "tokens") != 85 {
		t.Fatal("replay must not spend or extend")
	}
}

func TestMembershipBuyInsufficientTokens(t *testing.T) {
	s, _, _ := newTestService(t)
	a := mustAccount(t, s, "member2")
	grant(t, s, a, "tokens", 10, "g1")
	if _, _, err := s.BuyMembership(a, "premium", false, "buy-x"); !errors.Is(err, ErrInsufficientFunds) {
		t.Fatalf("err = %v, want ErrInsufficientFunds", err)
	}
	fresh, _ := s.AccountByID(a.ID)
	if fresh.Tier != "free" {
		t.Fatalf("tier = %q after failed purchase, want free", fresh.Tier)
	}
}

func TestMembershipStacking(t *testing.T) {
	s, fc, _ := newTestService(t)
	a := mustAccount(t, s, "member3")
	grant(t, s, a, "tokens", 100, "g1")
	st1, _, err := s.BuyMembership(a, "plus", false, "buy-1")
	if err != nil {
		t.Fatal(err)
	}
	fc.Advance(10 * 24 * time.Hour)
	st2, _, err := s.BuyMembership(a, "plus", false, "buy-2")
	if err != nil {
		t.Fatal(err)
	}
	if !st2.EndsAt.Equal(st1.EndsAt.Add(30 * 24 * time.Hour)) {
		t.Fatalf("stacked end = %s, want first end +30d (%s)", st2.EndsAt, st1.EndsAt)
	}
	if b := balance(t, s, a, "tokens"); b != 70 {
		t.Fatalf("tokens = %d, want 70", b)
	}
}

func TestMembershipExpiryDowngradesAndSettlesPool(t *testing.T) {
	s, fc, _ := newTestService(t)
	a := mustAccount(t, s, "member4")
	grant(t, s, a, "tokens", 100, "g1")
	if _, _, err := s.BuyMembership(a, "plus", false, "buy-1"); err != nil {
		t.Fatal(err)
	}
	// Re-read the account: the panel always works with the fresh row
	// (Authenticate re-reads), and PoolFor reads the tier from it.
	a, err := s.AccountByID(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Plus adds +512MB RAM (total 1536): a 1400MB container fits ONLY
	// while the membership lives.
	w, err := s.CreateWorkload(a, "plus-sized", "container", 25, 1400, 1024)
	if err != nil {
		t.Fatalf("create inside tier bonus: %v", err)
	}
	fc.Advance(31 * 24 * time.Hour)
	if err := s.SettleMembership(a.ID); err != nil {
		t.Fatal(err)
	}
	fresh, _ := s.AccountByID(a.ID)
	if fresh.Tier != "free" {
		t.Fatalf("tier after expiry = %q, want free", fresh.Tier)
	}
	// Allowance-cut settler: the workload is shrunk to the free pool
	// (1400 -> 1024 MB), not deleted, and the cut is on the record.
	got, err := s.GetWorkload(a.ID, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.RAMMB != 1024 {
		t.Fatalf("settled RAM = %d, want 1024 (free pool total)", got.RAMMB)
	}
	audit, _ := s.AuditFor(a.ID, 100)
	found := false
	for _, e := range audit {
		if e.Action == "pool.allowance_cut" {
			found = true
		}
	}
	if !found {
		t.Fatal("expected a pool.allowance_cut audit entry")
	}
	standing, _ := s.StandingFor(a.ID, 50)
	found = false
	for _, e := range standing {
		if e.Kind == "note" && strings.Contains(e.Reason, "expired") {
			found = true
		}
	}
	if !found {
		t.Fatal("expected an expiry note on the standing record")
	}
}

func TestMembershipAutoRenew(t *testing.T) {
	s, fc, _ := newTestService(t)
	a := mustAccount(t, s, "member5")
	grant(t, s, a, "tokens", 100, "g1")
	st, _, err := s.BuyMembership(a, "plus", true, "buy-1")
	if err != nil {
		t.Fatal(err)
	}
	fc.Advance(31 * 24 * time.Hour)
	if err := s.SettleMembership(a.ID); err != nil {
		t.Fatal(err)
	}
	fresh, _ := s.AccountByID(a.ID)
	if fresh.Tier != "plus" {
		t.Fatalf("tier after auto-renew = %q, want plus", fresh.Tier)
	}
	if b := balance(t, s, a, "tokens"); b != 70 {
		t.Fatalf("tokens = %d, want 70 (buy 15 + renew 15)", b)
	}
	st2, err := s.MembershipStatus(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !st2.EndsAt.Equal(st.EndsAt.Add(30 * 24 * time.Hour)) {
		t.Fatalf("renewed end = %s, want original end +30d", st2.EndsAt)
	}
}

func TestMembershipAutoRenewInsufficientDowngrades(t *testing.T) {
	s, fc, _ := newTestService(t)
	a := mustAccount(t, s, "member6")
	grant(t, s, a, "tokens", 15, "g1") // exactly one Plus purchase
	if _, _, err := s.BuyMembership(a, "plus", true, "buy-1"); err != nil {
		t.Fatal(err)
	}
	fc.Advance(31 * 24 * time.Hour)
	if err := s.SettleMembership(a.ID); err != nil {
		t.Fatal(err)
	}
	fresh, _ := s.AccountByID(a.ID)
	if fresh.Tier != "free" {
		t.Fatalf("tier = %q, want free (renewal could not be paid)", fresh.Tier)
	}
}

func TestMembershipCashPathFakeProvider(t *testing.T) {
	s, _, _ := newTestService(t)
	a := mustAccount(t, s, "member7")
	ref, amount, err := s.CheckoutMembershipCash(a, "premium")
	if err != nil {
		t.Fatal(err)
	}
	if amount != 500 {
		t.Fatalf("premium cash price = %d cents, want 500 (EUR 5, Plan v2 §11)", amount)
	}
	fake := FakePaymentProvider{}
	payload := []byte("checkout_completed")
	// Bad signature: no grant.
	if _, _, err := s.CompleteMembershipCash(ref, payload, "deadbeef"); !errors.Is(err, ErrClaimToken) {
		t.Fatalf("bad-signature err = %v, want ErrClaimToken", err)
	}
	st, replay, err := s.CompleteMembershipCash(ref, payload, fake.Sign(ref, payload))
	if err != nil {
		t.Fatal(err)
	}
	if replay || st.Tier != "premium" || st.Source != "cash_fake" {
		t.Fatalf("status = %+v replay=%v, want premium/cash_fake", st, replay)
	}
	// Callback replay is a no-op.
	st2, replay, err := s.CompleteMembershipCash(ref, payload, fake.Sign(ref, payload))
	if err != nil || !replay || !st2.EndsAt.Equal(*st.EndsAt) {
		t.Fatalf("callback replay = %v, %v — want idempotent no-op", replay, err)
	}
}

// ---------- Resource Store ----------

func TestStoreEscalatingPricesAndPoolGrowth(t *testing.T) {
	s, _, _ := newTestService(t)
	a := mustAccount(t, s, "store1")
	grant(t, s, a, "credits", 1000, "g1")
	// Plan v2 §11 curve: 75, then +10% rounded up: 83, 91.
	wantPrices := []int64{75, 83, 91}
	for i, want := range wantPrices {
		p, _, err := s.BuyStoreItem(a, "cpu-50", fmt.Sprintf("buy-%d", i))
		if err != nil {
			t.Fatal(err)
		}
		if p.Price != want || p.Step != i {
			t.Fatalf("purchase %d = price %d step %d, want %d/%d", i, p.Price, p.Step, want, i)
		}
	}
	pool, err := s.PoolFor(a)
	if err != nil {
		t.Fatal(err)
	}
	if pool.TotalCPU != 250 || pool.StoreCPU != 150 {
		t.Fatalf("pool CPU total/store = %d/%d, want 250/150 after 3x +50%%", pool.TotalCPU, pool.StoreCPU)
	}
	items, history, err := s.StoreState(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 3 {
		t.Fatalf("history = %d purchases, want 3", len(history))
	}
	for _, it := range items {
		if it.ID == "cpu-50" {
			if it.Purchased != 3 || it.CurrentPrice != storePriceAt(75, 3) {
				t.Fatalf("cpu-50 state = %+v", it)
			}
		}
	}
}

func TestStoreSpendFailureIsAtomic(t *testing.T) {
	s, _, _ := newTestService(t)
	a := mustAccount(t, s, "store2")
	grant(t, s, a, "credits", 10, "g1") // not enough for the 52 Cr RAM item
	before, _ := s.PoolFor(a)
	if _, _, err := s.BuyStoreItem(a, "ram-512", "buy-1"); !errors.Is(err, ErrInsufficientFunds) {
		t.Fatalf("err = %v, want ErrInsufficientFunds", err)
	}
	_, history, err := s.StoreState(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 0 {
		t.Fatalf("history = %d after failed spend, want 0 (no pool increase without payment)", len(history))
	}
	after, _ := s.PoolFor(a)
	if *after != *before {
		t.Fatalf("pool changed after failed spend: %+v -> %+v", before, after)
	}
}

func TestStoreCapAndIdempotentReplay(t *testing.T) {
	s, _, _ := newTestService(t)
	a := mustAccount(t, s, "store3")
	grant(t, s, a, "credits", 100000, "g1")
	// ram-512 cap is 8 purchases.
	for i := 0; i < 8; i++ {
		if _, _, err := s.BuyStoreItem(a, "ram-512", fmt.Sprintf("ram-%d", i)); err != nil {
			t.Fatalf("purchase %d: %v", i, err)
		}
	}
	if _, _, err := s.BuyStoreItem(a, "ram-512", "ram-9"); !errors.Is(err, ErrStoreCap) {
		t.Fatalf("9th purchase err = %v, want ErrStoreCap", err)
	}
	// Replay of purchase 1: same row, no second spend.
	balBefore := balance(t, s, a, "credits")
	p, replay, err := s.BuyStoreItem(a, "ram-512", "ram-0")
	if err != nil || !replay {
		t.Fatalf("replay = %v, %v — want the original purchase", replay, err)
	}
	if p.Step != 0 || balance(t, s, a, "credits") != balBefore {
		t.Fatal("replay must return step 0 without spending")
	}
	pool, _ := s.PoolFor(a)
	if pool.StoreRAMMB != 8*512 {
		t.Fatalf("store RAM = %d, want %d", pool.StoreRAMMB, 8*512)
	}
}

func TestStoreConcurrentBuysRaceForBalance(t *testing.T) {
	s, _, _ := newTestService(t)
	a := mustAccount(t, s, "store4")
	grant(t, s, a, "credits", 75, "g1") // exactly one first-step CPU purchase
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, _, errs[i] = s.BuyStoreItem(a, "cpu-50", fmt.Sprintf("race-%d", i))
		}(i)
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
		} else if !errors.Is(err, ErrInsufficientFunds) {
			t.Fatalf("unexpected race error: %v", err)
		}
	}
	if ok != 1 {
		t.Fatalf("successful buys = %d, want exactly 1", ok)
	}
	_, history, _ := s.StoreState(a.ID)
	if len(history) != 1 || balance(t, s, a, "credits") != 0 {
		t.Fatalf("history = %d balance = %d, want 1 purchase and 0 credits", len(history), balance(t, s, a, "credits"))
	}
}

// ---------- daily claim ----------

func TestDailyClaimIdempotentAndDayBoundary(t *testing.T) {
	s, fc, _ := newTestService(t)
	a := mustAccount(t, s, "daily1")
	res, replay, err := s.ClaimDaily(a)
	if err != nil || replay || res.Amount != 1 || res.Streak != 1 {
		t.Fatalf("first claim = %+v replay=%v err=%v", res, replay, err)
	}
	if _, replay, err := s.ClaimDaily(a); err != nil || !replay {
		t.Fatalf("same-day replay = %v, %v — want idempotent", replay, err)
	}
	if b := balance(t, s, a, "tokens"); b != 1 {
		t.Fatalf("tokens = %d after double claim, want 1", b)
	}
	fc.Advance(25 * time.Hour) // next UTC day
	res, replay, err = s.ClaimDaily(a)
	if err != nil || replay || res.Streak != 2 {
		t.Fatalf("next-day claim = %+v replay=%v err=%v, want streak 2", res, replay, err)
	}
	if b := balance(t, s, a, "tokens"); b != 2 {
		t.Fatalf("tokens = %d, want 2", b)
	}
}

func TestDailyClaimStreakBonus(t *testing.T) {
	s, fc, _ := newTestService(t)
	a := mustAccount(t, s, "daily2")
	for day := 1; day <= 7; day++ {
		res, _, err := s.ClaimDaily(a)
		if err != nil {
			t.Fatalf("day %d: %v", day, err)
		}
		if day == 7 {
			if res.Bonus != StreakBonusTokens {
				t.Fatalf("day 7 bonus = %d, want %d", res.Bonus, StreakBonusTokens)
			}
		} else if res.Bonus != 0 {
			t.Fatalf("day %d bonus = %d, want 0 before the 7th day", day, res.Bonus)
		}
		fc.Advance(24 * time.Hour)
	}
	if b := balance(t, s, a, "tokens"); b != 7+StreakBonusTokens {
		t.Fatalf("tokens = %d, want %d (7 daily + streak bonus)", b, 7+StreakBonusTokens)
	}
}

func TestDailyClaimConcurrent(t *testing.T) {
	s, _, _ := newTestService(t)
	a := mustAccount(t, s, "daily3")
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, _ = s.ClaimDaily(a)
		}()
	}
	wg.Wait()
	if b := balance(t, s, a, "tokens"); b != 1 {
		t.Fatalf("tokens = %d after 10 concurrent claims, want exactly 1", b)
	}
}

// ---------- sponsored links ----------

func completeAfterTrip(t *testing.T, s *Service, fc *FakeClock, a *Account) *Claim {
	t.Helper()
	start, err := s.StartLinkClaim(a)
	if err != nil {
		t.Fatal(err)
	}
	fc.Advance(s.LinkMinTrip + time.Second)
	c, err := s.CompleteLinkClaim(start.Token)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestLinkClaimPaysOnce(t *testing.T) {
	s, fc, _ := newTestService(t)
	a := mustAccount(t, s, "link1")
	c := completeAfterTrip(t, s, fc, a)
	if c.Amount != 1 || c.State != "paid" {
		t.Fatalf("claim = %+v, want paid 1 token", c)
	}
	if b := balance(t, s, a, "tokens"); b != 1 {
		t.Fatalf("tokens = %d, want 1", b)
	}
}

func TestLinkClaimReplayIsFraud(t *testing.T) {
	s, fc, _ := newTestService(t)
	a := mustAccount(t, s, "link2")
	start, err := s.StartLinkClaim(a)
	if err != nil {
		t.Fatal(err)
	}
	fc.Advance(s.LinkMinTrip + time.Second)
	if _, err := s.CompleteLinkClaim(start.Token); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CompleteLinkClaim(start.Token); !errors.Is(err, ErrClaimToken) {
		t.Fatalf("replay err = %v, want ErrClaimToken", err)
	}
	if b := balance(t, s, a, "tokens"); b != 1 {
		t.Fatalf("tokens = %d after replay, want 1 (no double pay)", b)
	}
	standing, _ := s.StandingFor(a.ID, 50)
	found := false
	for _, e := range standing {
		if e.Kind == "claim_fraud_signal" {
			found = true
		}
	}
	if !found {
		t.Fatal("replay must record a claim_fraud_signal on the standing record")
	}
}

func TestLinkClaimForgedExpiredAndTooFast(t *testing.T) {
	s, fc, _ := newTestService(t)
	a := mustAccount(t, s, "link3")
	s.FraudSignalThreshold = 99 // isolate: signals recorded, no ladder offence in this test
	if _, err := s.CompleteLinkClaim("0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"); !errors.Is(err, ErrClaimToken) {
		t.Fatalf("forged token err = %v, want ErrClaimToken", err)
	}
	// Too fast: complete inside the minimum trip time.
	start, err := s.StartLinkClaim(a)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CompleteLinkClaim(start.Token); !errors.Is(err, ErrClaimToken) {
		t.Fatalf("too-fast err = %v, want ErrClaimToken", err)
	}
	// Expired: past the TTL (which is also past the min trip).
	start2, err := s.StartLinkClaim(a)
	if err != nil {
		t.Fatal(err)
	}
	fc.Advance(s.LinkTokenTTL + time.Hour)
	if _, err := s.CompleteLinkClaim(start2.Token); !errors.Is(err, ErrClaimToken) {
		t.Fatalf("expired err = %v, want ErrClaimToken", err)
	}
	if b := balance(t, s, a, "tokens"); b != 0 {
		t.Fatalf("tokens = %d, want 0 — fraud never pays", b)
	}
	standing, _ := s.StandingFor(a.ID, 50)
	signals := 0
	for _, e := range standing {
		if e.Kind == "claim_fraud_signal" {
			signals++
		}
	}
	if signals != 2 {
		t.Fatalf("attributable fraud signals = %d, want 2 (too-fast + expired; forged is unattributable)", signals)
	}
}

func TestLinkClaimDailyCap(t *testing.T) {
	s, fc, _ := newTestService(t)
	s.LinkDailyCap = 2
	a := mustAccount(t, s, "link4")
	completeAfterTrip(t, s, fc, a)
	completeAfterTrip(t, s, fc, a)
	if _, err := s.StartLinkClaim(a); !errors.Is(err, ErrClaimCap) {
		t.Fatalf("third start err = %v, want ErrClaimCap", err)
	}
	if b := balance(t, s, a, "tokens"); b != 2 {
		t.Fatalf("tokens = %d, want 2 (cap)", b)
	}
}

func TestLinkClaimConcurrentSameTokenPaysOnce(t *testing.T) {
	s, fc, _ := newTestService(t)
	a := mustAccount(t, s, "link5")
	start, err := s.StartLinkClaim(a)
	if err != nil {
		t.Fatal(err)
	}
	fc.Advance(s.LinkMinTrip + time.Second)
	var wg sync.WaitGroup
	pays := make([]error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, pays[i] = s.CompleteLinkClaim(start.Token)
		}(i)
	}
	wg.Wait()
	ok := 0
	for _, err := range pays {
		if err == nil {
			ok++
		}
	}
	if ok != 1 {
		t.Fatalf("successful completions = %d, want exactly 1", ok)
	}
	if b := balance(t, s, a, "tokens"); b != 1 {
		t.Fatalf("tokens = %d, want 1", b)
	}
}

// ---------- Discord boosts ----------

func boostEvent(t *testing.T, s *Service, a *Account, boostID string) BoostEvent {
	t.Helper()
	if _, err := s.LinkDiscord(a.ID, "booster_discord"); err != nil {
		t.Fatal(err)
	}
	return BoostEvent{DiscordUsername: "booster_discord", BoostID: boostID, StartedAt: "2026-12-04T00:00:00Z"}
}

func TestBoostClaimPays500Once(t *testing.T) {
	s, _, _ := newTestService(t)
	a := mustAccount(t, s, "boost1")
	ev := boostEvent(t, s, a, "boost-001")
	// Unsigned payload pays nothing.
	if _, _, err := s.RegisterBoost(ev, "nope"); !errors.Is(err, ErrClaimToken) {
		t.Fatalf("unsigned err = %v, want ErrClaimToken", err)
	}
	c, replay, err := s.RegisterBoost(ev, s.SignBoostEvent(ev))
	if err != nil || replay || c.Amount != BoostTokens {
		t.Fatalf("claim = %+v replay=%v err=%v, want paid 500", c, replay, err)
	}
	if b := balance(t, s, a, "tokens"); b != 500 {
		t.Fatalf("tokens = %d, want 500 (DECIDED boost reward)", b)
	}
	if _, replay, err := s.RegisterBoost(ev, s.SignBoostEvent(ev)); err != nil || !replay {
		t.Fatalf("duplicate boost = replay %v, %v — want idempotent", replay, err)
	}
	if b := balance(t, s, a, "tokens"); b != 500 {
		t.Fatalf("tokens = %d after duplicate, want 500", b)
	}
}

func TestBoostReversalWithin14Days(t *testing.T) {
	s, fc, _ := newTestService(t)
	a := mustAccount(t, s, "boost2")
	ev := boostEvent(t, s, a, "boost-002")
	if _, _, err := s.RegisterBoost(ev, s.SignBoostEvent(ev)); err != nil {
		t.Fatal(err)
	}
	// Spend most of it: the reversal must still claw back in full
	// (compensating entry, balance may go negative).
	grantSpend := func() {
		_, _, err := s.LedgerPost(a.ID, a.ID, "tokens", -450, "spend", "spend-1")
		if err != nil {
			t.Fatal(err)
		}
	}
	grantSpend()
	fc.Advance(13 * 24 * time.Hour)
	c, reversed, err := s.EndBoost(ev, s.SignBoostEndEvent(ev))
	if err != nil || !reversed || c.State != "reversed" {
		t.Fatalf("end = %+v reversed=%v err=%v", c, reversed, err)
	}
	if b := balance(t, s, a, "tokens"); b != -450 {
		t.Fatalf("tokens = %d, want -450 (500 paid, 450 spent, 500 reversed)", b)
	}
	// A reversed boost can never be claimed again under the same id.
	if _, _, err := s.RegisterBoost(ev, s.SignBoostEvent(ev)); !errors.Is(err, ErrAlreadyClaimed) {
		t.Fatalf("re-claim err = %v, want ErrAlreadyClaimed", err)
	}
}

func TestBoostKeptAfter14Days(t *testing.T) {
	s, fc, _ := newTestService(t)
	a := mustAccount(t, s, "boost3")
	ev := boostEvent(t, s, a, "boost-003")
	if _, _, err := s.RegisterBoost(ev, s.SignBoostEvent(ev)); err != nil {
		t.Fatal(err)
	}
	fc.Advance(15 * 24 * time.Hour)
	c, reversed, err := s.EndBoost(ev, s.SignBoostEndEvent(ev))
	if err != nil || reversed || c.State != "paid" {
		t.Fatalf("end after window = %+v reversed=%v err=%v, want kept", c, reversed, err)
	}
	if b := balance(t, s, a, "tokens"); b != 500 {
		t.Fatalf("tokens = %d, want 500 (payment stands)", b)
	}
}

// ---------- invites ----------

func TestInviteRetentionAndReversal(t *testing.T) {
	s, fc, _ := newTestService(t)
	inviter := mustAccount(t, s, "inviter")
	invited := mustAccount(t, s, "invited1")
	inv, err := s.CreateInvite(inviter, invited.Username)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := s.SettleInvites(); err != nil || n != 0 {
		t.Fatalf("settle during hold = %d, %v — want 0", n, err)
	}
	fc.Advance(8 * 24 * time.Hour)
	if n, err := s.SettleInvites(); err != nil || n != 1 {
		t.Fatalf("settle after hold = %d, %v — want 1", n, err)
	}
	if b := balance(t, s, inviter, "credits"); b != InviteCredits {
		t.Fatalf("credits = %d, want %d", b, InviteCredits)
	}
	if err := s.ReverseInvite("admin", inv.ID); err != nil {
		t.Fatal(err)
	}
	if b := balance(t, s, inviter, "credits"); b != 0 {
		t.Fatalf("credits after reversal = %d, want 0", b)
	}
}

// ---------- enforcement ladder ----------

func TestEnforcementLadder(t *testing.T) {
	s, fc, _ := newTestService(t)
	a := mustAccount(t, s, "ladder1")
	w, err := s.CreateWorkload(a, "victim", "game", 25, 256, 1024)
	if err != nil {
		t.Fatal(err)
	}
	// Level 1: 1 hour (DECIDED).
	sus, err := s.RecordOffence("system", a.ID, "abuse_scan", "miner signature in startup")
	if err != nil {
		t.Fatal(err)
	}
	if sus.Level != 1 || sus.EndsAt.Sub(sus.StartedAt) != time.Hour {
		t.Fatalf("level 1 suspension = level %d for %s, want 1 for 1h", sus.Level, sus.EndsAt.Sub(sus.StartedAt))
	}
	got, _ := s.GetWorkload(a.ID, w.ID)
	if got.State != "suspended" {
		t.Fatalf("workload state = %q, want suspended", got.State)
	}
	// Expire + lift, then offence 2 within the window: level 2, 24h.
	fc.Advance(2 * time.Hour)
	if _, err := s.CheckSuspension(a.ID); err != nil {
		t.Fatal(err)
	}
	sus, err = s.RecordOffence("system", a.ID, "abuse_scan", "miner signature again")
	if err != nil {
		t.Fatal(err)
	}
	if sus.Level != 2 || sus.EndsAt.Sub(sus.StartedAt) != 24*time.Hour {
		t.Fatalf("level 2 = level %d for %s, want 2 for 24h", sus.Level, sus.EndsAt.Sub(sus.StartedAt))
	}
	fc.Advance(25 * time.Hour)
	if _, err := s.CheckSuspension(a.ID); err != nil {
		t.Fatal(err)
	}
	// Offence 3: account review — no automatic end, human resolves.
	sus, err = s.RecordOffence("system", a.ID, "abuse_scan", "third strike")
	if err != nil {
		t.Fatal(err)
	}
	if sus.Level != 3 {
		t.Fatalf("third offence level = %d, want 3", sus.Level)
	}
	fresh, _ := s.AccountByID(a.ID)
	if fresh.ReviewState != "review" {
		t.Fatalf("review_state = %q, want review", fresh.ReviewState)
	}
	fc.Advance(72 * time.Hour)
	if _, err := s.CheckSuspension(a.ID); err != nil {
		t.Fatal(err)
	}
	if sus, _ := s.ActiveSuspension(a.ID); sus == nil {
		t.Fatal("review suspension must NOT auto-lift after 72h")
	}
	if err := s.ResolveReview("admin", a.ID, "clear"); err != nil {
		t.Fatal(err)
	}
	fresh, _ = s.AccountByID(a.ID)
	if fresh.ReviewState != "" {
		t.Fatalf("review_state after clear = %q, want empty", fresh.ReviewState)
	}
	if sus, _ := s.ActiveSuspension(a.ID); sus != nil {
		t.Fatal("suspension must be lifted after review clear")
	}
	got, _ = s.GetWorkload(a.ID, w.ID)
	if got.State != "stopped" {
		t.Fatalf("workload after clear = %q, want stopped (restored)", got.State)
	}
}

func TestEnforcementIllegalTerminates(t *testing.T) {
	s, _, _ := newTestService(t)
	a := mustAccount(t, s, "ladder2")
	tok, _, err := s.Login(a.Username, "password-123")
	if err != nil || tok == "" {
		t.Fatalf("login before termination: %v", err)
	}
	if _, err := s.RecordOffence("system", a.ID, "illegal", "confirmed illegal abuse"); err != nil {
		t.Fatal(err)
	}
	fresh, _ := s.AccountByID(a.ID)
	if fresh.ReviewState != "terminated" {
		t.Fatalf("review_state = %q, want terminated", fresh.ReviewState)
	}
	if _, _, err := s.Login(a.Username, "password-123"); err == nil {
		t.Fatal("terminated account must not log in")
	}
	if _, err := s.Authenticate(tok); err == nil {
		t.Fatal("terminated account's existing session must stop working")
	}
}

func TestClaimFraudSignalsEscalateToOffence(t *testing.T) {
	s, _, _ := newTestService(t)
	a := mustAccount(t, s, "fraud1")
	for i := 0; i < s.FraudSignalThreshold; i++ {
		if err := s.RecordClaimFraudSignal(a.ID, fmt.Sprintf("signal %d", i)); err != nil {
			t.Fatal(err)
		}
	}
	sus, err := s.ActiveSuspension(a.ID)
	if err != nil || sus == nil {
		t.Fatalf("active suspension = %v, %v — want a level-1 suspension after %d signals", sus, err, s.FraudSignalThreshold)
	}
	if sus.Level != 1 || sus.EndsAt.Sub(sus.StartedAt) != time.Hour {
		t.Fatalf("fraud offence = level %d for %s, want level 1 for 1h", sus.Level, sus.EndsAt.Sub(sus.StartedAt))
	}
}

func TestAltSignalFeedsLadder(t *testing.T) {
	s, _, _ := newTestService(t)
	a := mustAccount(t, s, "alt1")
	sus, err := s.RecordAltSignal("system", a.ID, "shared device fingerprint with a banned account")
	if err != nil {
		t.Fatal(err)
	}
	if sus == nil || sus.Level != 1 {
		t.Fatalf("alt signal suspension = %+v, want level 1", sus)
	}
	fresh, _ := s.AccountByID(a.ID)
	if fresh.AltSignal == "" {
		t.Fatal("alt signal must be stored on the account (placeholder field)")
	}
}

// ---------- Phase 6 HTTP surface ----------

func TestHTTPPhase6Surface(t *testing.T) {
	c, svc, _ := newHTTPTest(t)
	tok := c.register("http6")
	// Admin grants tokens + credits for the purchases below.
	adminTok := func() string {
		code, out := c.do("POST", "/api/auth/login", "", map[string]string{"username": "admin", "password": "admin-dev-password"})
		if code != 200 {
			t.Fatalf("admin login: %d %v", code, out)
		}
		return out["token"].(string)
	}()
	for _, g := range []map[string]any{
		{"username": "http6", "currency": "tokens", "amount": 100, "reason": "test", "idempotency_key": "hg-t"},
		{"username": "http6", "currency": "credits", "amount": 500, "reason": "test", "idempotency_key": "hg-c"},
	} {
		if code, out := c.do("POST", "/api/admin/ledger/grant", adminTok, g); code != 200 {
			t.Fatalf("grant: %d %v", code, out)
		}
	}
	// Membership purchase over HTTP.
	code, out := c.do("POST", "/api/membership/buy", tok, map[string]any{"tier": "plus", "auto_renew": false, "idempotency_key": "hb-1"})
	if code != 200 {
		t.Fatalf("membership buy: %d %v", code, out)
	}
	code, out = c.do("GET", "/api/membership", tok, nil)
	if code != 200 || out["tier"] != "plus" {
		t.Fatalf("membership read: %d %v", code, out)
	}
	// Store over HTTP: state shows escalating prices; a buy grows the pool.
	code, out = c.do("GET", "/api/store", tok, nil)
	if code != 200 {
		t.Fatalf("store read: %d %v", code, out)
	}
	items := out["items"].([]any)
	var cpuItem map[string]any
	for _, raw := range items {
		if raw.(map[string]any)["id"] == "cpu-50" {
			cpuItem = raw.(map[string]any)
		}
	}
	if cpuItem == nil || cpuItem["current_price_credits"].(float64) != 75 || cpuItem["next_price_credits"].(float64) != 83 {
		t.Fatalf("cpu-50 prices = %v, want current 75 / next 83", cpuItem)
	}
	code, out = c.do("POST", "/api/store/buy", tok, map[string]any{"item_id": "disk-5g", "idempotency_key": "hs-1"})
	if code != 200 {
		t.Fatalf("store buy: %d %v", code, out)
	}
	// Daily claim over HTTP: first pays, second is an idempotent replay.
	code, out = c.do("POST", "/api/claims/daily", tok, nil)
	if code != 200 || out["idempotent_replay"] != false {
		t.Fatalf("daily claim: %d %v", code, out)
	}
	code, out = c.do("POST", "/api/claims/daily", tok, nil)
	if code != 200 || out["idempotent_replay"] != true {
		t.Fatalf("daily claim replay: %d %v", code, out)
	}
	// Claim centre + banners over HTTP.
	code, out = c.do("GET", "/api/claims", tok, nil)
	if code != 200 || out["links_cap"].(float64) != 10 {
		t.Fatalf("claims centre: %d %v", code, out)
	}
	code, out = c.do("GET", "/api/banners", tok, nil)
	if code != 200 {
		t.Fatalf("banners: %d %v", code, out)
	}
	// Plus keeps only the start-surface banner (Plan v2 §11).
	if banners := out["banners"].([]any); len(banners) != 1 || banners[0].(map[string]any)["slot"] != "start" {
		t.Fatalf("plus banners = %v, want only the start slot", banners)
	}
	// Link flow over HTTP: start, complete via the public callback.
	code, out = c.do("POST", "/api/claims/link/start", tok, nil)
	if code != 201 {
		t.Fatalf("link start: %d %v", code, out)
	}
	linkToken := out["token"].(string)
	// (Min-trip is 30s of platform time; the HTTP test service clock
	// is fake and frozen, so a completion now is "too fast" — assert
	// the fraud path answers 400, then complete via the service with
	// the clock advanced.)
	if code, out := c.do("POST", "/api/claims/link/complete", "", map[string]string{"token": linkToken}); code != 400 {
		t.Fatalf("too-fast completion: %d %v, want 400", code, out)
	}
	_ = svc // service-level completion of this flow is covered by TestLinkClaimPaysOnce
}
