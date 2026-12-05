package scp

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"time"
)

// ---------- Phase 6: memberships, Resource Store, cash path ----------
// Plan v2 §15 Phase 6 ("Economy and claims") + §11 (store/membership
// table) + §14 (Membership entity: "Tier, source (tokens, Stripe,
// admin grant), starts, ends. Re-buying stacks time").
//
// What is REAL here: tier state, Token purchases through the
// append-only ledger, expiry, the owner-enabled auto-renew flag,
// downgrade with the allowance-cut settler (Plan v2 §4), the store's
// escalating-price purchases applied atomically with the Credits
// spend, and every read path (queue priority, Runtime rate, pool)
// resolving through this state.
//
// What is FAKE here: the cash path. No payment account exists (owner
// gate), so cash membership goes through the PaymentProvider
// interface with FakePaymentProvider — a Stripe-SHAPED checkout +
// signed callback that moves no money. It is labelled "fake" in
// every surface it touches.

var (
	ErrAlreadyClaimed = errors.New("already claimed")
	ErrClaimCap       = errors.New("daily claim cap reached")
	ErrClaimToken     = errors.New("invalid claim token")
	ErrStoreCap       = errors.New("store purchase cap reached for this item")
)

// Membership prices in Tokens per 30 days (Plan v2 §11, COPIED).
const (
	PlusPriceTokens    = 15
	PremiumPriceTokens = 30
	MembershipDays     = 30
	// Cash prices in EUR cents (Plan v2 §11, RECOMMENDED): the added
	// rail Zaleris does not offer for Plus/Premium.
	PlusPriceEURCents    = 300
	PremiumPriceEURCents = 500
)

func membershipPriceTokens(tier string) (int64, bool) {
	switch tier {
	case "plus":
		return PlusPriceTokens, true
	case "premium":
		return PremiumPriceTokens, true
	}
	return 0, false
}

func membershipPriceEURCents(tier string) (int64, bool) {
	switch tier {
	case "plus":
		return PlusPriceEURCents, true
	case "premium":
		return PremiumPriceEURCents, true
	}
	return 0, false
}

// TierPoolBonus is the pool a membership tier adds on top of the
// starter pool. Plan v2 §4 names a membership ending as a pool-shrink
// cause (so tiers DO contribute pool) but publishes no tier pool
// figures; these are RECOMMENDED, scaled to the 1-core starter pool:
// Plus +50% CPU / +512 MB / +5 GB, Premium +100% / +1 GB / +10 GB
// (Premium doubles the starter pool).
func TierPoolBonus(tier string) (cpu, ramMB, diskMB int) {
	switch tier {
	case "plus":
		return 50, 512, 5120
	case "premium", "ultra":
		return 100, 1024, 10240
	}
	return 0, 0, 0
}

type MembershipStatus struct {
	Tier       string     `json:"tier"`
	Source     string     `json:"source,omitempty"` // tokens | cash_fake | admin | ""
	StartsAt   *time.Time `json:"starts_at,omitempty"`
	EndsAt     *time.Time `json:"ends_at,omitempty"`
	AutoRenew  bool       `json:"auto_renew"`
	DaysLeft   float64    `json:"days_left"`
	PricePlus  int64      `json:"price_plus_tokens"`
	PricePrem  int64      `json:"price_premium_tokens"`
	ReviewHold string     `json:"review_state,omitempty"`
}

func (s *Service) membershipStatusLocked(a *Account) *MembershipStatus {
	st := &MembershipStatus{
		Tier: a.Tier, Source: a.MembershipSource, StartsAt: a.MembershipStartsAt,
		EndsAt: a.MembershipEndsAt, AutoRenew: a.MembershipAutoRenew,
		PricePlus: s.cfgI("membership.plus_price_tokens", PlusPriceTokens), PricePrem: s.cfgI("membership.premium_price_tokens", PremiumPriceTokens),
		ReviewHold: a.ReviewState,
	}
	if a.MembershipEndsAt != nil {
		if d := a.MembershipEndsAt.Sub(s.clock.Now()); d > 0 {
			st.DaysLeft = d.Hours() / 24
		}
	}
	return st
}

// MembershipStatus settles the account first (expiry/auto-renew may
// change the tier), then returns the status.
func (s *Service) MembershipStatus(accountID string) (*MembershipStatus, error) {
	if err := s.SettleMembership(accountID); err != nil {
		return nil, err
	}
	a, err := s.AccountByID(accountID)
	if err != nil {
		return nil, err
	}
	return s.membershipStatusLocked(a), nil
}

// BuyMembership buys (or stacks) a tier with Tokens. The ledger spend
// and the tier change happen under the same write lock; replaying the
// idempotency key returns the current status WITHOUT stacking twice.
func (s *Service) BuyMembership(a *Account, tier string, autoRenew bool, idemKey string) (*MembershipStatus, bool, error) {
	price, ok := s.priceTokens(tier)
	if !ok {
		return nil, false, fmt.Errorf("%w: tier must be plus|premium", ErrValidation)
	}
	if idemKey == "" || len(idemKey) > 128 {
		return nil, false, fmt.Errorf("%w: idempotency_key required (max 128)", ErrValidation)
	}
	if err := s.requireNotSuspended(a.ID); err != nil {
		return nil, false, err
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_, replay, err := s.ledgerPostLocked(a.ID, a.ID, "tokens", -price, "membership "+tier+" (30 days)", idemKey)
	if err != nil {
		return nil, false, err
	}
	cur, err := s.AccountByID(a.ID)
	if err != nil {
		return nil, false, err
	}
	if replay {
		return s.membershipStatusLocked(cur), true, nil
	}
	now := s.clock.Now()
	starts := now
	ends := now.Add(time.Duration(s.cfgI("membership.days", MembershipDays)) * 24 * time.Hour)
	if cur.Tier == tier && cur.MembershipEndsAt != nil && cur.MembershipEndsAt.After(now) {
		// Re-buying the active tier stacks time (Plan v2 §14).
		ends = cur.MembershipEndsAt.Add(time.Duration(s.cfgI("membership.days", MembershipDays)) * 24 * time.Hour)
		starts = *cur.MembershipStartsAt
	}
	src := "tokens"
	if cur.MembershipSource == "admin" {
		src = cur.MembershipSource // an admin grant keeps its source label
	}
	if _, err := s.store.exec(
		`UPDATE accounts SET tier=?, membership_source=?, membership_starts_at=?, membership_ends_at=?, membership_auto_renew=? WHERE id=?`,
		tier, src, fmtT(starts), fmtT(ends), boolInt(autoRenew), a.ID); err != nil {
		return nil, false, err
	}
	s.audit(a.ID, a.ID, "membership.purchase",
		fmt.Sprintf("%s for %d tokens (30 days, auto_renew=%v), ends %s", tier, price, autoRenew, fmtT(ends)))
	fresh, err := s.AccountByID(a.ID)
	if err != nil {
		return nil, false, err
	}
	return s.membershipStatusLocked(fresh), false, nil
}

// SetMembershipAutoRenew flips the owner-controlled renewal flag.
func (s *Service) SetMembershipAutoRenew(a *Account, enabled bool) (*MembershipStatus, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if _, err := s.store.exec(`UPDATE accounts SET membership_auto_renew=? WHERE id=?`, boolInt(enabled), a.ID); err != nil {
		return nil, err
	}
	s.audit(a.ID, a.ID, "membership.auto_renew", fmt.Sprintf("auto_renew=%v", enabled))
	fresh, err := s.AccountByID(a.ID)
	if err != nil {
		return nil, err
	}
	return s.membershipStatusLocked(fresh), nil
}

// SettleMembership resolves an account's membership at read time:
// an active paid membership whose end has passed either auto-renews
// (flag on AND the Token balance covers the price — one renewal per
// settle, extending from the old end) or downgrades to free, which
// shrinks the pool and runs the allowance-cut settler. Admin grants
// (no ends_at) never settle. Called lazily from Authenticate and the
// membership endpoints, and for every account from the worker tick.
func (s *Service) SettleMembership(accountID string) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	return s.settleMembershipLocked(accountID)
}

func (s *Service) settleMembershipLocked(accountID string) error {
	a, err := s.AccountByID(accountID)
	if err != nil {
		return err
	}
	if a.Tier == "free" || a.MembershipEndsAt == nil {
		return nil
	}
	now := s.clock.Now()
	if a.MembershipEndsAt.After(now) {
		return nil
	}
	// Expired. Auto-renew is opt-in (the flag the owner controls);
	// Plan v2 §14's copied note says memberships do not auto-renew
	// from Tokens by default — the flag is exactly that opt-in.
	if a.MembershipAutoRenew {
		if price, ok := membershipPriceTokens(a.Tier); ok {
			key := fmt.Sprintf("membership-renew-%s-%s", accountID, fmtT(*a.MembershipEndsAt))
			if _, _, err := s.ledgerPostLocked(accountID, "system", "tokens", -price,
				"membership "+a.Tier+" auto-renew (30 days)", key); err == nil {
				ends := a.MembershipEndsAt.Add(time.Duration(s.cfgI("membership.days", MembershipDays)) * 24 * time.Hour)
				if _, err := s.store.exec(`UPDATE accounts SET membership_ends_at=? WHERE id=?`,
					fmtT(ends), accountID); err != nil {
					return err
				}
				s.audit(accountID, "system", "membership.auto_renewed",
					fmt.Sprintf("%s renewed for %d tokens, ends %s", a.Tier, price, fmtT(ends)))
				return nil
			}
			// Insufficient tokens: fall through to the downgrade.
		}
	}
	old := a.Tier
	if _, err := s.store.exec(
		`UPDATE accounts SET tier='free', membership_source='', membership_starts_at='', membership_ends_at='', membership_auto_renew=0 WHERE id=?`,
		accountID); err != nil {
		return err
	}
	_, _ = s.store.exec(
		`INSERT INTO standing_entries(account_id, kind, reason, created_at) VALUES(?,?,?,?)`,
		accountID, "note", "membership "+old+" expired — downgraded to free", fmtT(now))
	s.audit(accountID, "system", "membership.expired", old+" expired; downgraded to free")
	// The tier pool bonus is gone: settle any over-pool workloads.
	return s.settlePoolLocked(accountID)
}

// MembershipTick settles every account (worker pass).
func (s *Service) MembershipTick() (int, error) {
	rows, err := s.store.query(`SELECT id FROM accounts WHERE tier != 'free'`)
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
	n := 0
	for _, id := range ids {
		before, err := s.AccountByID(id)
		if err != nil {
			return n, err
		}
		if err := s.SettleMembership(id); err != nil {
			return n, err
		}
		after, err := s.AccountByID(id)
		if err != nil {
			return n, err
		}
		if before.Tier != after.Tier || (before.MembershipEndsAt == nil) != (after.MembershipEndsAt == nil) ||
			(before.MembershipEndsAt != nil && after.MembershipEndsAt != nil && !before.MembershipEndsAt.Equal(*after.MembershipEndsAt)) {
			n++
		}
	}
	return n, nil
}

// ---------- allowance-cut settler (Plan v2 §4) ----------
// When the pool shrinks (membership ends, Discord unlinked, tier
// lowered), workloads over the new pool are shrunk EVENLY toward the
// floors — 25% CPU / 512 MB RAM / 1 GB disk per workload
// (RECOMMENDED, scaled to this pool) — one dimension at a time,
// largest workloads first, every cut audit-logged per workload and
// summarised on the standing record. Paid workloads would be exempt;
// none exist yet (Phase 7).

var (
	SettlerFloorCPU  = 25
	SettlerFloorRAM  = 512
	SettlerFloorDisk = 1024
)

// SettlePool runs the settler for one account (takes the write lock).
func (s *Service) SettlePool(accountID string) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	return s.settlePoolLocked(accountID)
}

func (s *Service) settlePoolLocked(accountID string) error {
	a, err := s.AccountByID(accountID)
	if err != nil {
		return err
	}
	pool, err := s.PoolFor(a)
	if err != nil {
		return err
	}
	if pool.FreeCPU >= 0 && pool.FreeRAMMB >= 0 && pool.FreeDiskMB >= 0 {
		return nil // nothing over the pool
	}
	ws, err := s.ListWorkloads(accountID)
	if err != nil {
		return err
	}
	type dim struct {
		name  string
		total int
		floor int
		get   func(w *Workload) int
		set   func(w *Workload, v int)
	}
	dims := []dim{
		{"cpu", pool.TotalCPU, SettlerFloorCPU,
			func(w *Workload) int { return w.CPUPercent }, func(w *Workload, v int) { w.CPUPercent = v }},
		{"ram", pool.TotalRAMMB, SettlerFloorRAM,
			func(w *Workload) int { return w.RAMMB }, func(w *Workload, v int) { w.RAMMB = v }},
		{"disk", pool.TotalDiskMB, SettlerFloorDisk,
			func(w *Workload) int { return w.DiskMB }, func(w *Workload, v int) { w.DiskMB = v }},
	}
	cuts := 0
	for _, d := range dims {
		for guard := 0; guard < 10000; guard++ {
			used := 0
			for i := range ws {
				c, r, dk := ws[i].Cost()
				switch d.name {
				case "cpu":
					used += c
				case "ram":
					used += r
				case "disk":
					used += dk
				}
			}
			excess := used - d.total
			if excess <= 0 {
				break
			}
			// Largest workload still above its floor takes the cut.
			// Phase 7: paid workloads are exempt (Plan v2 §4 COPIED)
			// — they also contribute 0 to `used` via Cost().
			var target *Workload
			for i := range ws {
				if ws[i].Paid {
					continue
				}
				if d.get(&ws[i]) > d.floor && (target == nil || d.get(&ws[i]) > d.get(target)) {
					target = &ws[i]
				}
			}
			if target == nil {
				break // everything is at the floor and still over: nothing more the settler may take
			}
			mult := 1
			if target.Kind == "vm" {
				mult = VMCostMultiplier
			}
			delta := (excess + mult - 1) / mult // requested units that free `excess` cost units
			if maxCut := d.get(target) - d.floor; delta > maxCut {
				delta = maxCut
			}
			if delta <= 0 {
				break
			}
			old := d.get(target)
			d.set(target, old-delta)
			if _, err := s.store.exec(
				`UPDATE workloads SET cpu_percent=?, ram_mb=?, disk_mb=?, updated_at=? WHERE id=?`,
				target.CPUPercent, target.RAMMB, target.DiskMB, fmtT(s.clock.Now()), target.ID); err != nil {
				return err
			}
			s.audit(accountID, "system", "pool.allowance_cut",
				fmt.Sprintf("%s %s: %s %d -> %d (pool shrank)", target.Kind, target.Name, d.name, old, old-delta))
			cuts++
		}
	}
	if cuts > 0 {
		_, _ = s.store.exec(
			`INSERT INTO standing_entries(account_id, kind, reason, created_at) VALUES(?,?,?,?)`,
			accountID, "note", fmt.Sprintf("allowance cut: %d workload size reduction(s) after the pool shrank", cuts), fmtT(s.clock.Now()))
	}
	return nil
}

// ---------- Resource Store (Plan v2 §11) ----------
// Permanent pool increases bought with Credits. Prices are the
// v2-rescaled table (RECOMMENDED): +50% CPU 75 Cr, +512 MB RAM
// 52 Cr, +5 GB disk 42 Cr, rising 10% per repeat purchase of the
// same item (rounded up). The plan lets the curve be the ceiling;
// the caps below are the implementation's RECOMMENDED hard stops
// (admin-tunable service fields in spirit — constants here).

type StoreItem struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	CPUPercent   int    `json:"cpu_percent"`
	RAMMB        int    `json:"ram_mb"`
	DiskMB       int    `json:"disk_mb"`
	BasePrice    int64  `json:"base_price_credits"`
	Cap          int    `json:"cap_purchases"`
	Purchased    int    `json:"purchased"`
	CurrentPrice int64  `json:"current_price_credits"`
	NextPrice    int64  `json:"next_price_credits"`
	AtCap        bool   `json:"at_cap"`
}

var storeCatalogue = []StoreItem{
	{ID: "cpu-50", Name: "+50% CPU (half a core)", CPUPercent: 50, BasePrice: 75, Cap: 6},
	{ID: "ram-512", Name: "+512 MB RAM", RAMMB: 512, BasePrice: 52, Cap: 8},
	{ID: "disk-5g", Name: "+5 GB storage", DiskMB: 5120, BasePrice: 42, Cap: 10},
}

func storeItemByID(id string) (StoreItem, bool) {
	for _, it := range storeCatalogue {
		if it.ID == id {
			return it, true
		}
	}
	return StoreItem{}, false
}

// storePriceAt is the price of the (step+1)-th purchase of an item:
// base * 1.1^step, rounded up (Plan v2 §11 RECOMMENDED curve).
func storePriceAt(base int64, step int) int64 {
	return int64(math.Ceil(float64(base) * math.Pow(1.1, float64(step))))
}

type StorePurchase struct {
	ID        string    `json:"id"`
	AccountID string    `json:"-"`
	ItemID    string    `json:"item_id"`
	Step      int       `json:"step"`
	Price     int64     `json:"price_credits"`
	CreatedAt time.Time `json:"created_at"`
}

func (s *Service) storePurchases(accountID string) ([]StorePurchase, error) {
	rows, err := s.store.query(
		`SELECT id, item_id, step, price, created_at FROM store_purchases WHERE account_id=? ORDER BY created_at, step`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []StorePurchase
	for rows.Next() {
		var p StorePurchase
		var ca string
		if err := rows.Scan(&p.ID, &p.ItemID, &p.Step, &p.Price, &ca); err != nil {
			return nil, err
		}
		p.AccountID = accountID
		p.CreatedAt = parseT(ca)
		out = append(out, p)
	}
	return out, rows.Err()
}

// storePurchasesSum totals the permanent pool a store history adds.
func (s *Service) storePurchasesSum(accountID string) (cpu, ramMB, diskMB int, err error) {
	ps, err := s.storePurchases(accountID)
	if err != nil {
		return 0, 0, 0, err
	}
	for _, p := range ps {
		if it, ok := s.storeItemDB(p.ItemID); ok {
			cpu += it.CPUPercent
			ramMB += it.RAMMB
			diskMB += it.DiskMB
		}
	}
	return cpu, ramMB, diskMB, nil
}

// StoreState returns the catalogue with this account's step, current
// and next prices, caps, and full purchase history.
func (s *Service) StoreState(accountID string) ([]StoreItem, []StorePurchase, error) {
	ps, err := s.storePurchases(accountID)
	if err != nil {
		return nil, nil, err
	}
	counts := map[string]int{}
	for _, p := range ps {
		counts[p.ItemID]++
	}
	items := make([]StoreItem, 0, 3)
	for _, it := range s.listStoreItems() {
		it.Purchased = counts[it.ID]
		it.CurrentPrice = s.storePrice(it.BasePrice, it.Purchased)
		it.NextPrice = s.storePrice(it.BasePrice, it.Purchased+1)
		it.AtCap = it.Purchased >= it.Cap
		items = append(items, it)
	}
	if ps == nil {
		ps = []StorePurchase{}
	}
	return items, ps, nil
}

// BuyStoreItem spends Credits and records the permanent pool increase
// in ONE write-locked operation: if the spend fails, no purchase row
// exists and the pool is unchanged (atomicity is by construction —
// the pool is derived from purchase rows). Replaying the idempotency
// key returns the original purchase without a second spend.
func (s *Service) BuyStoreItem(a *Account, itemID, idemKey string) (*StorePurchase, bool, error) {
	it, ok := s.storeItemDB(itemID)
	if !ok {
		return nil, false, fmt.Errorf("%w: unknown store item %q", ErrValidation, itemID)
	}
	if idemKey == "" || len(idemKey) > 128 {
		return nil, false, fmt.Errorf("%w: idempotency_key required (max 128)", ErrValidation)
	}
	if err := s.requireNotSuspended(a.ID); err != nil {
		return nil, false, err
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	// Idempotent replay? The purchase row's id is derived from the
	// idempotency key, so a replay finds the original purchase
	// without a second spend (the ledger entry carries the same key
	// and would also refuse a double-apply).
	purchaseID := claimRowID("store", a.ID, idemKey)
	if existing, err := s.storePurchaseByID(purchaseID); err == nil && existing != nil {
		return existing, true, nil
	}
	ps, err := s.storePurchases(a.ID)
	if err != nil {
		return nil, false, err
	}
	step := 0
	for _, p := range ps {
		if p.ItemID == itemID {
			step++
		}
	}
	if step >= it.Cap {
		return nil, false, fmt.Errorf("%w: %s is capped at %d purchases", ErrStoreCap, it.Name, it.Cap)
	}
	price := s.storePrice(it.BasePrice, step)
	if _, _, err := s.ledgerPostLocked(a.ID, a.ID, "credits", -price,
		fmt.Sprintf("resource store %s (purchase %d)", it.ID, step+1), idemKey); err != nil {
		return nil, false, err // spend failed -> NO purchase row, pool unchanged
	}
	now := s.clock.Now()
	p := &StorePurchase{ID: purchaseID, AccountID: a.ID, ItemID: itemID, Step: step, Price: price, CreatedAt: now}
	if _, err := s.store.exec(
		`INSERT INTO store_purchases(id, account_id, item_id, step, price, created_at) VALUES(?,?,?,?,?,?)`,
		p.ID, p.AccountID, p.ItemID, p.Step, p.Price, fmtT(now)); err != nil {
		return nil, false, err
	}
	s.audit(a.ID, a.ID, "store.purchase",
		fmt.Sprintf("%s purchase %d for %d credits (next price %d)", it.ID, step+1, price, s.storePrice(it.BasePrice, step+1)))
	return p, false, nil
}

func (s *Service) storePurchaseByID(id string) (*StorePurchase, error) {
	var p StorePurchase
	var ca string
	err := s.store.queryRow(
		`SELECT id, item_id, step, price, created_at FROM store_purchases WHERE id=?`, id).
		Scan(&p.ID, &p.ItemID, &p.Step, &p.Price, &ca)
	if err != nil {
		return nil, err
	}
	p.CreatedAt = parseT(ca)
	return &p, nil
}

// claimRowID derives a stable row id from an idempotency key so
// replays find the original row without a schema column for the key.
func claimRowID(kind, accountID, key string) string {
	sum := sha256.Sum256([]byte(kind + "|" + accountID + "|" + key))
	return hex.EncodeToString(sum[:16])
}

// ---------- cash membership path (FAKE provider) ----------
// Plan v2 §11 cash option + §12 rail 5: Plus EUR 3 / Premium EUR 5
// per month via Stripe — the rail Zaleris does not offer. No payment
// account exists yet (owner gate, Plan v2 §15 Phase 7 is the real
// money phase), so this phase implements the FLOW behind the
// PaymentProvider interface with a fake provider: checkout creation,
// a signed completion callback, and the membership grant on success.
// No real money moves and the provider says so in its name.

type PaymentProvider interface {
	Name() string
	// CreateCheckout starts a checkout for a membership purchase and
	// returns the provider reference the callback will carry.
	CreateCheckout(accountID, tier string, amountEURCents int64) (ref string, err error)
	// CreateTopupCheckout starts a checkout for a Funds top-up
	// (Phase 7) and returns the provider reference the webhook will
	// carry. Same provider, second checkout kind.
	CreateTopupCheckout(accountID string, amountEURCents int64) (ref string, err error)
	// VerifyCallback authenticates a completion callback payload.
	VerifyCallback(ref string, payload []byte, signature string) bool
}

// FakePaymentProvider is a Stripe-SHAPED fake: HMAC-signed callbacks,
// deterministic refs, no network, no money. NOT a payment processor.
type FakePaymentProvider struct{ Secret string }

func (f FakePaymentProvider) Name() string { return "fake-stripe (no real payments)" }

func (f FakePaymentProvider) secret() string {
	if f.Secret != "" {
		return f.Secret
	}
	return DefaultClaimSecret
}

func (f FakePaymentProvider) CreateCheckout(accountID, tier string, amountEURCents int64) (string, error) {
	sum := sha256.Sum256([]byte(fmt.Sprintf("fake-checkout|%s|%s|%d|%d", accountID, tier, amountEURCents, time.Now().UnixNano())))
	return "fakechk_" + hex.EncodeToString(sum[:12]), nil
}

// CreateTopupCheckout is the Phase 7 Funds top-up checkout: same
// fake provider, a distinct ref prefix so a top-up ref can never be
// confused with a membership checkout ref.
func (f FakePaymentProvider) CreateTopupCheckout(accountID string, amountEURCents int64) (string, error) {
	sum := sha256.Sum256([]byte(fmt.Sprintf("fake-topup|%s|%d|%d", accountID, amountEURCents, time.Now().UnixNano())))
	return "faketopup_" + hex.EncodeToString(sum[:12]), nil
}

func (f FakePaymentProvider) Sign(ref string, payload []byte) string {
	mac := hmac.New(sha256.New, []byte(f.secret()))
	mac.Write([]byte(ref + "|"))
	mac.Write(payload)
	return hex.EncodeToString(mac.Sum(nil))
}

func (f FakePaymentProvider) VerifyCallback(ref string, payload []byte, signature string) bool {
	return hmac.Equal([]byte(f.Sign(ref, payload)), []byte(signature))
}

// CheckoutMembershipCash starts a fake-provider checkout. The pending
// purchase is a claims row (type membership_cash) so it is auditable
// before it can pay — the same "a claim exists as a row before it
// can pay" rule as Plan v2 §14.
func (s *Service) CheckoutMembershipCash(a *Account, tier string) (ref string, amountEURCents int64, err error) {
	price, ok := s.priceEUR(tier)
	if !ok {
		return "", 0, fmt.Errorf("%w: tier must be plus|premium", ErrValidation)
	}
	if s.Payments == nil {
		return "", 0, errors.New("no payment provider configured")
	}
	ref, err = s.Payments.CreateCheckout(a.ID, tier, price)
	if err != nil {
		return "", 0, err
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	now := s.clock.Now()
	if _, err := s.store.exec(
		`INSERT INTO claims(id, account_id, type, provider_ref, state, amount, currency, detail, created_at) VALUES(?,?,?,?,?,?,?,?,?)`,
		claimRowID("cash", a.ID, ref), a.ID, "membership_cash", ref, "pending", price, "funds",
		"FAKE provider checkout for "+tier+" — no real money moves", fmtT(now)); err != nil {
		return "", 0, err
	}
	s.audit(a.ID, a.ID, "membership.cash_checkout_started",
		fmt.Sprintf("%s via %s, ref %s, %d EUR cents (FAKE)", tier, s.Payments.Name(), ref, price))
	return ref, price, nil
}

// CompleteMembershipCash is the provider callback: signature-verified
// and idempotent. On success the membership is granted with source
// "cash_fake" so nobody can mistake it for a real Stripe payment.
func (s *Service) CompleteMembershipCash(ref string, payload []byte, signature string) (*MembershipStatus, bool, error) {
	if s.Payments == nil || !s.Payments.VerifyCallback(ref, payload, signature) {
		return nil, false, fmt.Errorf("%w: bad provider signature", ErrClaimToken)
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	var claimID, accountID, state, detail string
	var amount int64
	err := s.store.queryRow(
		`SELECT id, account_id, state, amount, detail FROM claims WHERE type='membership_cash' AND provider_ref=?`, ref).
		Scan(&claimID, &accountID, &state, &amount, &detail)
	if err != nil {
		return nil, false, ErrNotFound
	}
	a, err := s.AccountByID(accountID)
	if err != nil {
		return nil, false, err
	}
	if state == "paid" {
		return s.membershipStatusLocked(a), true, nil // idempotent replay
	}
	// The tier rides in the detail's checkout note; recover it from
	// the audit-free source of truth: the checkout row's detail was
	// written by us as "FAKE provider checkout for <tier> — ...".
	tier := ""
	fmt.Sscanf(detail, "FAKE provider checkout for %s", &tier)
	if tier != "plus" && tier != "premium" {
		return nil, false, fmt.Errorf("%w: checkout row carries no tier", ErrValidation)
	}
	now := s.clock.Now()
	ends := now.Add(time.Duration(s.cfgI("membership.days", MembershipDays)) * 24 * time.Hour)
	if a.Tier == tier && a.MembershipEndsAt != nil && a.MembershipEndsAt.After(now) {
		ends = a.MembershipEndsAt.Add(time.Duration(s.cfgI("membership.days", MembershipDays)) * 24 * time.Hour)
	}
	if _, err := s.store.exec(
		`UPDATE accounts SET tier=?, membership_source='cash_fake', membership_starts_at=?, membership_ends_at=? WHERE id=?`,
		tier, fmtT(now), fmtT(ends), accountID); err != nil {
		return nil, false, err
	}
	if _, err := s.store.exec(`UPDATE claims SET state='paid', paid_at=? WHERE id=?`, fmtT(now), claimID); err != nil {
		return nil, false, err
	}
	s.audit(accountID, "fake-payment-provider", "membership.cash_granted",
		fmt.Sprintf("%s granted via FAKE provider callback ref %s (%d EUR cents, no real money)", tier, ref, amount))
	fresh, err := s.AccountByID(accountID)
	if err != nil {
		return nil, false, err
	}
	return s.membershipStatusLocked(fresh), false, nil
}
