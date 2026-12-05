package scp

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

// ---------- on-the-spot sponsored-link minting (hardening) ----------
// Owner order: NO pre-generated or shareable links. A claim link
// exists only because a signed-in user clicked an offer just now:
// the server mints a unique single-use token bound to that account
// and provider, with a lifetime of minutes. Completion arrives via
// the provider callback (signed providers) or the fake provider's
// completion endpoint; either way the token state machine
// (minted -> used, exactly once, transactionally under writeMu) is
// the anti-fraud core, and every forgery / replay / expiry is a
// claim-fraud signal.

type MintedLink struct {
	Token     string    `json:"token"`
	URL       string    `json:"url"`
	Provider  string    `json:"provider_id"`
	Reward    int64     `json:"reward_tokens"`
	ExpiresAt time.Time `json:"expires_at"`
}

func (s *Service) effectiveLinkCap(p *LinkProvider) int {
	if p != nil && p.DailyCap > 0 {
		return p.DailyCap
	}
	return int(s.cfgI("claims.link_daily_cap", DefaultLinkDailyCap))
}

func (s *Service) effectivePayout(p *LinkProvider) int64 {
	if p != nil && p.PayoutTokens > 0 {
		return p.PayoutTokens
	}
	return s.cfgI("rewards.link_tokens", LinkRewardTokens)
}

// MintClaimLink mints a fresh single-use claim link for a provider.
func (s *Service) MintClaimLink(a *Account, providerID string) (*MintedLink, error) {
	s.ensureHarden()
	if err := s.requireNotSuspended(a.ID); err != nil {
		return nil, err
	}
	p, err := s.providerByID(providerID)
	if err != nil || !p.Enabled {
		return nil, fmt.Errorf("%w: unknown or disabled provider %q", ErrValidation, providerID)
	}
	// Velocity: minted links per account per hour.
	var minted int
	if err := s.store.queryRow(`SELECT COUNT(*) FROM claim_links WHERE account_id=? AND created_at>=?`,
		a.ID, fmtT(s.clock.Now().Add(-time.Hour))).Scan(&minted); err != nil {
		return nil, err
	}
	if int64(minted) >= s.cfgI("claims.mint_hourly_cap", 20) {
		s.audit(a.ID, a.ID, "claim.mint_velocity_block", fmt.Sprintf("%d links minted in the last hour", minted))
		return nil, fmt.Errorf("%w: too many claim links minted this hour", ErrClaimCap)
	}
	done, err := s.countClaimsToday(a.ID, "link")
	if err != nil {
		return nil, err
	}
	if cap := s.effectiveLinkCap(p); done >= cap {
		return nil, fmt.Errorf("%w: %d sponsored links already rewarded today", ErrClaimCap, cap)
	}
	raw := newID() + newID()
	sum := sha256.Sum256([]byte(raw))
	now := s.clock.Now()
	exp := now.Add(time.Duration(s.cfgI("claims.mint_ttl_seconds", 300)) * time.Second)
	if _, err := s.store.exec(`INSERT INTO claim_links(id, token_hash, account_id, provider_id, state, created_at, expires_at)
		VALUES(?,?,?,?,?,?,?)`, newID(), hex.EncodeToString(sum[:]), a.ID, p.ID, "minted", fmtT(now), fmtT(exp)); err != nil {
		return nil, err
	}
	s.audit(a.ID, a.ID, "claim.link_minted", fmt.Sprintf("provider %s; expires %s", p.ID, fmtT(exp)))
	return &MintedLink{
		Token: raw, URL: "/api/claims/link/go/" + raw, Provider: p.ID,
		Reward: s.effectivePayout(p), ExpiresAt: exp,
	}, nil
}

// CompleteMintedLink redeems a minted token exactly once. It is the
// shared core for the fake provider's completion endpoint and for
// signed provider callbacks (the caller verifies the signature
// before invoking this for the "signed" provider type).
func (s *Service) CompleteMintedLink(rawToken string) (*Claim, error) {
	if len(rawToken) < 16 || len(rawToken) > 256 {
		return nil, ErrClaimToken
	}
	sum := sha256.Sum256([]byte(rawToken))
	hash := hex.EncodeToString(sum[:])
	var linkID, accountID, providerID, state, createdS, expiresS string
	err := s.store.queryRow(`SELECT id, account_id, provider_id, state, created_at, expires_at FROM claim_links WHERE token_hash=?`, hash).
		Scan(&linkID, &accountID, &providerID, &state, &createdS, &expiresS)
	if err != nil {
		s.audit("", "provider", "claim.link_forged_token", "minted-link completion attempted with an unknown token")
		return nil, ErrClaimToken
	}
	now := s.clock.Now()
	fraud := func(why string) (*Claim, error) {
		_ = s.RecordClaimFraudSignal(accountID, "sponsored link ("+providerID+"): "+why)
		return nil, fmt.Errorf("%w: %s", ErrClaimToken, why)
	}
	if state != "minted" {
		return fraud("token replayed")
	}
	if now.After(parseT(expiresS)) {
		_, _ = s.store.exec(`UPDATE claim_links SET state='expired' WHERE id=?`, linkID)
		return fraud("token expired")
	}
	if now.Sub(parseT(createdS)) < s.LinkMinTrip {
		return fraud("completed faster than the plausible minimum trip time")
	}
	p, err := s.providerByID(providerID)
	if err != nil {
		return nil, err
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	// Transactional single-use: only the caller that flips
	// minted -> used wins; everyone else is a replay.
	res, err := s.store.exec(`UPDATE claim_links SET state='used', used_at=? WHERE id=? AND state='minted'`, fmtT(now), linkID)
	if err != nil {
		return nil, err
	}
	if aff, _ := res.RowsAffected(); aff == 0 {
		_ = s.recordClaimFraudSignalLocked(accountID, "sponsored link ("+providerID+"): token replayed")
		return nil, fmt.Errorf("%w: token replayed", ErrClaimToken)
	}
	done, err := s.countClaimsToday(accountID, "link")
	if err != nil {
		return nil, err
	}
	if cap := s.effectiveLinkCap(p); done >= cap {
		return nil, fmt.Errorf("%w: %d sponsored links already rewarded today", ErrClaimCap, cap)
	}
	reward := s.effectivePayout(p)
	if _, _, err := s.ledgerPostLocked(accountID, providerID, "tokens", reward,
		"sponsored link completion ("+providerID+")", "claim-mint-"+hash[:24]); err != nil {
		return nil, err
	}
	c := &Claim{ID: claimRowID("link", accountID, hash), AccountID: accountID, Type: "link",
		ProviderRef: providerID, State: "paid", Amount: reward, Currency: "tokens",
		Detail: "on-the-spot minted link, verified server-side (provider type: " + p.Type + ")", CreatedAt: now, PaidAt: &now}
	if err := s.insertClaim(c); err != nil {
		return nil, err
	}
	_, _ = s.store.exec(`UPDATE claim_links SET claim_id=? WHERE id=?`, c.ID, linkID)
	s.audit(accountID, providerID, "claim.link_paid", fmt.Sprintf("+%d token(s) via %s; %d/%d today", reward, providerID, done+1, s.effectiveLinkCap(p)))
	return c, nil
}

// VerifyProviderCallback checks a signed provider callback:
// signature = HMAC-SHA256(provider secret, token).
func (s *Service) VerifyProviderCallback(providerID, token, signature string) (*LinkProvider, error) {
	p, err := s.providerByID(providerID)
	if err != nil {
		return nil, ErrNotFound
	}
	if !p.Enabled {
		return nil, fmt.Errorf("%w: provider %q is disabled", ErrValidation, providerID)
	}
	if p.Type != "signed" {
		return nil, fmt.Errorf("%w: provider %q does not take signed callbacks", ErrValidation, providerID)
	}
	want := s.signForProvider(p, token)
	if !strings.EqualFold(want, signature) {
		s.audit("", providerID, "claim.callback_bad_signature", "signed callback failed verification for provider "+providerID)
		return nil, ErrClaimToken
	}
	return p, nil
}

// ClaimOffers is the Claim Centre read model for sponsored links:
// the enabled providers a user can mint from right now.
func (s *Service) ClaimOffers(accountID string) ([]LinkProvider, error) {
	all, err := s.ListProviders()
	if err != nil {
		return nil, err
	}
	out := []LinkProvider{}
	for _, p := range all {
		if p.Enabled {
			cp := p
			cp.PayoutTokens = s.effectivePayout(&p)
			if cp.DailyCap == 0 {
				cp.DailyCap = int(s.cfgI("claims.link_daily_cap", DefaultLinkDailyCap))
			}
			out = append(out, cp)
		}
	}
	return out, nil
}

// ---------- admin account CRUD ----------

// SetAccountSignal records anti-cheat signals (registration / last
// IP, device fingerprint hash). Values are truncated, never raw
// user-agent strings.
func (s *Service) SetAccountSignal(accountID, ip, fingerprint string, register bool) {
	if len(ip) > 64 {
		ip = ip[:64]
	}
	if len(fingerprint) > 128 {
		fingerprint = fingerprint[:128]
	}
	if register {
		_, _ = s.store.exec(`UPDATE accounts SET reg_ip=?, last_ip=?, fingerprint=? WHERE id=?`, ip, ip, fingerprint, accountID)
	} else if ip != "" {
		_, _ = s.store.exec(`UPDATE accounts SET last_ip=? WHERE id=?`, ip, accountID)
	}
}

func (s *Service) accountDeleted(id string) bool {
	var d string
	if err := s.store.queryRow(`SELECT deleted_at FROM accounts WHERE id=?`, id).Scan(&d); err != nil {
		return false
	}
	return d != ""
}

// AdminCreateAccount creates an account with any existing role.
func (s *Service) AdminCreateAccount(actor *Account, username, password, role string) (*Account, error) {
	s.ensureHarden()
	if role == "" {
		role = "user"
	}
	if _, err := s.roleByName(role); err != nil {
		return nil, fmt.Errorf("%w: unknown role %q", ErrValidation, role)
	}
	a, err := s.CreateAccount(username, password, role)
	if err != nil {
		return nil, err
	}
	s.audit(a.ID, actor.ID, "account.admin_create", "role: → "+role)
	return a, nil
}

// AdminSetRole reassigns an account's role, audit-logging the diff.
func (s *Service) AdminSetRole(actor *Account, accountID, role string) (*Account, error) {
	s.ensureHarden()
	if _, err := s.roleByName(role); err != nil {
		return nil, fmt.Errorf("%w: unknown role %q", ErrValidation, role)
	}
	target, err := s.AccountByID(accountID)
	if err != nil {
		return nil, err
	}
	if target.Role == role {
		return target, nil
	}
	// Safeguard: never demote the last admin-capable account.
	if !containsCap(s, role, CapAdminPanel) && containsCap(s, target.Role, CapAdminPanel) {
		var n int
		if err := s.store.queryRow(`SELECT COUNT(*) FROM accounts WHERE role=? AND deleted_at=''`, target.Role).Scan(&n); err == nil && n <= 1 {
			return nil, fmt.Errorf("%w: cannot demote the last admin account", ErrValidation)
		}
	}
	if _, err := s.store.exec(`UPDATE accounts SET role=? WHERE id=?`, role, accountID); err != nil {
		return nil, err
	}
	s.audit(accountID, actor.ID, "account.role", fmt.Sprintf("role: %s → %s", target.Role, role))
	return s.AccountByID(accountID)
}

func containsCap(s *Service, role, cap string) bool {
	h := s.harden()
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, c := range h.caps[role] {
		if c == cap {
			return true
		}
	}
	return false
}

// AdminDeleteAccount soft-deletes an account: the row, ledgers and
// audit history stay (money records are never orphaned), sessions
// die, login stops. Safeguards: never self, never the last admin,
// never an account that still owns workloads.
func (s *Service) AdminDeleteAccount(actor *Account, accountID string) error {
	if accountID == actor.ID {
		return fmt.Errorf("%w: you cannot delete your own account", ErrValidation)
	}
	target, err := s.AccountByID(accountID)
	if err != nil {
		return err
	}
	if containsCap(s, target.Role, CapAdminPanel) {
		var n int
		if err := s.store.queryRow(`SELECT COUNT(*) FROM accounts WHERE role=? AND deleted_at=''`, target.Role).Scan(&n); err == nil && n <= 1 {
			return fmt.Errorf("%w: cannot delete the last admin account", ErrValidation)
		}
	}
	var w int
	if err := s.store.queryRow(`SELECT COUNT(*) FROM workloads WHERE account_id=? AND state!='deleted'`, accountID).Scan(&w); err != nil {
		return err
	}
	if w > 0 {
		return fmt.Errorf("%w: account still owns %d workload(s); delete them first", ErrValidation, w)
	}
	now := fmtT(s.clock.Now())
	if _, err := s.store.exec(`UPDATE accounts SET deleted_at=? WHERE id=?`, now, accountID); err != nil {
		return err
	}
	_, _ = s.store.exec(`DELETE FROM sessions WHERE account_id=?`, accountID)
	s.audit(accountID, actor.ID, "account.delete", "soft-deleted by admin; ledgers and audit history retained")
	return nil
}

// ---------- nodes: complete the CRUD ----------

// UpdateNode edits a node's registry fields and drops its cached
// driver so the next provision rebuilds it from the new config.
func (s *Service) UpdateNode(actor *Account, id string, name, endpoint, pveNode string, capCPU, capRAMMB, capDiskMB int, location string) (*Node, error) {
	n, err := s.nodeByID(id)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(name) == "" || len(name) > 64 {
		return nil, fmt.Errorf("%w: node name required (max 64)", ErrValidation)
	}
	if capCPU < 0 || capRAMMB < 0 || capDiskMB < 0 {
		return nil, fmt.Errorf("%w: capacities may not be negative", ErrValidation)
	}
	if len(location) > 80 {
		return nil, fmt.Errorf("%w: location max 80 chars", ErrValidation)
	}
	before := fmt.Sprintf("name=%s endpoint=%s capacity=%d/%d/%d location=%s", n.Name, n.Endpoint, n.CapacityCPU, n.CapacityRAMMB, n.CapacityDiskMB, n.Location)
	if _, err := s.store.exec(`UPDATE nodes SET name=?, endpoint=?, pve_node=?, capacity_cpu=?, capacity_ram_mb=?, capacity_disk_mb=?, location=? WHERE id=?`,
		name, endpoint, pveNode, capCPU, capRAMMB, capDiskMB, location, id); err != nil {
		return nil, err
	}
	s.driversMu.Lock()
	delete(s.drivers, id)
	s.driversMu.Unlock()
	s.audit(actor.ID, actor.ID, "node.update", fmt.Sprintf("node %s; before: %s", id, before))
	return s.nodeByID(id)
}

// DeleteNode refuses nodes that still host workloads.
func (s *Service) DeleteNode(actor *Account, id string) error {
	if _, err := s.nodeByID(id); err != nil {
		return err
	}
	var n int
	if err := s.store.queryRow(`SELECT COUNT(*) FROM workloads WHERE node_id=? AND state!='deleted'`, id).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("%w: node still hosts %d workload(s)", ErrValidation, n)
	}
	if _, err := s.store.exec(`DELETE FROM nodes WHERE id=?`, id); err != nil {
		return err
	}
	s.driversMu.Lock()
	delete(s.drivers, id)
	s.driversMu.Unlock()
	s.audit(actor.ID, actor.ID, "node.delete", "node "+id+" deleted")
	return nil
}

// ---------- tickets: priority + admin delete ----------

var ticketPriorities = map[string]bool{"low": true, "normal": true, "high": true, "urgent": true}

func (s *Service) SetTicketPriority(actor *Account, id, priority string) (*Ticket, error) {
	if !ticketPriorities[priority] {
		return nil, fmt.Errorf("%w: unknown priority %q", ErrValidation, priority)
	}
	t, err := s.ticketByID(id)
	if err != nil {
		return nil, err
	}
	before := t.Priority
	if _, err := s.store.exec(`UPDATE tickets SET priority=?, updated_at=? WHERE id=?`, priority, fmtT(s.clock.Now()), id); err != nil {
		return nil, err
	}
	s.audit(t.AccountID, actor.ID, "ticket.priority", fmt.Sprintf("ticket %s priority: %s → %s", id, before, priority))
	return s.ticketByID(id)
}

func (s *Service) AdminDeleteTicket(actor *Account, id string) error {
	t, err := s.ticketByID(id)
	if err != nil {
		return err
	}
	_, _ = s.store.exec(`DELETE FROM ticket_messages WHERE ticket_id=?`, id)
	_, _ = s.store.exec(`DELETE FROM ticket_reads WHERE ticket_id=?`, id)
	if _, err := s.store.exec(`DELETE FROM tickets WHERE id=?`, id); err != nil {
		return err
	}
	s.audit(t.AccountID, actor.ID, "ticket.delete", "ticket "+id+" deleted by staff")
	return nil
}

// ---------- fraud review surface ----------

type FraudRow struct {
	AccountID     string `json:"account_id"`
	Username      string `json:"username"`
	Role          string `json:"role"`
	ReviewState   string `json:"review_state,omitempty"`
	AltSignal     string `json:"alt_signal,omitempty"`
	RegIP         string `json:"reg_ip,omitempty"`
	LastIP        string `json:"last_ip,omitempty"`
	Fingerprint   string `json:"fingerprint,omitempty"`
	FraudSignals  int    `json:"fraud_signals"`
	SharedIPPeers int    `json:"shared_ip_peers"`
}

// FraudReview lists accounts carrying fraud signals, standing
// entries or shared-IP alt signals, worst first.
func (s *Service) FraudReview() ([]FraudRow, error) {
	rows, err := s.store.query(`SELECT a.id, a.username, a.role, a.review_state, a.alt_signal, a.reg_ip, a.last_ip, a.fingerprint,
		(SELECT COUNT(*) FROM standing_entries se WHERE se.account_id=a.id AND se.kind='claim_fraud_signal') AS signals
		FROM accounts a WHERE a.deleted_at='' ORDER BY signals DESC, a.created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []FraudRow{}
	ipCount := map[string]int{}
	var all []FraudRow
	for rows.Next() {
		var r FraudRow
		if err := rows.Scan(&r.AccountID, &r.Username, &r.Role, &r.ReviewState, &r.AltSignal, &r.RegIP, &r.LastIP, &r.Fingerprint, &r.FraudSignals); err != nil {
			return nil, err
		}
		all = append(all, r)
		if r.RegIP != "" {
			ipCount[r.RegIP]++
		}
	}
	for _, r := range all {
		if r.RegIP != "" {
			r.SharedIPPeers = ipCount[r.RegIP] - 1
		}
		if r.FraudSignals > 0 || r.ReviewState != "" || r.AltSignal != "" || r.SharedIPPeers > 0 {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}
