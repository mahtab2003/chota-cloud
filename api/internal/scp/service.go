package scp

import (
	crand "crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/argon2"
)

var (
	ErrUnauthorized       = errors.New("unauthorized")
	ErrForbidden          = errors.New("forbidden")
	ErrNotFound           = errors.New("not found")
	ErrValidation         = errors.New("validation error")
	ErrInsufficientFunds  = errors.New("insufficient funds")
	ErrSuspended          = errors.New("account suspended")
	ErrOverAllocation     = errors.New("pool over-allocation")
	ErrDuplicateUsername  = errors.New("username taken")
	ErrInvalidCredentials = errors.New("invalid credentials")
	// Phase 5: the account's Runtime clock is at zero (VPS kinds).
	ErrRuntimeExhausted = errors.New("runtime exhausted")
)

// OverAllocError carries which pool dimension failed.
type OverAllocError struct{ Dimension string }

func (e *OverAllocError) Error() string { return "pool over-allocation on " + e.Dimension }
func (e *OverAllocError) Is(target error) bool {
	return target == ErrOverAllocation
}

type Service struct {
	store *Store
	prov  Provisioner
	clock Clock
	// Phase 2: per-node Proxmox drivers, built lazily from the node
	// registry and cached. provFactory is overridable in tests.
	provFactory func(*Node) (Provisioner, error)
	// Phase 3: same pattern for Docker agent drivers.
	agentFactory func(*Node) (Provisioner, error)
	driversMu    sync.Mutex
	drivers      map[string]Provisioner
	// SuspensionDuration is DECIDED at exactly 1 hour in production;
	// injectable so tests can use a fake clock instead of waiting.
	SuspensionDuration time.Duration
	// Phase 5 lifecycle-automation configuration (see config.go for
	// the Plan v2 defaults). All fields are plain values so tests can
	// shrink thresholds instead of waiting.
	LimboStopAfter      time.Duration // idle -> parked (limbo stop)
	LimboHibernateAfter time.Duration // parked -> hibernated
	LimboDeleteAfter    time.Duration // hibernated -> deleted
	BackupSlots         int           // user backups per game workload
	RuntimeGrace        time.Duration // lapse -> deletion eligibility
	// MockCapacity gates the in-process mock "platform" for the start
	// queue: zero in every dimension means unlimited (dev default).
	MockCapacityCPU    int
	MockCapacityRAMMB  int
	MockCapacityDiskMB int
	// Phase 6 economy + enforcement configuration (Plan v2 §7/§8/§10/
	// §11; see economy.go / claims.go / enforcement.go). Plain values
	// so tests can shrink windows instead of waiting, and so an admin
	// console can tune them later without a code change.
	ClaimSecret          string        // HMAC key for claim-link tokens + provider payloads (dev default; SCP_CLAIM_SECRET in prod)
	LinkDailyCap         int           // rewarded sponsored-link completions per account per day
	LinkMinTrip          time.Duration // minimum issue->completion time for a link claim
	LinkTokenTTL         time.Duration // claim-link token lifetime
	FraudSignalThreshold int           // claim-fraud signals inside the window that become an offence
	FraudSignalWindow    time.Duration
	OffenceWindow        time.Duration // ladder counting window (Plan v2: 30 days)
	Level2Duration       time.Duration // ladder level 2 (Plan v2: 24 hours)
	InviteRetention      time.Duration // invite retention hold before Credits pay out
	Payments             PaymentProvider
	Banners              []BannerSlot
	// Phase 7 money configuration (Plan v2 §4/§9/§12; see config.go
	// and money.go). SnapshotPriceCents is a plain value so tests and
	// a future admin console can tune it; the plan publishes no
	// snapshot price (RECOMMENDED default in config.go).
	SnapshotPriceCents int64
	// Hardening phase: entry-based config + role capability cache
	// (see harden.go). Seeded lazily from the pre-hardening defaults.
	hs *hardenState
	// cs throttles the strict-limits compliance worker (limits.go).
	cs *complianceState
	// writeMu serialises pool + ledger mutations (the plan's per-account
	// lock; a single platform-wide lock is the conservative Phase 1 form).
	writeMu sync.Mutex
	// startMu serialises the capacity check + driver start pair
	// (Phase 5): without it, two concurrent starts could both pass
	// the capacity check and overfill a node.
	startMu sync.Mutex
}

func NewService(store *Store, prov Provisioner, clock Clock) *Service {
	svc := &Service{
		store: store, prov: prov, clock: clock, SuspensionDuration: time.Hour,
		provFactory:  func(n *Node) (Provisioner, error) { return NewProxmoxFromNode(n) },
		agentFactory: func(n *Node) (Provisioner, error) { return NewAgentFromNode(n) },
		drivers:      map[string]Provisioner{},
		// Phase 5 defaults from Plan v2 (see config.go).
		LimboStopAfter:      DefaultLimboStopAfter,
		LimboHibernateAfter: DefaultLimboHibernateAfter,
		LimboDeleteAfter:    DefaultLimboDeleteAfter,
		BackupSlots:         DefaultBackupSlots,
		RuntimeGrace:        DefaultRuntimeGrace,
		// Phase 6 defaults from Plan v2 (see economy.go).
		ClaimSecret:          DefaultClaimSecret,
		LinkDailyCap:         DefaultLinkDailyCap,
		LinkMinTrip:          DefaultLinkMinTrip,
		LinkTokenTTL:         DefaultLinkTokenTTL,
		FraudSignalThreshold: DefaultFraudSignalThreshold,
		FraudSignalWindow:    DefaultFraudSignalWindow,
		OffenceWindow:        DefaultOffenceWindow,
		Level2Duration:       DefaultLevel2Duration,
		InviteRetention:      DefaultInviteRetention,
		Payments:             FakePaymentProvider{},
		Banners:              DefaultBannerSlots(),
		// Phase 7 defaults from Plan v2 (see config.go).
		SnapshotPriceCents: DefaultSnapshotPriceCents,
	}
	// Hardening: seed config entries / roles / providers / catalogues
	// from the defaults above and apply any stored admin edits live.
	svc.ensureHarden()
	return svc
}

// driverForNode returns the (cached) per-node driver for a registry
// node: Proxmox for "proxmox" nodes, the Docker agent driver for
// "agent" nodes (Phase 3).
func (s *Service) driverForNode(n *Node) (Provisioner, error) {
	s.driversMu.Lock()
	defer s.driversMu.Unlock()
	if d, ok := s.drivers[n.ID]; ok {
		return d, nil
	}
	var d Provisioner
	var err error
	switch n.Driver {
	case "proxmox":
		d, err = s.provFactory(n)
	case "agent":
		d, err = s.agentFactory(n)
	default:
		return nil, fmt.Errorf("node %s driver %q has no provisioner", n.Name, n.Driver)
	}
	if err != nil {
		return nil, err
	}
	s.drivers[n.ID] = d
	return d, nil
}

// provFor returns the provisioner that owns a workload: its node's
// driver (Proxmox or Docker agent), or the default (mock) driver.
func (s *Service) provFor(w *Workload) Provisioner {
	if (w.Driver == "proxmox" || w.Driver == "agent") && w.NodeID != "" {
		if n, err := s.nodeByID(w.NodeID); err == nil {
			if d, err := s.driverForNode(n); err == nil {
				return d
			}
		}
	}
	return s.prov
}

// ---------- password hashing (argon2id, Plan §6 RECOMMENDED) ----------

func hashPassword(pw string) (string, error) {
	salt := make([]byte, 16)
	if _, err := crand.Read(salt); err != nil {
		return "", err
	}
	h := argon2.IDKey([]byte(pw), salt, 1, 64*1024, 4, 32)
	return hex.EncodeToString(salt) + "$" + hex.EncodeToString(h), nil
}

func checkPassword(pw, stored string) bool {
	parts := strings.Split(stored, "$")
	if len(parts) != 2 {
		return false
	}
	salt, err1 := hex.DecodeString(parts[0])
	want, err2 := hex.DecodeString(parts[1])
	if err1 != nil || err2 != nil {
		return false
	}
	got := argon2.IDKey([]byte(pw), salt, 1, 64*1024, 4, 32)
	return hex.EncodeToString(got) == hex.EncodeToString(want)
}

// ---------- audit ----------

func (s *Service) audit(accountID, actorID, action, detail string) {
	_, _ = s.store.exec(
		`INSERT INTO audit_log(account_id, actor_id, action, detail, created_at) VALUES(?,?,?,?,?)`,
		accountID, actorID, action, detail, fmtT(s.clock.Now()))
}

func (s *Service) AuditFor(accountID string, limit int) ([]AuditEntry, error) {
	rows, err := s.store.query(
		`SELECT id, account_id, actor_id, action, detail, created_at FROM audit_log WHERE account_id=? ORDER BY id DESC LIMIT ?`,
		accountID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AuditEntry
	for rows.Next() {
		var e AuditEntry
		var ca string
		if err := rows.Scan(&e.ID, &e.AccountID, &e.ActorID, &e.Action, &e.Detail, &ca); err != nil {
			return nil, err
		}
		e.CreatedAt = parseT(ca)
		out = append(out, e)
	}
	return out, rows.Err()
}

// ---------- accounts & auth ----------

func validUsername(u string) bool {
	if len(u) < 3 || len(u) > 32 {
		return false
	}
	for _, r := range u {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

func (s *Service) CreateAccount(username, password, role string) (*Account, error) {
	if !validUsername(username) {
		return nil, fmt.Errorf("%w: username must be 3-32 chars [a-zA-Z0-9_-]", ErrValidation)
	}
	if len(password) < 8 || len(password) > 128 {
		return nil, fmt.Errorf("%w: password must be 8-128 chars", ErrValidation)
	}
	if role == "" {
		role = "user"
	}
	hash, err := hashPassword(password)
	if err != nil {
		return nil, err
	}
	a := &Account{ID: newID(), Username: username, Role: role, Tier: "free", CreatedAt: s.clock.Now(), passwordHash: hash}
	_, err = s.store.exec(
		`INSERT INTO accounts(id, username, password_hash, role, discord_username, tier, runtime_seconds, runtime_updated_at, created_at) VALUES(?,?,?,?,?,?,?,?,?)`,
		a.ID, a.Username, hash, a.Role, "", "free", s.cfgI("runtime.initial_seconds", RuntimeInitialSeconds), fmtT(a.CreatedAt), fmtT(a.CreatedAt))
	if err != nil {
		if isUniqueViolation(err) {
			return nil, ErrDuplicateUsername
		}
		return nil, err
	}
	s.audit(a.ID, a.ID, "account.register", "starter pool granted: cpu=100% ram=1024MB disk=10240MB (DECIDED); runtime granted: 3 days (Plan v2 COPIED)")
	return a, nil
}

const accountCols = `id, username, password_hash, role, discord_username, tier, runtime_seconds, runtime_updated_at, runtime_lapsed_at, membership_source, membership_starts_at, membership_ends_at, membership_auto_renew, review_state, alt_signal, created_at`

func (s *Service) accountByUsername(username string) (*Account, error) {
	row := s.store.queryRow(
		`SELECT `+accountCols+` FROM accounts WHERE username=?`, username)
	return scanAccount(row)
}

func (s *Service) AccountByID(id string) (*Account, error) {
	row := s.store.queryRow(
		`SELECT `+accountCols+` FROM accounts WHERE id=?`, id)
	return scanAccount(row)
}

type scanner interface{ Scan(dest ...any) error }

func scanAccount(r scanner) (*Account, error) {
	var a Account
	var du, ca, rUpd, rLap string
	var mSrc, mStart, mEnd, review, alt string
	var mAuto int
	if err := r.Scan(&a.ID, &a.Username, &a.passwordHash, &a.Role, &du, &a.Tier, &a.runtimeSeconds, &rUpd, &rLap, &mSrc, &mStart, &mEnd, &mAuto, &review, &alt, &ca); err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	a.DiscordUsername = du
	a.DiscordLinked = du != ""
	a.MembershipSource = mSrc
	if mStart != "" {
		t := parseT(mStart)
		a.MembershipStartsAt = &t
	}
	if mEnd != "" {
		t := parseT(mEnd)
		a.MembershipEndsAt = &t
	}
	a.MembershipAutoRenew = mAuto != 0
	a.ReviewState = review
	a.AltSignal = alt
	a.CreatedAt = parseT(ca)
	if rUpd != "" {
		a.runtimeUpdated = parseT(rUpd)
	}
	if rLap != "" {
		a.runtimeLapsedAt = parseT(rLap)
	}
	if a.Tier == "" {
		a.Tier = "free"
	}
	return &a, nil
}

// Login verifies credentials and returns an opaque session token.
// The raw token is returned once; only its SHA-256 hash is stored.
// Transport choice (documented in README): Authorization: Bearer <token>.
func (s *Service) Login(username, password string) (string, *Account, error) {
	a, err := s.accountByUsername(username)
	if err == nil && s.accountDeleted(a.ID) {
		return "", nil, ErrInvalidCredentials
	}
	if err == nil && a.ReviewState == "terminated" {
		return "", nil, fmt.Errorf("%w: account terminated", ErrForbidden)
	}
	if err != nil || !checkPassword(password, a.passwordHash) {
		if a != nil {
			s.audit(a.ID, a.ID, "auth.login_failed", "")
		}
		return "", nil, ErrInvalidCredentials
	}
	raw := newID() + newID()
	sum := sha256.Sum256([]byte(raw))
	now := s.clock.Now()
	_, err = s.store.exec(
		`INSERT INTO sessions(token_hash, account_id, created_at, expires_at) VALUES(?,?,?,?)`,
		hex.EncodeToString(sum[:]), a.ID, fmtT(now), fmtT(now.Add(7*24*time.Hour)))
	if err != nil {
		return "", nil, err
	}
	s.audit(a.ID, a.ID, "auth.login", "")
	return raw, a, nil
}

func (s *Service) Authenticate(rawToken string) (*Account, error) {
	if rawToken == "" {
		return nil, ErrUnauthorized
	}
	sum := sha256.Sum256([]byte(rawToken))
	var accountID, expires string
	err := s.store.queryRow(
		`SELECT account_id, expires_at FROM sessions WHERE token_hash=?`,
		hex.EncodeToString(sum[:])).Scan(&accountID, &expires)
	if err != nil {
		return nil, ErrUnauthorized
	}
	if s.clock.Now().After(parseT(expires)) {
		return nil, ErrUnauthorized
	}
	a, err := s.AccountByID(accountID)
	if err != nil {
		return nil, ErrUnauthorized
	}
	if s.accountDeleted(a.ID) {
		return nil, ErrUnauthorized
	}
	// Phase 6: a terminated account (ladder level 4) cannot use the
	// platform at all — its sessions stop working here.
	if a.ReviewState == "terminated" {
		return nil, ErrUnauthorized
	}
	// Auto-restore expired suspensions on any authenticated touch.
	_, _ = s.CheckSuspension(a.ID)
	// Phase 6: settle membership lazily on the same touch (expiry,
	// auto-renew, downgrade + allowance-cut settle).
	_ = s.SettleMembership(a.ID)
	if fresh, err := s.AccountByID(a.ID); err == nil {
		a = fresh
	}
	return a, nil
}

func (s *Service) Logout(rawToken string) {
	sum := sha256.Sum256([]byte(rawToken))
	var accountID string
	_ = s.store.queryRow(`SELECT account_id FROM sessions WHERE token_hash=?`,
		hex.EncodeToString(sum[:])).Scan(&accountID)
	_, _ = s.store.exec(`DELETE FROM sessions WHERE token_hash=?`, hex.EncodeToString(sum[:]))
	if accountID != "" {
		s.audit(accountID, accountID, "auth.logout", "")
	}
}

// ---------- Discord link (SIMULATED OAuth for Phase 1) ----------
// No real Discord app exists yet, so LinkDiscord stands in for the OAuth
// callback: it records the Discord username as linked. The pool effect is
// real: +1024 MB RAM while linked (DECIDED).

func (s *Service) LinkDiscord(accountID, discordUsername string) (*Account, error) {
	if strings.TrimSpace(discordUsername) == "" || len(discordUsername) > 64 {
		return nil, fmt.Errorf("%w: discord username required (max 64)", ErrValidation)
	}
	if _, err := s.store.exec(`UPDATE accounts SET discord_username=? WHERE id=?`, discordUsername, accountID); err != nil {
		return nil, err
	}
	s.audit(accountID, accountID, "discord.link", "simulated OAuth link: "+discordUsername+"; +1024MB RAM")
	return s.AccountByID(accountID)
}

func (s *Service) UnlinkDiscord(accountID string) (*Account, error) {
	if _, err := s.store.exec(`UPDATE accounts SET discord_username='' WHERE id=?`, accountID); err != nil {
		return nil, err
	}
	s.audit(accountID, accountID, "discord.unlink", "-1024MB RAM bonus removed")
	// Plan v2 §3: the bonus is removed THROUGH the allowance-cut
	// settler — workloads over the shrunken pool are shrunk evenly
	// to the floors, logged per workload, never silently broken.
	_ = s.SettlePool(accountID)
	return s.AccountByID(accountID)
}

// ---------- pool accounting ----------

type Pool struct {
	TotalCPU    int `json:"total_cpu_percent"`
	TotalRAMMB  int `json:"total_ram_mb"`
	TotalDiskMB int `json:"total_disk_mb"`
	UsedCPU     int `json:"used_cpu_percent"`
	UsedRAMMB   int `json:"used_ram_mb"`
	UsedDiskMB  int `json:"used_disk_mb"`
	FreeCPU     int `json:"free_cpu_percent"`
	FreeRAMMB   int `json:"free_ram_mb"`
	FreeDiskMB  int `json:"free_disk_mb"`
	DiscordRAM  int `json:"discord_bonus_ram_mb"`
	// Phase 6: the other two pool sources, itemised so the panel can
	// show where every unit came from — permanent Resource Store
	// purchases (bought with Credits) and the membership tier bonus.
	StoreCPU    int `json:"store_cpu_percent"`
	StoreRAMMB  int `json:"store_ram_mb"`
	StoreDiskMB int `json:"store_disk_mb"`
	TierCPU     int `json:"tier_cpu_percent"`
	TierRAMMB   int `json:"tier_ram_mb"`
	TierDiskMB  int `json:"tier_disk_mb"`
}

func (s *Service) PoolFor(a *Account) (*Pool, error) {
	p := &Pool{TotalCPU: int(s.cfgI("pool.starter_cpu", StarterCPUPercent)), TotalRAMMB: int(s.cfgI("pool.starter_ram_mb", StarterRAMMB)), TotalDiskMB: int(s.cfgI("pool.starter_disk_mb", StarterDiskMB))}
	if a.DiscordLinked {
		p.DiscordRAM = int(s.cfgI("pool.discord_bonus_ram_mb", DiscordBonusRAMMB))
		p.TotalRAMMB += p.DiscordRAM
	}
	// Phase 6: membership tier bonus (RECOMMENDED figures — Plan v2
	// names a membership ending as a pool-shrink cause but sets no
	// tier pool numbers; see economy.go TierPoolBonus).
	p.TierCPU, p.TierRAMMB, p.TierDiskMB = s.tierBonus(a.Tier)
	p.TotalCPU += p.TierCPU
	p.TotalRAMMB += p.TierRAMMB
	p.TotalDiskMB += p.TierDiskMB
	// Phase 6: permanent Resource Store purchases.
	sc, sr, sd, err := s.storePurchasesSum(a.ID)
	if err != nil {
		return nil, err
	}
	p.StoreCPU, p.StoreRAMMB, p.StoreDiskMB = sc, sr, sd
	p.TotalCPU += sc
	p.TotalRAMMB += sr
	p.TotalDiskMB += sd
	rows, err := s.store.query(
		`SELECT kind, cpu_percent, ram_mb, disk_mb, paid FROM workloads WHERE account_id=? AND state != 'deleted'`, a.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var w Workload
		var paid int
		if err := rows.Scan(&w.Kind, &w.CPUPercent, &w.RAMMB, &w.DiskMB, &paid); err != nil {
			return nil, err
		}
		w.Paid = paid != 0 // Phase 7: paid workloads reserve no pool (Cost() = 0)
		c, r, d := w.Cost()
		p.UsedCPU += c
		p.UsedRAMMB += r
		p.UsedDiskMB += d
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	p.FreeCPU = p.TotalCPU - p.UsedCPU
	p.FreeRAMMB = p.TotalRAMMB - p.UsedRAMMB
	p.FreeDiskMB = p.TotalDiskMB - p.UsedDiskMB
	return p, nil
}

// ---------- suspensions / enforcement ----------

func (s *Service) ActiveSuspension(accountID string) (*Suspension, error) {
	row := s.store.queryRow(
		`SELECT id, account_id, reason, level, started_at, ends_at, lifted_at FROM suspensions
		 WHERE account_id=? AND lifted_at IS NULL ORDER BY started_at DESC LIMIT 1`, accountID)
	var sus Suspension
	var st, en string
	var lifted sql.NullString
	if err := row.Scan(&sus.ID, &sus.AccountID, &sus.Reason, &sus.Level, &st, &en, &lifted); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	sus.StartedAt, sus.EndsAt = parseT(st), parseT(en)
	if lifted.Valid {
		t := parseT(lifted.String)
		sus.LiftedAt = &t
	}
	if s.clock.Now().After(sus.EndsAt) {
		return nil, nil // expired; CheckSuspension performs the restore
	}
	return &sus, nil
}

// FlagSuspicious is the DECIDED enforcement trigger: limit-crossing or
// suspicious activity suspends ALL of the account's workloads for exactly
// SuspensionDuration (1 hour in production), with audit + standing entries.
// Phase 6: the ladder in enforcement.go builds on this level-1 core —
// repeat offences escalate through RecordOffence instead.
func (s *Service) FlagSuspicious(actorID, accountID, reason string) (*Suspension, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if existing, err := s.ActiveSuspension(accountID); err != nil {
		return nil, err
	} else if existing != nil {
		return existing, nil // already suspended; do not stack
	}
	return s.suspendLocked(actorID, accountID, reason, 1, s.SuspensionDuration)
}

// CheckSuspension lifts an expired suspension and restores its workloads
// to 'stopped'. Returns true if a suspension was lifted.
func (s *Service) CheckSuspension(accountID string) (bool, error) {
	row := s.store.queryRow(
		`SELECT id, ends_at FROM suspensions WHERE account_id=? AND lifted_at IS NULL ORDER BY started_at DESC LIMIT 1`, accountID)
	var id, ends string
	if err := row.Scan(&id, &ends); err != nil {
		return false, nil
	}
	now := s.clock.Now()
	if now.Before(parseT(ends)) {
		return false, nil
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if _, err := s.store.exec(`UPDATE suspensions SET lifted_at=? WHERE id=?`, fmtT(now), id); err != nil {
		return false, err
	}
	if _, err := s.store.exec(
		`UPDATE workloads SET state='stopped', suspended_by='', updated_at=? WHERE suspended_by=?`,
		fmtT(now), id); err != nil {
		return false, err
	}
	_, _ = s.store.exec(
		`INSERT INTO standing_entries(account_id, kind, reason, created_at) VALUES(?,?,?,?)`,
		accountID, "suspension_lifted", "automatic restore after suspension expiry", fmtT(now))
	s.audit(accountID, "system", "enforcement.suspension_lifted", id)
	return true, nil
}

func (s *Service) requireNotSuspended(accountID string) error {
	_, _ = s.CheckSuspension(accountID)
	sus, err := s.ActiveSuspension(accountID)
	if err != nil {
		return err
	}
	if sus != nil {
		return fmt.Errorf("%w: until %s (%s)", ErrSuspended, fmtT(sus.EndsAt), sus.Reason)
	}
	return nil
}

func (s *Service) StandingFor(accountID string, limit int) ([]StandingEntry, error) {
	rows, err := s.store.query(
		`SELECT id, account_id, kind, reason, created_at FROM standing_entries WHERE account_id=? ORDER BY id DESC LIMIT ?`,
		accountID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []StandingEntry
	for rows.Next() {
		var e StandingEntry
		var ca string
		if err := rows.Scan(&e.ID, &e.AccountID, &e.Kind, &e.Reason, &ca); err != nil {
			return nil, err
		}
		e.CreatedAt = parseT(ca)
		out = append(out, e)
	}
	return out, rows.Err()
}

// ---------- workloads ----------

var validKinds = map[string]bool{"game": true, "container": true, "vm": true}

func (s *Service) CreateWorkload(a *Account, name, kind string, cpu, ram, disk int) (*Workload, error) {
	return s.CreateWorkloadWithDriver(a, name, kind, cpu, ram, disk, "")
}

// CreateWorkloadWithDriver adds a driver preference (Phase 2):
// "" = auto (Proxmox when an online Proxmox node exists, else mock),
// "mock" = always the mock driver, "proxmox" = a Proxmox node or an
// error. Containers land on Proxmox as LXC (Phase 2); VMs land on
// Proxmox as KVM/QEMU (Phase 4). VMs never route to Docker agents.
func (s *Service) CreateWorkloadWithDriver(a *Account, name, kind string, cpu, ram, disk int, driverPref string) (*Workload, error) {
	return s.CreateWorkloadOpts(a, CreateOpts{
		Name: name, Kind: kind, CPUPercent: cpu, RAMMB: ram, DiskMB: disk, DriverPref: driverPref,
	})
}

// CreateOpts is the full create request (Phase 3 adds templates).
type CreateOpts struct {
	Name       string
	Kind       string
	CPUPercent int
	RAMMB      int
	DiskMB     int
	// DriverPref: "" = auto, "mock", "proxmox" (containers), or
	// "agent" (game/app workloads on a Docker agent node).
	DriverPref string
	// TemplateID: game/app templates for kind "game" (Phase 3), VM
	// templates for kind "vm" (Phase 4). Sizes left at 0 take the
	// template defaults.
	TemplateID string
	// Env overrides merged over the template env.
	Env map[string]string
	// Phase 4: cloud-init identity for VMs. CIPassword is write-only
	// (passed to the driver, never persisted).
	CIUser     string
	CIPassword string
	SSHKeys    string
	// Phase 7: Paid creates a paid dedicated workload billed monthly
	// from Funds (Plan v2 §12 rail 3) instead of the free pool: no
	// pool reservation, no Runtime burn, no start queue, no limbo.
	// The first month is charged atomically with the create.
	Paid bool
	// NodeID pins the create to one registered node (Altare wizard
	// Region & Node step). The node's driver must fit the kind and
	// the node must be online; "" = automatic placement.
	NodeID string
}

// Host port allocation range for template workloads (Phase 3). Ports
// are allocated platform-wide, lowest free block first, and freed when
// the workload row is deleted.
const (
	HostPortRangeStart = 20000
	HostPortRangeEnd   = 29999
)

// allocatePorts returns the lowest free consecutive block of n host
// ports. Caller must hold writeMu (all creates are serialised by it).
func (s *Service) allocatePorts(n int) ([]int, error) {
	if n <= 0 {
		return nil, nil
	}
	rows, err := s.store.query(`SELECT ports FROM workloads WHERE ports != ''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	used := map[int]bool{}
	for rows.Next() {
		var pj string
		if err := rows.Scan(&pj); err != nil {
			return nil, err
		}
		var ps []int
		if json.Unmarshal([]byte(pj), &ps) == nil {
			for _, p := range ps {
				used[p] = true
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for base := HostPortRangeStart; base+n-1 <= HostPortRangeEnd; base++ {
		free := true
		for i := 0; i < n; i++ {
			if used[base+i] {
				free = false
				break
			}
		}
		if free {
			out := make([]int, n)
			for i := range out {
				out[i] = base + i
			}
			return out, nil
		}
	}
	return nil, fmt.Errorf("%w: no free host port block of %d", ErrValidation, n)
}

// CreateWorkloadOpts is the Phase 3 create path: template resolution,
// port allocation and Docker-agent routing on top of the Phase 1/2
// pool accounting and driver selection.
func (s *Service) CreateWorkloadOpts(a *Account, o CreateOpts) (*Workload, error) {
	name, kind, cpu, ram, disk, driverPref := o.Name, o.Kind, o.CPUPercent, o.RAMMB, o.DiskMB, o.DriverPref
	if err := s.requireNotSuspended(a.ID); err != nil {
		return nil, err
	}
	if !validKinds[kind] {
		return nil, fmt.Errorf("%w: kind must be game|container|vm", ErrValidation)
	}
	if len(name) < 1 || len(name) > 64 {
		return nil, fmt.Errorf("%w: name must be 1-64 chars", ErrValidation)
	}
	// Template resolution. Phase 3: game/app templates for kind
	// "game". Phase 4: VM templates for kind "vm". Either way a size
	// left at 0 takes the template default and explicit sizes must
	// meet the template minimums.
	var tmpl *Template
	var vmTmpl *VMTemplate
	var osTmpl *OSTemplate
	env := map[string]string{}
	if o.TemplateID != "" {
		switch kind {
		case "container":
			// Design4: sandbox OS catalogue — a container created
			// with an OS template takes its sizes (defaults when a
			// size is left at 0, minimums enforced) and its engine
			// image references (LXC vztmpl + Docker image).
			t, ok := s.osTemplateByID(o.TemplateID)
			if !ok {
				return nil, fmt.Errorf("%w: unknown OS template %q", ErrValidation, o.TemplateID)
			}
			osTmpl = &t
			if cpu == 0 {
				cpu = t.DefaultCPU
			}
			if ram == 0 {
				ram = t.DefaultRAMMB
			}
			if disk == 0 {
				disk = t.DefaultDiskMB
			}
			if err := t.validateSizes(cpu, ram, disk); err != nil {
				return nil, err
			}
		case "game":
			t, ok := s.gameTemplateByID(o.TemplateID)
			if !ok {
				return nil, fmt.Errorf("%w: unknown template %q", ErrValidation, o.TemplateID)
			}
			tmpl = &t
			if cpu == 0 {
				cpu = t.DefaultCPU
			}
			if ram == 0 {
				ram = t.DefaultRAMMB
			}
			if disk == 0 {
				disk = t.DefaultDiskMB
			}
			if err := t.validateSizes(cpu, ram, disk); err != nil {
				return nil, err
			}
			for k, v := range t.Env {
				env[k] = v
			}
		case "vm":
			t, ok := s.vmTemplateByID(o.TemplateID)
			if !ok {
				return nil, fmt.Errorf("%w: unknown VM template %q", ErrValidation, o.TemplateID)
			}
			vmTmpl = &t
			if cpu == 0 {
				cpu = t.DefaultCPU
			}
			if ram == 0 {
				ram = t.DefaultRAMMB
			}
			if disk == 0 {
				disk = t.DefaultDiskMB
			}
			if err := t.validateSizes(cpu, ram, disk); err != nil {
				return nil, err
			}
		default:
			return nil, fmt.Errorf("%w: templates apply to game/app, container and VM workloads only", ErrValidation)
		}
	}
	if kind != "vm" && (o.CIUser != "" || o.CIPassword != "" || o.SSHKeys != "") {
		return nil, fmt.Errorf("%w: cloud-init fields apply to VM workloads only", ErrValidation)
	}
	if len(o.CIUser) > 64 || len(o.CIPassword) > 128 || len(o.SSHKeys) > 4096 {
		return nil, fmt.Errorf("%w: cloud-init fields too long (user max 64, password max 128, ssh keys max 4096)", ErrValidation)
	}
	for k, v := range o.Env {
		if len(k) > 64 || len(v) > 512 {
			return nil, fmt.Errorf("%w: env keys max 64 chars, values max 512", ErrValidation)
		}
		env[k] = v
	}
	// Hard input ceilings (break-it guard): reject absurd sizes as 400s,
	// distinct from pool over-allocation (409).
	if cpu <= 0 || cpu > 1000 || ram <= 0 || ram > 65536 || disk <= 0 || disk > 102400 {
		return nil, fmt.Errorf("%w: size out of allowed range", ErrValidation)
	}
	// Altare Part B: per-kind strict caps (config) — also 400s, but
	// with the engine cap named. The server NEVER trusts a client's
	// size claims: every create is re-validated here regardless of
	// what the wizard showed.
	if err := s.validateStrictCaps(kind, cpu, ram, disk); err != nil {
		return nil, err
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	// Altare Part B: optional per-account workload quota (config,
	// default off). Counted on live rows, paid included.
	if q := s.cfgInt("limits.max_workloads_per_account", 0); q > 0 {
		var n int
		if err := s.store.queryRow(`SELECT COUNT(*) FROM workloads WHERE account_id=?`, a.ID).Scan(&n); err != nil {
			return nil, err
		}
		if n >= q {
			return nil, fmt.Errorf("%w: workload quota reached: this account may hold at most %d workloads", ErrValidation, q)
		}
	}
	pool, err := s.PoolFor(a)
	if err != nil {
		return nil, err
	}
	probe := &Workload{Kind: kind, CPUPercent: cpu, RAMMB: ram, DiskMB: disk}
	c, r, d := probe.Cost()
	// Phase 7: paid workloads are billed in Funds and reserve no
	// pool, so the over-allocation check (and its probing counter)
	// does not apply to them.
	if !o.Paid {
		switch {
		case pool.UsedCPU+c > pool.TotalCPU:
			s.onOverAlloc(a, "cpu")
			return nil, &OverAllocError{Dimension: "cpu"}
		case pool.UsedRAMMB+r > pool.TotalRAMMB:
			s.onOverAlloc(a, "ram")
			return nil, &OverAllocError{Dimension: "ram"}
		case pool.UsedDiskMB+d > pool.TotalDiskMB:
			s.onOverAlloc(a, "disk")
			return nil, &OverAllocError{Dimension: "disk"}
		}
	}
	// Driver selection. Containers -> Proxmox (Phase 2); game/app ->
	// Docker agent nodes (Phase 3); everything else -> mock.
	prov := s.prov
	driverName := "mock"
	var wNodeID string
	switch driverPref {
	case "", "mock", "proxmox", "agent":
	default:
		return nil, fmt.Errorf("%w: driver must be mock|proxmox|agent", ErrValidation)
	}
	if driverPref == "proxmox" && kind != "container" && kind != "vm" {
		return nil, fmt.Errorf("%w: proxmox driver supports containers (LXC) and VMs (KVM) only", ErrValidation)
	}
	if driverPref == "agent" && kind != "game" {
		return nil, fmt.Errorf("%w: agent driver supports game/app workloads only", ErrValidation)
	}
	// Altare wizard: an explicit node pin is re-validated server-side
	// (the client never decides placement): the node must exist, be
	// online, and its driver must fit the kind.
	var forcedNode *Node
	if o.NodeID != "" {
		if driverPref == "mock" {
			return nil, fmt.Errorf("%w: cannot pin a node with the mock driver", ErrValidation)
		}
		fn, err := s.nodeByID(o.NodeID)
		if err != nil {
			return nil, fmt.Errorf("%w: unknown node %q", ErrValidation, o.NodeID)
		}
		if fn.Status != "online" {
			return nil, fmt.Errorf("%w: node %q is not online", ErrValidation, fn.Name)
		}
		if fn.Driver == "agent" && kind != "game" {
			return nil, fmt.Errorf("%w: node %q is a Docker agent node and only runs game/app workloads", ErrValidation, fn.Name)
		}
		if fn.Driver == "proxmox" && kind != "container" && kind != "vm" {
			return nil, fmt.Errorf("%w: node %q is a Proxmox node and only runs containers and VMs", ErrValidation, fn.Name)
		}
		if fn.Driver != "agent" && fn.Driver != "proxmox" {
			return nil, fmt.Errorf("%w: node %q cannot host workloads directly", ErrValidation, fn.Name)
		}
		forcedNode = fn
	}
	if (kind == "container" || kind == "vm") && driverPref != "mock" && driverPref != "agent" {
		node := s.pickProxmoxNode()
		if forcedNode != nil {
			node = forcedNode
		}
		if node != nil {
			d, err := s.driverForNode(node)
			if err != nil {
				return nil, err
			}
			prov, driverName = d, "proxmox"
			wNodeID = node.ID
		} else if driverPref == "proxmox" {
			return nil, fmt.Errorf("%w: no proxmox node is online", ErrValidation)
		}
	}
	if kind == "game" && driverPref != "mock" {
		node := s.pickAgentNode()
		if forcedNode != nil {
			node = forcedNode
		}
		if node != nil {
			d, err := s.driverForNode(node)
			if err != nil {
				return nil, err
			}
			prov, driverName = d, "agent"
			wNodeID = node.ID
		} else if driverPref == "agent" {
			return nil, fmt.Errorf("%w: no agent node is online", ErrValidation)
		}
	}

	// Phase 7: a paid create is priced from the size (Plan v2 §12
	// rail 3) BEFORE anything is charged or provisioned — the price
	// function also enforces the 100 GB included-storage ceiling.
	var paidPrice int64
	if o.Paid {
		p, err := s.paidPrice(cpu, ram, disk)
		if err != nil {
			return nil, err
		}
		paidPrice = p
	}

	// Phase 5 Runtime gate: VPS kinds (container/vm) may only be
	// created while the account's Runtime balance is positive.
	// Phase 7: paid workloads burn no Runtime and skip the gate.
	if !o.Paid && (kind == "container" || kind == "vm") {
		// NB: writeMu is already held here (create path) — the Locked
		// variants are the ones that do not re-take it.
		if err := s.settleRuntimeLocked(a.ID); err != nil {
			return nil, err
		}
		st, err := s.runtimeStatusLocked(a.ID)
		if err != nil {
			return nil, err
		}
		if st.BalanceSeconds <= 0 {
			return nil, ErrRuntimeExhausted
		}
	}

	w := &Workload{ID: newID(), AccountID: a.ID, Name: name, Kind: kind, CPUPercent: cpu, RAMMB: ram, DiskMB: disk,
		State: "creating", Driver: driverName, NodeID: wNodeID, CreatedAt: s.clock.Now(), UpdatedAt: s.clock.Now(),
		LastActivityAt: s.clock.Now(), QueuePriority: TierPriority(a.Tier)}
	if o.Paid {
		// Phase 7: paid from the first moment — billing state active,
		// first renewal one period out. Set BEFORE prov.Create so the
		// row insert below persists the full billing state.
		next := s.clock.Now().Add(PaidPeriodDays * 24 * time.Hour)
		w.Paid = true
		w.PriceCents = paidPrice
		w.BillingState = "active"
		w.NextChargeAt = &next
	}
	if tmpl != nil {
		w.TemplateID = tmpl.ID
		w.Image = tmpl.Image
		w.Env = env
		ports, err := s.allocatePorts(len(tmpl.ContainerPorts))
		if err != nil {
			return nil, err
		}
		w.Ports = ports
	}
	if vmTmpl != nil {
		// Phase 4: the driver clones this template VMID on the node
		// (or falls back to a direct create when it is 0).
		w.TemplateID = vmTmpl.ID
		w.VMTemplateVMID = vmTmpl.TemplateVMID
		w.VMTemplateDiskMB = vmTmpl.DiskMB
	}
	if osTmpl != nil {
		// Design4: the workload records the OS template id, the
		// Docker image ref (display + mock path) and the LXC vztmpl
		// ref the Proxmox driver will pass as ostemplate.
		w.TemplateID = osTmpl.ID
		w.Image = osTmpl.DockerImage
		w.LXCTemplate = osTmpl.LXCTemplate
	}
	w.CIUser = o.CIUser
	w.CIPassword = o.CIPassword // transient: handed to the driver below, never persisted
	w.SSHKeys = o.SSHKeys
	s.applyLimitInputs(w) // Altare Part B: strict-limit driver inputs (transient)
	// Phase 5 start queue: if the target node (or the mock platform)
	// is at capacity, the create is QUEUED instead of failing or
	// provisioning. The pool reservation is still taken (the row is
	// persisted), the driver is only called when the queue worker
	// releases the workload.
	// Phase 7: paid workloads are dedicated capacity — never queued.
	queued := false
	if !o.Paid {
		if ok, cerr := s.capacityOK(w); cerr != nil {
			return nil, cerr
		} else if !ok {
			queued = true
		}
	}
	var pid string
	paidCharged := false
	if !queued {
		if o.Paid {
			// Phase 7 atomicity: charge the first month BEFORE the
			// driver call, under the same write lock. Insufficient
			// Funds rejects here — nothing charged, nothing created.
			// A driver failure below refunds the charge with a
			// compensating ledger entry, so charge + create is
			// all-or-nothing from the user's point of view.
			if _, _, err := s.ledgerPostLocked(a.ID, a.ID, "funds", -paidPrice,
				fmt.Sprintf("paid workload %s (first month)", name), "paid-first-"+w.ID); err != nil {
				s.audit(a.ID, a.ID, "workload.paid_create_rejected",
					fmt.Sprintf("%s: price %d EUR cents, %v", name, paidPrice, err))
				return nil, err
			}
			paidCharged = true
		}
		var err error
		pid, err = prov.Create(w)
		if err != nil {
			// Partial-failure rollback: nothing is persisted, so the pool
			// reservation (which is computed from persisted rows) is never
			// taken — and neither is the port block, which is allocated
			// from persisted rows the same way.
			if paidCharged {
				_, _, _ = s.ledgerPostLocked(a.ID, a.ID, "funds", paidPrice,
					fmt.Sprintf("paid workload %s (create failed — first month refunded)", name), "paid-first-refund-"+w.ID)
			}
			s.audit(a.ID, a.ID, "workload.create_failed", name+": "+err.Error())
			return nil, err
		}
		w.ProviderID = pid
		w.State = "stopped"
	} else {
		now := s.clock.Now()
		w.State = "queued"
		w.QueuedAt = &now
	}
	portsJSON, _ := json.Marshal(w.Ports)
	envJSON, _ := json.Marshal(w.Env)
	queuedAt := ""
	if w.QueuedAt != nil {
		queuedAt = fmtT(*w.QueuedAt)
	}
	nextChargeAt := ""
	if w.NextChargeAt != nil {
		nextChargeAt = fmtT(*w.NextChargeAt)
	}
	_, err = s.store.exec(
		`INSERT INTO workloads(id, account_id, name, kind, cpu_percent, ram_mb, disk_mb, state, provider_id, driver, node_id, template_id, image, lxc_template, ports, env, ci_user, ssh_keys, last_activity_at, queued_at, queue_priority, paid, price_cents, billing_state, next_charge_at, past_due_since, created_at, updated_at)
		 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		w.ID, w.AccountID, w.Name, w.Kind, w.CPUPercent, w.RAMMB, w.DiskMB, w.State, w.ProviderID, w.Driver, w.NodeID,
		w.TemplateID, w.Image, w.LXCTemplate, string(portsJSON), string(envJSON), w.CIUser, w.SSHKeys, fmtT(w.LastActivityAt), queuedAt, w.QueuePriority,
		boolInt(w.Paid), w.PriceCents, w.BillingState, nextChargeAt, "", fmtT(w.CreatedAt), fmtT(w.UpdatedAt))
	if err != nil {
		if pid != "" {
			_ = prov.Delete(pid)
		}
		if paidCharged {
			_, _, _ = s.ledgerPostLocked(a.ID, a.ID, "funds", paidPrice,
				fmt.Sprintf("paid workload %s (create failed — first month refunded)", name), "paid-first-refund-"+w.ID)
		}
		return nil, err
	}
	if queued {
		s.audit(a.ID, a.ID, "workload.queued", fmt.Sprintf("%s %s queued at create: node/platform at capacity", kind, name))
	} else if o.Paid {
		s.audit(a.ID, a.ID, "workload.paid_create",
			fmt.Sprintf("%s %s cpu=%d ram=%d disk=%d — paid dedicated, %d EUR cents/month, renews %s", kind, name, c, r, d, paidPrice, nextChargeAt))
	} else {
		s.audit(a.ID, a.ID, "workload.create", fmt.Sprintf("%s %s cpu=%d ram=%d disk=%d", kind, name, c, r, d))
	}
	return w, nil
}

// onOverAlloc audits a rejected create; 5 rejections within 10 minutes is
// treated as limit-probing (suspicious activity) and auto-suspends (DECIDED).
// Caller must hold writeMu — FlagSuspicious is invoked via its unlocked core.
func (s *Service) onOverAlloc(a *Account, dimension string) {
	s.audit(a.ID, a.ID, "workload.create_rejected_overalloc", dimension)
	var n int
	cutoff := fmtT(s.clock.Now().Add(-10 * time.Minute))
	_ = s.store.queryRow(
		`SELECT COUNT(*) FROM audit_log WHERE account_id=? AND action='workload.create_rejected_overalloc' AND created_at>=?`,
		a.ID, cutoff).Scan(&n)
	if n >= 5 {
		// Phase 6: probing feeds the enforcement ladder (first offence
		// is the same DECIDED 1-hour level-1 suspension as before;
		// repeats within 30 days escalate).
		_, _ = s.recordOffenceLocked("system", a.ID, "limit_probing", "repeated limit-crossing attempts (over-allocation probing)")
	}
}

func (s *Service) ListWorkloads(accountID string) ([]Workload, error) {
	rows, err := s.store.query(
		`SELECT `+workloadCols+`
		 FROM workloads WHERE account_id=? AND state!='deleted' ORDER BY created_at`, accountID)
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
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Decorate AFTER the rows are drained: decorateWorkload runs its
	// own queries (queue positions), and the SQLite store allows a
	// single open connection — decorating inside the loop deadlocks
	// the request the moment any workload is queued.
	for i := range out {
		s.decorateWorkload(&out[i])
	}
	return out, nil
}

func (s *Service) GetWorkload(accountID, id string) (*Workload, error) {
	row := s.store.queryRow(
		`SELECT `+workloadCols+`
		 FROM workloads WHERE id=? AND account_id=? AND state!='deleted'`, id, accountID)
	w, err := scanWorkload(row)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	s.decorateWorkload(w)
	return w, nil
}

const workloadCols = `id, account_id, name, kind, cpu_percent, ram_mb, disk_mb, state, provider_id, driver, node_id, template_id, image, lxc_template, ports, env, ci_user, ssh_keys, last_activity_at, queued_at, queue_priority, limbo_since, hibernated_at, runtime_hold, was_running, created_at, updated_at, paid, price_cents, billing_state, next_charge_at, past_due_since`

func scanWorkload(r scanner) (*Workload, error) {
	var w Workload
	var ca, ua, portsJSON, envJSON, la, qa, ls, ha string
	var rHold, wasRun, paid int
	var nca, pds string
	if err := r.Scan(&w.ID, &w.AccountID, &w.Name, &w.Kind, &w.CPUPercent, &w.RAMMB, &w.DiskMB, &w.State, &w.ProviderID, &w.Driver, &w.NodeID, &w.TemplateID, &w.Image, &w.LXCTemplate, &portsJSON, &envJSON, &w.CIUser, &w.SSHKeys, &la, &qa, &w.QueuePriority, &ls, &ha, &rHold, &wasRun, &ca, &ua, &paid, &w.PriceCents, &w.BillingState, &nca, &pds); err != nil {
		return nil, err
	}
	w.Paid = paid != 0
	if nca != "" {
		t := parseT(nca)
		w.NextChargeAt = &t
	}
	if pds != "" {
		t := parseT(pds)
		w.PastDueSince = &t
	}
	if portsJSON != "" {
		_ = json.Unmarshal([]byte(portsJSON), &w.Ports)
	}
	if envJSON != "" {
		_ = json.Unmarshal([]byte(envJSON), &w.Env)
	}
	if la != "" {
		w.LastActivityAt = parseT(la)
	}
	if qa != "" {
		t := parseT(qa)
		w.QueuedAt = &t
	}
	if ls != "" {
		t := parseT(ls)
		w.LimboSince = &t
	}
	if ha != "" {
		t := parseT(ha)
		w.HibernatedAt = &t
	}
	w.RuntimeHold = rHold != 0
	w.wasRunning = wasRun != 0
	w.CreatedAt, w.UpdatedAt = parseT(ca), parseT(ua)
	return &w, nil
}

// WorkloadLogs returns a log tail for a workload whose driver supports
// it (LogTailer: the Docker agent driver and the mock driver).
func (s *Service) WorkloadLogs(a *Account, id string, tail int) (string, error) {
	w, err := s.GetWorkload(a.ID, id)
	if err != nil {
		return "", err
	}
	lt, ok := s.provFor(w).(LogTailer)
	if !ok {
		return "", fmt.Errorf("%w: logs are not available for the %s driver", ErrValidation, w.Driver)
	}
	out, err := lt.Logs(w.ProviderID, tail)
	if err == nil {
		// Phase 5: console/log access counts as activity for limbo.
		_ = s.touchActivity(w)
	}
	return out, err
}

func (s *Service) StartWorkload(a *Account, id string) (*Workload, error) {
	if err := s.requireNotSuspended(a.ID); err != nil {
		return nil, err
	}
	w, err := s.GetWorkload(a.ID, id)
	if err != nil {
		return nil, err
	}
	if w.State == "suspended" {
		return nil, ErrSuspended
	}
	if w.State == "queued" {
		return w, nil // already waiting for capacity; position is on the workload
	}
	if w.State != "stopped" && w.State != "parked" && w.State != "hibernated" {
		return nil, fmt.Errorf("%w: cannot start from state %s", ErrValidation, w.State)
	}
	if w.RuntimeHold {
		return nil, ErrRuntimeExhausted
	}
	// Phase 5 Runtime gate: VPS kinds cannot start on an empty clock.
	// Phase 7: paid workloads burn no Runtime and skip the gate.
	if !w.Paid && (w.Kind == "container" || w.Kind == "vm") {
		st, err := s.RuntimeStatus(a.ID) // settles the clock first
		if err != nil {
			return nil, err
		}
		if st.BalanceSeconds <= 0 {
			return nil, ErrRuntimeExhausted
		}
	}
	// Phase 5 queue: at capacity, a start request queues instead of
	// failing. The queue worker releases it when capacity frees. The
	// check + start pair holds startMu so concurrent starts cannot
	// both squeeze into the last slot.
	// Phase 7: paid workloads are dedicated capacity — never queued.
	s.startMu.Lock()
	defer s.startMu.Unlock()
	if !w.Paid {
		if ok, err := s.capacityOK(w); err != nil {
			return nil, err
		} else if !ok {
			return s.enqueueWorkload(a, w, "start requested at capacity")
		}
	}
	if err := s.startViaDriver(a, w); err != nil {
		return nil, err
	}
	return s.GetWorkload(a.ID, id)
}

// startViaDriver performs the actual driver create (for workloads
// queued before provisioning) + start, and records the running state.
// Caller has already checked capacity, suspension and Runtime.
func (s *Service) startViaDriver(a *Account, w *Workload) error {
	prov := s.provFor(w)
	if w.ProviderID == "" {
		s.applyLimitInputs(w) // reloaded rows carry no transient inputs
		pid, err := prov.Create(w)
		if err != nil {
			return err
		}
		w.ProviderID = pid
		if _, err := s.store.exec(`UPDATE workloads SET provider_id=? WHERE id=?`, pid, w.ID); err != nil {
			_ = prov.Delete(pid)
			return err
		}
		s.audit(a.ID, a.ID, "workload.create", w.Kind+" "+w.Name+" (released from queue)")
	}
	if err := prov.Start(w.ProviderID); err != nil {
		return err
	}
	now := s.clock.Now()
	if _, err := s.store.exec(
		`UPDATE workloads SET state='running', queued_at='', limbo_since='', hibernated_at='', last_activity_at=?, updated_at=? WHERE id=?`,
		fmtT(now), fmtT(now), w.ID); err != nil {
		return err
	}
	w.State, w.UpdatedAt, w.LastActivityAt = "running", now, now
	w.QueuedAt, w.LimboSince, w.HibernatedAt = nil, nil, nil
	s.audit(a.ID, a.ID, "workload.start", w.Kind+" "+w.Name)
	return nil
}

func (s *Service) StopWorkload(a *Account, id string) (*Workload, error) {
	w, err := s.GetWorkload(a.ID, id)
	if err != nil {
		return nil, err
	}
	if w.State == "suspended" {
		return nil, ErrSuspended
	}
	if w.State == "queued" {
		// Dequeue: back to stopped (provisioning, if it ever happened,
		// is untouched; a never-provisioned workload simply waits as
		// a stopped row until started again).
		now := s.clock.Now()
		if _, err := s.store.exec(`UPDATE workloads SET state='stopped', queued_at='', updated_at=? WHERE id=?`, fmtT(now), w.ID); err != nil {
			return nil, err
		}
		w.State, w.QueuedAt = "stopped", nil
		s.audit(a.ID, a.ID, "workload.dequeued", w.Kind+" "+w.Name)
		return w, nil
	}
	if w.State != "running" {
		return nil, fmt.Errorf("%w: cannot stop from state %s", ErrValidation, w.State)
	}
	if err := s.provFor(w).Stop(w.ProviderID); err != nil {
		return nil, err
	}
	return s.setWorkloadState(a, w, "stopped", "workload.stop")
}

func (s *Service) DeleteWorkload(a *Account, id string) error {
	w, err := s.GetWorkload(a.ID, id)
	if err != nil {
		return err
	}
	if w.State == "suspended" {
		return ErrSuspended
	}
	if w.ProviderID != "" {
		if err := s.provFor(w).Delete(w.ProviderID); err != nil {
			return err
		}
	}
	// Phase 5: backups of a deleted workload go with it (records and
	// driver archives alike).
	if bks, err := s.backupsForWorkload(w.ID); err == nil {
		if bd, ok := s.provFor(w).(BackupDriver); ok {
			for _, b := range bks {
				_ = bd.DeleteBackup(w.ProviderID, b.ArchiveRef)
			}
		}
		_, _ = s.store.exec(`DELETE FROM backups WHERE workload_id=?`, w.ID)
	}
	// Phase 7: paid snapshots of a deleted workload go with it too
	// (driver snapshots and billing rows alike — no orphan charges).
	s.deleteSnapshotsForWorkload(w)
	_, err = s.store.exec(`DELETE FROM workloads WHERE id=?`, w.ID)
	if err != nil {
		return err
	}
	s.audit(a.ID, a.ID, "workload.delete", w.Kind+" "+w.Name)
	return nil
}

func (s *Service) setWorkloadState(a *Account, w *Workload, state, action string) (*Workload, error) {
	now := s.clock.Now()
	if _, err := s.store.exec(`UPDATE workloads SET state=?, last_activity_at=?, updated_at=? WHERE id=?`, state, fmtT(now), fmtT(now), w.ID); err != nil {
		return nil, err
	}
	w.State, w.UpdatedAt, w.LastActivityAt = state, now, now
	s.audit(a.ID, a.ID, action, w.Kind+" "+w.Name)
	return w, nil
}

// ---------- ledgers (append-only; balance = SUM of entries) ----------

var validCurrencies = map[string]bool{"credits": true, "tokens": true, "funds": true}

func (s *Service) Balance(accountID, currency string) (int64, error) {
	var bal sql.NullInt64
	err := s.store.queryRow(
		`SELECT SUM(amount) FROM ledger_entries WHERE account_id=? AND currency=?`, accountID, currency).Scan(&bal)
	if err != nil {
		return 0, err
	}
	if !bal.Valid {
		return 0, nil
	}
	return bal.Int64, nil
}

func (s *Service) Balances(accountID string) (map[string]int64, error) {
	out := map[string]int64{}
	for c := range validCurrencies {
		b, err := s.Balance(accountID, c)
		if err != nil {
			return nil, err
		}
		out[c] = b
	}
	return out, nil
}

func (s *Service) LedgerEntries(accountID string, limit int) ([]LedgerEntry, error) {
	rows, err := s.store.query(
		`SELECT id, account_id, currency, amount, reason, idempotency_key, created_at FROM ledger_entries
		 WHERE account_id=? ORDER BY id DESC LIMIT ?`, accountID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LedgerEntry
	for rows.Next() {
		var e LedgerEntry
		var ca string
		if err := rows.Scan(&e.ID, &e.AccountID, &e.Currency, &e.Amount, &e.Reason, &e.IdempotencyKey, &ca); err != nil {
			return nil, err
		}
		e.CreatedAt = parseT(ca)
		out = append(out, e)
	}
	return out, rows.Err()
}

// LedgerPost appends one entry. Append-only: entries are never updated or
// deleted. Idempotency: the same (account, currency, key) returns the
// original entry without double-applying. Spends that would take the
// balance negative are rejected.
func (s *Service) LedgerPost(accountID, actorID, currency string, amount int64, reason, idemKey string) (*LedgerEntry, bool, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	return s.ledgerPostLocked(accountID, actorID, currency, amount, reason, idemKey)
}

// ledgerPostLocked is LedgerPost for callers already holding writeMu
// (Phase 5: the Runtime top-up must spend tokens and credit Runtime
// atomically under the same lock).
func (s *Service) ledgerPostLocked(accountID, actorID, currency string, amount int64, reason, idemKey string) (*LedgerEntry, bool, error) {
	return s.ledgerPostLockedOpts(accountID, actorID, currency, amount, reason, idemKey, false)
}

// ledgerPostLockedOpts adds allowNegative for Phase 6 compensating
// reversal entries ONLY (boost/invite take-backs): a fraud reversal
// must be able to claw back currency the user already spent, driving
// the derived balance negative rather than silently failing — the
// history stays complete and auditable (Plan v2 §9). Ordinary spends
// always pass allowNegative=false.
func (s *Service) ledgerPostLockedOpts(accountID, actorID, currency string, amount int64, reason, idemKey string, allowNegative bool) (*LedgerEntry, bool, error) {
	if !validCurrencies[currency] {
		return nil, false, fmt.Errorf("%w: unknown currency", ErrValidation)
	}
	if amount == 0 {
		return nil, false, fmt.Errorf("%w: amount must be non-zero", ErrValidation)
	}
	if idemKey == "" || len(idemKey) > 128 {
		return nil, false, fmt.Errorf("%w: idempotency_key required (max 128)", ErrValidation)
	}
	if len(reason) > 200 {
		return nil, false, fmt.Errorf("%w: reason too long", ErrValidation)
	}
	// Idempotent replay?
	var existing LedgerEntry
	var ca string
	err := s.store.queryRow(
		`SELECT id, account_id, currency, amount, reason, idempotency_key, created_at FROM ledger_entries
		 WHERE account_id=? AND currency=? AND idempotency_key=?`, accountID, currency, idemKey).
		Scan(&existing.ID, &existing.AccountID, &existing.Currency, &existing.Amount, &existing.Reason, &existing.IdempotencyKey, &ca)
	if err == nil {
		existing.CreatedAt = parseT(ca)
		return &existing, true, nil
	}
	if amount < 0 && !allowNegative {
		bal, err := s.Balance(accountID, currency)
		if err != nil {
			return nil, false, err
		}
		if bal+amount < 0 {
			s.audit(accountID, actorID, "ledger.spend_rejected", fmt.Sprintf("%s %d (balance %d)", currency, amount, bal))
			return nil, false, ErrInsufficientFunds
		}
	}
	now := s.clock.Now()
	id, err := s.store.insertID(
		`INSERT INTO ledger_entries(account_id, currency, amount, reason, idempotency_key, created_at) VALUES(?,?,?,?,?,?)`,
		accountID, currency, amount, reason, idemKey, fmtT(now))
	if err != nil {
		return nil, false, err
	}
	action := "ledger.credit"
	if amount < 0 {
		action = "ledger.debit"
	}
	s.audit(accountID, actorID, action, fmt.Sprintf("%s %+d %s", currency, amount, reason))
	return &LedgerEntry{ID: id, AccountID: accountID, Currency: currency, Amount: amount, Reason: reason, IdempotencyKey: idemKey, CreatedAt: now}, false, nil
}
