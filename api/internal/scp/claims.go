package scp

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

// ---------- Phase 6: claim centre (Plan v2 §10) ----------
// Every earning path is a claim: a user action the platform verifies
// SERVER-SIDE before any ledger entry is written. Nothing is credited
// on the browser's word. There are NO surveys anywhere (owner
// DECIDED): the paths are sponsored links, the daily claim, Discord
// (link bonus lives in Phase 1; boosts here) and invites/referrals.
//
// Providers are interfaces with FAKE implementations: the sponsored
// link network and the Discord bot do not exist yet (owner supplies
// the real accounts later). The verification machinery — single-use
// tokens, HMAC signatures, expiry, minimum trip time, daily caps,
// idempotency, reversals — is real and tested against the fakes.

const (
	// DefaultClaimSecret is the DEV HMAC key. Production sets
	// SCP_CLAIM_SECRET; a claim verified under the dev key is a
	// test claim, never a real provider event.
	DefaultClaimSecret          = "dev-claim-secret-change-me"
	DefaultLinkDailyCap         = 10 // Plan v2 §7/§10 RECOMMENDED
	DefaultLinkMinTrip          = 30 * time.Second
	DefaultLinkTokenTTL         = 2 * time.Hour
	DefaultFraudSignalThreshold = 3
	DefaultFraudSignalWindow    = 24 * time.Hour
	DefaultOffenceWindow        = 30 * 24 * time.Hour // Plan v2 §8 ladder window
	DefaultLevel2Duration       = 24 * time.Hour      // Plan v2 §8 level 2
	DefaultInviteRetention      = 7 * 24 * time.Hour  // Plan v2 §10 RECOMMENDED hold

	LinkRewardTokens  = 1   // Plan v2 §10 RECOMMENDED: 1 Token per verified completion
	DailyClaimTokens  = 1   // Plan v2 §10 RECOMMENDED
	StreakBonusEvery  = 7   // every 7th consecutive day…
	StreakBonusTokens = 5   // …pays +5 Tokens (Plan v2 §10 RECOMMENDED)
	BoostTokens       = 500 // DECIDED (owner): 500 Tokens per Discord server boost
	InviteCredits     = 25  // Plan v2 §10 RECOMMENDED: 25 Credits per retained invite
)

// BoostReversalWindow: a boost removed within 14 days of payment is
// reversed as a compensating entry (Plan v2 §10 RECOMMENDED).
const BoostReversalWindow = 14 * 24 * time.Hour

type Claim struct {
	ID          string     `json:"id"`
	AccountID   string     `json:"-"`
	Type        string     `json:"type"` // daily | link | boost | invite | streak | membership_cash
	ProviderRef string     `json:"provider_ref,omitempty"`
	State       string     `json:"state"` // pending | paid | reversed | rejected
	Amount      int64      `json:"amount"`
	Currency    string     `json:"currency"`
	Detail      string     `json:"detail,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	PaidAt      *time.Time `json:"paid_at,omitempty"`
	ReversedAt  *time.Time `json:"reversed_at,omitempty"`
}

func (s *Service) insertClaim(c *Claim) error {
	paid, rev := "", ""
	if c.PaidAt != nil {
		paid = fmtT(*c.PaidAt)
	}
	if c.ReversedAt != nil {
		rev = fmtT(*c.ReversedAt)
	}
	_, err := s.store.exec(
		`INSERT INTO claims(id, account_id, type, provider_ref, state, amount, currency, detail, created_at, paid_at, reversed_at)
		 VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		c.ID, c.AccountID, c.Type, c.ProviderRef, c.State, c.Amount, c.Currency, c.Detail, fmtT(c.CreatedAt), paid, rev)
	return err
}

func scanClaim(r scanner) (*Claim, error) {
	var c Claim
	var ca, pa, ra string
	if err := r.Scan(&c.ID, &c.AccountID, &c.Type, &c.ProviderRef, &c.State, &c.Amount, &c.Currency, &c.Detail, &ca, &pa, &ra); err != nil {
		return nil, err
	}
	c.CreatedAt = parseT(ca)
	if pa != "" {
		t := parseT(pa)
		c.PaidAt = &t
	}
	if ra != "" {
		t := parseT(ra)
		c.ReversedAt = &t
	}
	return &c, nil
}

const claimCols = `id, account_id, type, provider_ref, state, amount, currency, detail, created_at, paid_at, reversed_at`

func (s *Service) claimByID(id string) (*Claim, error) {
	return scanClaim(s.store.queryRow(`SELECT `+claimCols+` FROM claims WHERE id=?`, id))
}

func (s *Service) claimByRef(typ, ref string) (*Claim, error) {
	return scanClaim(s.store.queryRow(`SELECT `+claimCols+` FROM claims WHERE type=? AND provider_ref=?`, typ, ref))
}

func (s *Service) ClaimsFor(accountID string, limit int) ([]Claim, error) {
	rows, err := s.store.query(
		`SELECT `+claimCols+` FROM claims WHERE account_id=? ORDER BY created_at DESC LIMIT ?`, accountID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Claim
	for rows.Next() {
		c, err := scanClaim(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

func (s *Service) countClaimsToday(accountID, typ string) (int, error) {
	day := s.clock.Now().UTC().Format("2006-01-02")
	var n int
	err := s.store.queryRow(
		`SELECT COUNT(*) FROM claims WHERE account_id=? AND type=? AND state='paid' AND substr(created_at,1,10)=?`,
		accountID, typ, day).Scan(&n)
	return n, err
}

// ---------- daily claim ----------

type DailyClaimResult struct {
	Amount  int64  `json:"amount"`
	Bonus   int64  `json:"bonus"`
	Streak  int    `json:"streak"`
	ClaimID string `json:"claim_id"`
}

// dailyStreak counts consecutive UTC days with a paid daily claim,
// ending today (if claimed) or yesterday.
func (s *Service) dailyStreak(accountID string) (int, bool, error) {
	rows, err := s.store.query(
		`SELECT DISTINCT substr(created_at,1,10) FROM claims WHERE account_id=? AND type='daily' AND state='paid' ORDER BY 1 DESC LIMIT 400`, accountID)
	if err != nil {
		return 0, false, err
	}
	defer rows.Close()
	days := map[string]bool{}
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			return 0, false, err
		}
		days[d] = true
	}
	if err := rows.Err(); err != nil {
		return 0, false, err
	}
	now := s.clock.Now().UTC()
	claimedToday := days[now.Format("2006-01-02")]
	cursor := now
	if !claimedToday {
		cursor = now.AddDate(0, 0, -1)
	}
	streak := 0
	for days[cursor.Format("2006-01-02")] {
		streak++
		cursor = cursor.AddDate(0, 0, -1)
	}
	return streak, claimedToday, nil
}

// ClaimDaily pays the daily login claim: 1 Token, once per UTC day,
// idempotent by construction (the claim row for the day IS the
// guard), plus the +5 streak bonus on every 7th consecutive day.
func (s *Service) ClaimDaily(a *Account) (*DailyClaimResult, bool, error) {
	if err := s.requireNotSuspended(a.ID); err != nil {
		return nil, false, err
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	day := s.clock.Now().UTC().Format("2006-01-02")
	id := claimRowID("daily", a.ID, day)
	if existing, err := s.claimByID(id); err == nil && existing != nil && existing.State == "paid" {
		streak, _, _ := s.dailyStreak(a.ID)
		return &DailyClaimResult{Amount: existing.Amount, Streak: streak, ClaimID: id}, true, nil
	}
	now := s.clock.Now()
	if _, _, err := s.ledgerPostLocked(a.ID, a.ID, "tokens", s.cfgI("rewards.daily_tokens", DailyClaimTokens),
		"daily claim", "claim-daily-"+a.ID+"-"+day); err != nil {
		return nil, false, err
	}
	c := &Claim{ID: id, AccountID: a.ID, Type: "daily", ProviderRef: day, State: "paid",
		Amount: s.cfgI("rewards.daily_tokens", DailyClaimTokens), Currency: "tokens", CreatedAt: now, PaidAt: &now}
	if err := s.insertClaim(c); err != nil {
		return nil, false, err
	}
	streak, _, err := s.dailyStreak(a.ID)
	if err != nil {
		return nil, false, err
	}
	res := &DailyClaimResult{Amount: s.cfgI("rewards.daily_tokens", DailyClaimTokens), Streak: streak, ClaimID: id}
	if streak > 0 && streak%int(s.cfgI("rewards.streak_every", StreakBonusEvery)) == 0 {
		if _, _, err := s.ledgerPostLocked(a.ID, a.ID, "tokens", s.cfgI("rewards.streak_bonus_tokens", StreakBonusTokens),
			fmt.Sprintf("daily claim streak bonus (%d days)", streak), "claim-streak-"+a.ID+"-"+day); err != nil {
			return nil, false, err
		}
		bc := &Claim{ID: claimRowID("streak", a.ID, day), AccountID: a.ID, Type: "streak", ProviderRef: day,
			State: "paid", Amount: s.cfgI("rewards.streak_bonus_tokens", StreakBonusTokens), Currency: "tokens",
			Detail: fmt.Sprintf("%d-day streak bonus", streak), CreatedAt: now, PaidAt: &now}
		if err := s.insertClaim(bc); err != nil {
			return nil, false, err
		}
		res.Bonus = s.cfgI("rewards.streak_bonus_tokens", StreakBonusTokens)
	}
	s.audit(a.ID, a.ID, "claim.daily", fmt.Sprintf("+%d token(s), streak %d", res.Amount+res.Bonus, streak))
	return res, false, nil
}

// ---------- sponsored links (FAKE provider, real verification) ----------
// Flow: the panel asks StartLinkClaim for a per-user claim link; the
// user goes out to the (fake) link network and comes back through
// CompleteLinkClaim with the single-use token. The token is stored
// HASHED, expires, enforces a minimum trip time, and pays exactly
// once. Forged / expired / replayed tokens are claim-fraud signals
// (see enforcement.go) — they never pay.

type LinkClaimStart struct {
	Token     string    `json:"token"`
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expires_at"`
	Reward    int64     `json:"reward_tokens"`
	Provider  string    `json:"provider"`
}

func (s *Service) StartLinkClaim(a *Account) (*LinkClaimStart, error) {
	if err := s.requireNotSuspended(a.ID); err != nil {
		return nil, err
	}
	done, err := s.countClaimsToday(a.ID, "link")
	if err != nil {
		return nil, err
	}
	if done >= s.LinkDailyCap {
		return nil, fmt.Errorf("%w: %d sponsored links already rewarded today", ErrClaimCap, s.LinkDailyCap)
	}
	raw := newID() + newID()
	sum := sha256.Sum256([]byte(raw))
	now := s.clock.Now()
	exp := now.Add(s.LinkTokenTTL)
	if _, err := s.store.exec(
		`INSERT INTO claim_tokens(token_hash, account_id, created_at, expires_at) VALUES(?,?,?,?)`,
		hex.EncodeToString(sum[:]), a.ID, fmtT(now), fmtT(exp)); err != nil {
		return nil, err
	}
	s.audit(a.ID, a.ID, "claim.link_started", "sponsored link claim token issued (FAKE provider)")
	return &LinkClaimStart{
		Token: raw, URL: "/api/claims/link/complete?token=" + raw,
		ExpiresAt: exp, Reward: s.cfgI("rewards.link_tokens", LinkRewardTokens), Provider: "fake-link-network (no real provider)",
	}, nil
}

// CompleteLinkClaim is the provider completion callback. It is
// deliberately NOT session-authenticated: the single-use token is
// the credential, exactly like a real link network's postback.
func (s *Service) CompleteLinkClaim(rawToken string) (*Claim, error) {
	if len(rawToken) < 16 || len(rawToken) > 256 {
		return nil, ErrClaimToken
	}
	sum := sha256.Sum256([]byte(rawToken))
	hash := hex.EncodeToString(sum[:])
	var accountID, createdS, expiresS, usedS string
	err := s.store.queryRow(
		`SELECT account_id, created_at, expires_at, used_at FROM claim_tokens WHERE token_hash=?`, hash).
		Scan(&accountID, &createdS, &expiresS, &usedS)
	if err != nil {
		// Forged token: no account can be attributed, so the signal
		// lands in the global audit only.
		s.audit("", "provider", "claim.link_forged_token", "completion attempted with an unknown token")
		return nil, ErrClaimToken
	}
	now := s.clock.Now()
	fraud := func(why string) (*Claim, error) {
		_ = s.RecordClaimFraudSignal(accountID, "sponsored link: "+why)
		return nil, fmt.Errorf("%w: %s", ErrClaimToken, why)
	}
	if usedS != "" {
		return fraud("token replayed")
	}
	if now.After(parseT(expiresS)) {
		return fraud("token expired")
	}
	if now.Sub(parseT(createdS)) < s.LinkMinTrip {
		return fraud("completed faster than the plausible minimum trip time")
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	// Re-check under the lock (a racing completion may have won).
	var used2 string
	if err := s.store.queryRow(`SELECT used_at FROM claim_tokens WHERE token_hash=?`, hash).Scan(&used2); err != nil {
		return nil, err
	}
	if used2 != "" {
		_ = s.recordClaimFraudSignalLocked(accountID, "sponsored link: token replayed")
		return nil, fmt.Errorf("%w: token replayed", ErrClaimToken)
	}
	done, err := s.countClaimsToday(accountID, "link")
	if err != nil {
		return nil, err
	}
	if done >= s.LinkDailyCap {
		return nil, fmt.Errorf("%w: %d sponsored links already rewarded today", ErrClaimCap, s.LinkDailyCap)
	}
	if _, err := s.store.exec(`UPDATE claim_tokens SET used_at=? WHERE token_hash=?`, fmtT(now), hash); err != nil {
		return nil, err
	}
	if _, _, err := s.ledgerPostLocked(accountID, "fake-link-network", "tokens", s.cfgI("rewards.link_tokens", LinkRewardTokens),
		"sponsored link completion", "claim-link-"+hash[:24]); err != nil {
		return nil, err
	}
	c := &Claim{ID: claimRowID("link", accountID, hash), AccountID: accountID, Type: "link",
		ProviderRef: hash[:16], State: "paid", Amount: s.cfgI("rewards.link_tokens", LinkRewardTokens), Currency: "tokens",
		Detail: "verified server-side (FAKE link network)", CreatedAt: now, PaidAt: &now}
	if err := s.insertClaim(c); err != nil {
		return nil, err
	}
	s.audit(accountID, "fake-link-network", "claim.link_paid", fmt.Sprintf("+%d token(s); %d/%d today", s.cfgI("rewards.link_tokens", LinkRewardTokens), done+1, s.LinkDailyCap))
	return c, nil
}

// ---------- Discord boost claims (bot-shaped, signed) ----------
// The future Discord bot reports boost events to these endpoints.
// Payloads are HMAC-signed with the claim secret; a boost pays 500
// Tokens exactly once per boost id, and a boost that ends within 14
// days is reversed as a compensating ledger entry (Plan v2 §10).

type BoostEvent struct {
	DiscordUsername string `json:"discord_username"`
	BoostID         string `json:"boost_id"`
	StartedAt       string `json:"started_at,omitempty"`
}

func (s *Service) signPayload(parts ...string) string {
	mac := hmac.New(sha256.New, []byte(s.claimSecret()))
	mac.Write([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *Service) claimSecret() string {
	if s.ClaimSecret != "" {
		return s.ClaimSecret
	}
	return DefaultClaimSecret
}

// SignBoostEvent produces the signature the Discord bot would send —
// exported so tests and the future bot integration share one scheme.
func (s *Service) SignBoostEvent(ev BoostEvent) string {
	return s.signPayload("boost", ev.DiscordUsername, ev.BoostID, ev.StartedAt)
}

func (s *Service) SignBoostEndEvent(ev BoostEvent) string {
	return s.signPayload("boost-end", ev.DiscordUsername, ev.BoostID, ev.StartedAt)
}

func (s *Service) accountByDiscord(username string) (*Account, error) {
	row := s.store.queryRow(`SELECT `+accountCols+` FROM accounts WHERE discord_username=?`, username)
	return scanAccount(row)
}

// RegisterBoost records a boost start and pays 500 Tokens once.
func (s *Service) RegisterBoost(ev BoostEvent, signature string) (*Claim, bool, error) {
	if !hmac.Equal([]byte(s.SignBoostEvent(ev)), []byte(signature)) {
		return nil, false, fmt.Errorf("%w: bad boost payload signature", ErrClaimToken)
	}
	if ev.BoostID == "" || len(ev.BoostID) > 128 || ev.DiscordUsername == "" {
		return nil, false, fmt.Errorf("%w: boost_id and discord_username required", ErrValidation)
	}
	a, err := s.accountByDiscord(ev.DiscordUsername)
	if err != nil {
		return nil, false, fmt.Errorf("%w: no linked account for that Discord username", ErrValidation)
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if existing, err := s.claimByRef("boost", ev.BoostID); err == nil && existing != nil {
		if existing.State == "paid" {
			return existing, true, nil // one claim per boost, ever
		}
		return nil, false, fmt.Errorf("%w: this boost was already claimed and reversed", ErrAlreadyClaimed)
	}
	now := s.clock.Now()
	if _, _, err := s.ledgerPostLocked(a.ID, "discord-bot", "tokens", s.cfgI("rewards.boost_tokens", BoostTokens),
		"discord server boost", "claim-boost-"+ev.BoostID); err != nil {
		return nil, false, err
	}
	c := &Claim{ID: claimRowID("boost", a.ID, ev.BoostID), AccountID: a.ID, Type: "boost",
		ProviderRef: ev.BoostID, State: "paid", Amount: s.cfgI("rewards.boost_tokens", BoostTokens), Currency: "tokens",
		Detail:    "boost by " + ev.DiscordUsername + " (signed bot payload; Discord integration is FAKE in dev)",
		CreatedAt: now, PaidAt: &now}
	if err := s.insertClaim(c); err != nil {
		return nil, false, err
	}
	s.audit(a.ID, "discord-bot", "claim.boost_paid", fmt.Sprintf("+%d tokens for boost %s", s.cfgI("rewards.boost_tokens", BoostTokens), ev.BoostID))
	return c, false, nil
}

// EndBoost records a boost ending. Inside the 14-day window the
// payment is reversed (compensating entry, may drive the balance
// negative — see ledgerPostLockedOpts); after the window the
// payment stands and the claim is simply annotated.
func (s *Service) EndBoost(ev BoostEvent, signature string) (*Claim, bool, error) {
	if !hmac.Equal([]byte(s.SignBoostEndEvent(ev)), []byte(signature)) {
		return nil, false, fmt.Errorf("%w: bad boost-end payload signature", ErrClaimToken)
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	c, err := s.claimByRef("boost", ev.BoostID)
	if err != nil || c == nil {
		return nil, false, ErrNotFound
	}
	if c.State == "reversed" {
		return c, false, nil
	}
	now := s.clock.Now()
	if c.PaidAt != nil && now.Sub(*c.PaidAt) < time.Duration(s.cfgI("boost.reversal_days", 14))*24*time.Hour {
		if _, _, err := s.ledgerPostLockedOpts(c.AccountID, "discord-bot", "tokens", -s.cfgI("rewards.boost_tokens", BoostTokens),
			"discord boost reversed (ended within 14 days)", "claim-boost-reversal-"+ev.BoostID, true); err != nil {
			return nil, false, err
		}
		if _, err := s.store.exec(`UPDATE claims SET state='reversed', reversed_at=? WHERE id=?`, fmtT(now), c.ID); err != nil {
			return nil, false, err
		}
		_, _ = s.store.exec(
			`INSERT INTO standing_entries(account_id, kind, reason, created_at) VALUES(?,?,?,?)`,
			c.AccountID, "note", "boost payment reversed: boost ended within 14 days", fmtT(now))
		s.audit(c.AccountID, "discord-bot", "claim.boost_reversed", fmt.Sprintf("-%d tokens for boost %s", s.cfgI("rewards.boost_tokens", BoostTokens), ev.BoostID))
		c.State = "reversed"
		c.ReversedAt = &now
		return c, true, nil
	}
	s.audit(c.AccountID, "discord-bot", "claim.boost_ended_kept", "boost "+ev.BoostID+" ended after the 14-day window; payment stands")
	return c, false, nil
}

// ---------- invites / referrals (Plan v2 §10) ----------
// 25 Credits for an invite that RETAINS: the invited account must
// pass a 7-day retention hold. Reversal is the alt/merge take-back:
// a compensating entry, driven by an admin/system decision.

type Invite struct {
	ID        string     `json:"id"`
	InviterID string     `json:"inviter_id"`
	InvitedID string     `json:"invited_id"`
	State     string     `json:"state"` // pending | paid | reversed
	CreatedAt time.Time  `json:"created_at"`
	PaidAt    *time.Time `json:"paid_at,omitempty"`
}

func (s *Service) CreateInvite(a *Account, invitedUsername string) (*Invite, error) {
	invited, err := s.accountByUsername(invitedUsername)
	if err != nil {
		return nil, fmt.Errorf("%w: no such account", ErrValidation)
	}
	if invited.ID == a.ID {
		return nil, fmt.Errorf("%w: you cannot invite yourself", ErrValidation)
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	var n int
	if err := s.store.queryRow(
		`SELECT COUNT(*) FROM invites WHERE invited_id=? AND state IN ('pending','paid')`, invited.ID).Scan(&n); err != nil {
		return nil, err
	}
	if n > 0 {
		return nil, fmt.Errorf("%w: that account already has an invite", ErrAlreadyClaimed)
	}
	inv := &Invite{ID: newID(), InviterID: a.ID, InvitedID: invited.ID, State: "pending", CreatedAt: s.clock.Now()}
	if _, err := s.store.exec(
		`INSERT INTO invites(id, inviter_id, invited_id, state, created_at) VALUES(?,?,?,?,?)`,
		inv.ID, inv.InviterID, inv.InvitedID, inv.State, fmtT(inv.CreatedAt)); err != nil {
		return nil, err
	}
	s.audit(a.ID, a.ID, "invite.created", "invited "+invitedUsername+" (pays "+fmt.Sprint(s.cfgI("rewards.invite_credits", InviteCredits))+" credits after the retention hold)")
	return inv, nil
}

func (s *Service) InvitesFor(accountID string) ([]Invite, error) {
	rows, err := s.store.query(
		`SELECT id, inviter_id, invited_id, state, created_at, paid_at FROM invites WHERE inviter_id=? ORDER BY created_at DESC`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Invite
	for rows.Next() {
		var inv Invite
		var ca, pa string
		if err := rows.Scan(&inv.ID, &inv.InviterID, &inv.InvitedID, &inv.State, &ca, &pa); err != nil {
			return nil, err
		}
		inv.CreatedAt = parseT(ca)
		if pa != "" {
			t := parseT(pa)
			inv.PaidAt = &t
		}
		out = append(out, inv)
	}
	return out, rows.Err()
}

// SettleInvites pays every pending invite whose retention hold has
// passed (invited account created at least InviteRetention ago and
// still in good standing). Returns how many were paid.
func (s *Service) SettleInvites() (int, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	rows, err := s.store.query(`SELECT id, inviter_id, invited_id, created_at FROM invites WHERE state='pending'`)
	if err != nil {
		return 0, err
	}
	type pend struct{ id, inviter, invited string }
	var list []pend
	for rows.Next() {
		var p pend
		var ca string
		if err := rows.Scan(&p.id, &p.inviter, &p.invited, &ca); err != nil {
			rows.Close()
			return 0, err
		}
		list = append(list, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	paid := 0
	now := s.clock.Now()
	for _, p := range list {
		invited, err := s.AccountByID(p.invited)
		if err != nil {
			continue
		}
		if now.Sub(invited.CreatedAt) < s.InviteRetention {
			continue // retention hold still running
		}
		if invited.ReviewState == "terminated" {
			continue // alt/terminated accounts never retain
		}
		if _, _, err := s.ledgerPostLocked(p.inviter, "system", "credits", s.cfgI("rewards.invite_credits", InviteCredits),
			"invite retained", "claim-invite-"+p.id); err != nil {
			return paid, err
		}
		if _, err := s.store.exec(`UPDATE invites SET state='paid', paid_at=? WHERE id=?`, fmtT(now), p.id); err != nil {
			return paid, err
		}
		c := &Claim{ID: claimRowID("invite", p.inviter, p.id), AccountID: p.inviter, Type: "invite",
			ProviderRef: p.id, State: "paid", Amount: s.cfgI("rewards.invite_credits", InviteCredits), Currency: "credits",
			Detail: "invite passed the retention hold", CreatedAt: now, PaidAt: &now}
		if err := s.insertClaim(c); err != nil {
			return paid, err
		}
		s.audit(p.inviter, "system", "claim.invite_paid", fmt.Sprintf("+%d credits (invite %s retained)", s.cfgI("rewards.invite_credits", InviteCredits), p.id))
		paid++
	}
	return paid, nil
}

// ReverseInvite is the alt/merge take-back for a paid invite.
func (s *Service) ReverseInvite(actorID, inviteID string) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	var inviter, state string
	err := s.store.queryRow(`SELECT inviter_id, state FROM invites WHERE id=?`, inviteID).Scan(&inviter, &state)
	if err != nil {
		return ErrNotFound
	}
	if state != "paid" {
		return fmt.Errorf("%w: only a paid invite can be reversed", ErrValidation)
	}
	if _, _, err := s.ledgerPostLockedOpts(inviter, actorID, "credits", -s.cfgI("rewards.invite_credits", InviteCredits),
		"invite reversed (alt/merge take-back)", "claim-invite-reversal-"+inviteID, true); err != nil {
		return err
	}
	if _, err := s.store.exec(`UPDATE invites SET state='reversed' WHERE id=?`, inviteID); err != nil {
		return err
	}
	_, _ = s.store.exec(`UPDATE claims SET state='reversed', reversed_at=? WHERE provider_ref=? AND type='invite'`,
		fmtT(s.clock.Now()), inviteID)
	s.audit(inviter, actorID, "claim.invite_reversed", fmt.Sprintf("-%d credits (invite %s)", s.cfgI("rewards.invite_credits", InviteCredits), inviteID))
	return nil
}

// ---------- claim centre read model + banners ----------

type ClaimCentreState struct {
	DiscordLinked  bool    `json:"discord_linked"`
	DailyClaimed   bool    `json:"daily_claimed_today"`
	DailyStreak    int     `json:"daily_streak"`
	LinksToday     int     `json:"links_today"`
	LinksCap       int     `json:"links_cap"`
	LinkReward     int64   `json:"link_reward_tokens"`
	BoostsActive   int     `json:"boosts_active"`
	BoostTokens    int64   `json:"boost_tokens"`
	InvitesPending int     `json:"invites_pending"`
	InvitesPaid    int     `json:"invites_paid"`
	Claims         []Claim `json:"claims"`
}

func (s *Service) ClaimCentre(accountID string) (*ClaimCentreState, error) {
	// Lazy settlement of invite retentions on read.
	_, _ = s.SettleInvites()
	a, err := s.AccountByID(accountID)
	if err != nil {
		return nil, err
	}
	streak, claimedToday, err := s.dailyStreak(accountID)
	if err != nil {
		return nil, err
	}
	links, err := s.countClaimsToday(accountID, "link")
	if err != nil {
		return nil, err
	}
	claims, err := s.ClaimsFor(accountID, 50)
	if err != nil {
		return nil, err
	}
	if claims == nil {
		claims = []Claim{}
	}
	st := &ClaimCentreState{
		DiscordLinked: a.DiscordLinked, DailyClaimed: claimedToday, DailyStreak: streak,
		LinksToday: links, LinksCap: s.LinkDailyCap, LinkReward: s.cfgI("rewards.link_tokens", LinkRewardTokens),
		BoostTokens: s.cfgI("rewards.boost_tokens", BoostTokens), Claims: claims,
	}
	for _, c := range claims {
		if c.Type == "boost" && c.State == "paid" {
			st.BoostsActive++
		}
	}
	if invs, err := s.InvitesFor(accountID); err == nil {
		for _, inv := range invs {
			switch inv.State {
			case "pending":
				st.InvitesPending++
			case "paid":
				st.InvitesPaid++
			}
		}
	}
	return st, nil
}

// BannerSlot is one ad placement. Ads fund the platform and are
// never a claim (Plan v2 §10/§12). Premium removes them; Plus keeps
// only the start/waiting surface (Plan v2 §11).
type BannerSlot struct {
	Slot     string `json:"slot"` // dashboard | start
	Provider string `json:"provider"`
	Headline string `json:"headline"`
	Body     string `json:"body"`
	Label    string `json:"label"` // honest "Advertisement" label
}

// DefaultBannerSlots returns the house config with the FAKE provider
// creative — no ad network account exists yet (owner gate).
func DefaultBannerSlots() []BannerSlot {
	return []BannerSlot{
		{Slot: "dashboard", Provider: "fake-house-ads (no real ad network)",
			Headline: "Your banner here", Body: "House slot — a real ad network creative replaces this when the operator connects one.",
			Label: "Advertisement"},
		{Slot: "start", Provider: "fake-house-ads (no real ad network)",
			Headline: "While your server starts…", Body: "Waiting-surface slot — the start/queue page carries this banner; it never blocks a start.",
			Label: "Advertisement"},
	}
}

// BannersFor returns the banner slots an account's tier sees.
func (s *Service) BannersFor(a *Account) []BannerSlot {
	switch TierPriority(a.Tier) {
	case 2: // premium: no ads anywhere (Plan v2 §11)
		return []BannerSlot{}
	case 1: // plus: waiting-page ads only
		var out []BannerSlot
		for _, b := range s.Banners {
			if b.Slot == "start" {
				out = append(out, b)
			}
		}
		return out
	default:
		return s.Banners
	}
}
