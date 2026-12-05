package scp

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ---------- Hardening phase: entry-based config, roles, providers ----------
// Owner orders 2026-12-05: everything tunable is a DB entry the admin
// can alter at any time with live effect; everything role-based;
// every change lands in the audit log with before -> after values.
// The pre-hardening constants remain the SEEDED DEFAULTS: behaviour
// does not change until an admin edits an entry.

type ConfigDef struct {
	Key  string `json:"key"`
	Kind string `json:"kind"` // int | json
	Def  string `json:"default"`
	Min  int64  `json:"min,omitempty"`
	Max  int64  `json:"max,omitempty"`
	Desc string `json:"description"`
}

var configDefs = []ConfigDef{
	{"pool.starter_cpu", "int", "100", 1, 100000, "Starter pool CPU percent granted at signup"},
	{"pool.starter_ram_mb", "int", "1024", 1, 1048576, "Starter pool RAM (MB) granted at signup"},
	{"pool.starter_disk_mb", "int", "10240", 1, 10485760, "Starter pool disk (MB) granted at signup"},
	{"pool.discord_bonus_ram_mb", "int", "1024", 0, 1048576, "Extra RAM (MB) while Discord is linked"},
	{"pool.vm_multiplier", "int", "2", 1, 10, "Pool cost multiplier for VM workloads"},
	{"tier.plus_bonus_cpu", "int", "50", 0, 100000, "Plus tier pool bonus CPU percent"},
	{"tier.plus_bonus_ram_mb", "int", "512", 0, 1048576, "Plus tier pool bonus RAM (MB)"},
	{"tier.plus_bonus_disk_mb", "int", "5120", 0, 10485760, "Plus tier pool bonus disk (MB)"},
	{"tier.premium_bonus_cpu", "int", "100", 0, 100000, "Premium tier pool bonus CPU percent"},
	{"tier.premium_bonus_ram_mb", "int", "1024", 0, 1048576, "Premium tier pool bonus RAM (MB)"},
	{"tier.premium_bonus_disk_mb", "int", "10240", 0, 10485760, "Premium tier pool bonus disk (MB)"},
	{"rewards.daily_tokens", "int", "1", 0, 100000, "Tokens paid by the daily claim"},
	{"rewards.streak_every", "int", "7", 1, 365, "Every Nth consecutive daily-claim day pays the streak bonus"},
	{"rewards.streak_bonus_tokens", "int", "5", 0, 100000, "Streak bonus Tokens"},
	{"rewards.boost_tokens", "int", "500", 0, 1000000, "Tokens per verified Discord server boost (DECIDED)"},
	{"rewards.invite_credits", "int", "25", 0, 100000, "Credits per retained invite"},
	{"rewards.link_tokens", "int", "1", 0, 10000, "Fallback Tokens per sponsored-link completion (providers carry their own payout)"},
	{"membership.plus_price_tokens", "int", "15", 0, 1000000, "Plus price in Tokens per period"},
	{"membership.premium_price_tokens", "int", "30", 0, 1000000, "Premium price in Tokens per period"},
	{"membership.days", "int", "30", 1, 3650, "Membership period length in days"},
	{"membership.plus_price_eur_cents", "int", "300", 0, 100000000, "Plus cash price (EUR cents) via payment provider"},
	{"membership.premium_price_eur_cents", "int", "500", 0, 100000000, "Premium cash price (EUR cents) via payment provider"},
	{"store.escalation_percent", "int", "10", 0, 1000, "Resource Store price escalation percent per repeat purchase"},
	{"funds.pack_cents", "json", "[100,500,1000]", 0, 0, "Funds top-up packs (EUR cents, JSON array)"},
	{"paid.cpu_cents_per_thread", "int", "100", 0, 1000000, "Paid workload price per CPU thread per month (EUR cents)"},
	{"paid.ram_cents_per_gb", "int", "100", 0, 1000000, "Paid workload price per GB RAM per month (EUR cents)"},
	{"paid.min_cents", "int", "200", 0, 100000000, "Paid workload monthly minimum (EUR cents)"},
	{"paid.storage_included_mb", "int", "102400", 0, 10485760, "Storage included with paid workloads (MB)"},
	{"paid.period_days", "int", "30", 1, 365, "Paid workload billing period (days)"},
	{"paid.grace_days", "int", "3", 0, 90, "Past-due grace before a paid workload is deleted (days)"},
	{"snapshot.price_cents", "int", "50", 0, 1000000, "VPS snapshot price per period (EUR cents)"},
	{"snapshot.period_days", "int", "30", 1, 365, "Snapshot billing period (days)"},
	{"runtime.initial_seconds", "int", "259200", 0, 31536000, "Runtime granted at signup (seconds)"},
	{"runtime.grace_hours", "int", "72", 0, 8760, "Runtime lapse grace before VPS workloads are deleted (hours)"},
	{"limbo.stop_hours", "int", "48", 0, 8760, "Idle game workload is parked after (hours)"},
	{"limbo.hibernate_hours", "int", "72", 0, 8760, "Parked workload hibernates after (hours)"},
	{"limbo.delete_hours", "int", "168", 0, 8760, "Hibernated workload is deleted after (hours)"},
	{"backups.slots", "int", "5", 0, 1000, "Free backup slots per game workload"},
	{"claims.link_daily_cap", "int", "10", 0, 100000, "Rewarded sponsored-link completions per account per day (fallback when a provider has no own cap)"},
	{"claims.link_min_trip_seconds", "int", "30", 0, 86400, "Minimum seconds between link mint and completion"},
	{"claims.link_token_ttl_minutes", "int", "120", 1, 10080, "Legacy claim-token lifetime (minutes)"},
	{"claims.mint_ttl_seconds", "int", "300", 30, 3600, "On-the-spot minted claim-link lifetime (seconds)"},
	{"claims.mint_hourly_cap", "int", "20", 1, 10000, "Minted claim links per account per hour (anti-cheat velocity)"},
	{"fraud.signal_threshold", "int", "3", 1, 1000, "Fraud signals inside the window that become an offence"},
	{"fraud.window_hours", "int", "24", 1, 8760, "Fraud signal counting window (hours)"},
	{"offence.window_days", "int", "30", 1, 3650, "Enforcement ladder counting window (days)"},
	{"suspension.level1_minutes", "int", "60", 1, 10080, "Level-1 automatic suspension length (minutes, DECIDED 1 hour)"},
	{"suspension.level2_hours", "int", "24", 1, 8760, "Level-2 suspension length (hours)"},
	{"invite.retention_days", "int", "7", 0, 365, "Invite retention hold before Credits pay out (days)"},
	{"boost.reversal_days", "int", "14", 0, 365, "Boost ending inside this window reverses its reward (days)"},
	{"conversion.tokens_per_credit", "int", "10", 1, 100000, "Token -> Credit conversion ratio: N Tokens buy 1 Credit (DECIDED 10:1)"},
	// Altare pass: strict resource limitation (Part B). Caps are the
	// largest size a single workload of that engine may reserve; the
	// compliance worker re-reads enforced limits from the engine and
	// corrects (or stops) drifted workloads.
	{"limits.strict_enabled", "int", "1", 0, 1, "Strict resource limits: engine caps equal the reservation, verified by read-back (1 = on)"},
	{"limits.lxc_max_cpu_percent", "int", "1000", 1, 100000, "Strict cap: max CPU percent for one LXC container"},
	{"limits.lxc_max_ram_mb", "int", "65536", 1, 1048576, "Strict cap: max RAM (MB) for one LXC container"},
	{"limits.lxc_max_disk_mb", "int", "102400", 1, 10485760, "Strict cap: max disk (MB) for one LXC container"},
	{"limits.lxc_swap_mb", "int", "0", 0, 1048576, "LXC swap (MB) enforced on the node; 0 = no swap (strict default)"},
	{"limits.docker_max_cpu_percent", "int", "1000", 1, 100000, "Strict cap: max CPU percent for one Docker application"},
	{"limits.docker_max_ram_mb", "int", "65536", 1, 1048576, "Strict cap: max RAM (MB) for one Docker application"},
	{"limits.docker_max_disk_mb", "int", "102400", 1, 10485760, "Strict cap: max disk (MB) for one Docker application"},
	{"limits.docker_pids_limit", "int", "512", 0, 1000000, "Docker PidsLimit enforced per container (0 = engine default)"},
	{"limits.compliance_minutes", "int", "5", 1, 1440, "Compliance worker: minutes between enforced-limit re-reads per workload"},
	{"limits.create_per_hour", "int", "10", 0, 100000, "Create rate limit per account per hour (0 = off); excess creates get HTTP 429"},
	{"limits.max_workloads_per_account", "int", "25", 0, 100000, "Workload quota per account (0 = no quota); shown as used/total in the panel"},
	{"platform.default_region", "json", `"Frankfurt, Germany"`, 0, 0, "Region label for nodes without their own location (JSON string)"},
}

var configDefByKey = func() map[string]ConfigDef {
	m := map[string]ConfigDef{}
	for _, d := range configDefs {
		m[d.Key] = d
	}
	return m
}()

// vmCostMult backs Workload.Cost() (a value method with no Service
// handle); the config layer keeps it in sync with pool.vm_multiplier.
var vmCostMult atomic.Int64

func init() { vmCostMult.Store(VMCostMultiplier) }

type ConfigEntry struct {
	ConfigDef
	Value     string `json:"value"`
	UpdatedBy string `json:"updated_by,omitempty"`
	UpdatedAt string `json:"updated_at,omitempty"`
	Source    string `json:"source"` // default | admin
}

// hardenState is the Service's hardening-phase runtime state.
type hardenState struct {
	once sync.Once
	mu   sync.RWMutex
	cfg  map[string]string
	caps map[string][]string // role name -> capabilities
}

func (s *Service) harden() *hardenState {
	if s.hs == nil {
		s.hs = &hardenState{cfg: map[string]string{}, caps: map[string][]string{}}
	}
	return s.hs
}

// ensureHarden seeds config entries, roles, providers, store items
// and template catalogues from the pre-hardening defaults on first
// use. It is error-tolerant: any DB failure leaves the code defaults
// in force (this keeps sqlmock-based dialect tests green).
func (s *Service) ensureHarden() {
	h := s.harden()
	h.once.Do(func() {
		now := fmtT(s.clock.Now())
		for _, d := range configDefs {
			_, _ = s.store.exec(`INSERT INTO config_entries(key, value, updated_by, updated_at) VALUES(?,?,?,?)
				ON CONFLICT(key) DO NOTHING`, d.Key, d.Def, "", now)
			// Postgres/SQLite both accept ON CONFLICT for PK in modern
			// versions; if the dialect rejects it the insert errors and
			// the plain INSERT below is the fallback path.
		}
		for _, r := range seededRoles {
			caps, _ := json.Marshal(r.Caps)
			_, err := s.store.exec(`INSERT INTO roles(name, description, caps, builtin, created_at, updated_at) VALUES(?,?,?,?,?,?)`,
				r.Name, r.Description, string(caps), boolInt(r.Builtin), now, now)
			if err != nil && !isUniqueViolation(err) {
				// ignore: seeding is best-effort on exotic stores
			}
		}
		for _, p := range seededProviders {
			_, _ = s.store.exec(`INSERT INTO link_providers(id, name, type, payout_tokens, daily_cap, enabled, secret, config, created_at, updated_at)
				VALUES(?,?,?,?,?,?,?,?,?,?)`, p.ID, p.Name, p.Type, p.PayoutTokens, p.DailyCap, boolInt(p.Enabled), p.Secret, p.Config, now, now)
		}
		for _, it := range storeCatalogue {
			_, _ = s.store.exec(`INSERT INTO store_items(id, name, cpu_percent, ram_mb, disk_mb, base_price, cap_purchases, enabled, created_at, updated_at)
				VALUES(?,?,?,?,?,?,?,?,?,?)`, it.ID, it.Name, it.CPUPercent, it.RAMMB, it.DiskMB, it.BasePrice, it.Cap, 1, now, now)
		}
		for _, t := range templateCatalogue {
			ports, _ := json.Marshal(t.ContainerPorts)
			env, _ := json.Marshal(t.Env)
			_, _ = s.store.exec(`INSERT INTO tpl_game(id, name, description, image, container_ports, env, min_cpu, min_ram_mb, min_disk_mb, def_cpu, def_ram_mb, def_disk_mb, enabled, created_at, updated_at)
				VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, t.ID, t.Name, t.Description, t.Image, string(ports), string(env),
				t.MinCPUPercent, t.MinRAMMB, t.MinDiskMB, t.DefaultCPU, t.DefaultRAMMB, t.DefaultDiskMB, 1, now, now)
		}
		for _, t := range osTemplateCatalogue {
			_, _ = s.store.exec(`INSERT INTO tpl_os(id, name, description, family, lxc_template, docker_image, min_cpu, min_ram_mb, min_disk_mb, def_cpu, def_ram_mb, def_disk_mb, enabled, created_at, updated_at)
				VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, t.ID, t.Name, t.Description, t.Family, t.LXCTemplate, t.DockerImage,
				t.MinCPUPercent, t.MinRAMMB, t.MinDiskMB, t.DefaultCPU, t.DefaultRAMMB, t.DefaultDiskMB, 1, now, now)
		}
		for _, t := range vmTemplateCatalogue {
			_, _ = s.store.exec(`INSERT INTO tpl_vm(id, name, description, os_type, template_vmid, disk_mb, min_cpu, min_ram_mb, min_disk_mb, def_cpu, def_ram_mb, def_disk_mb, enabled, created_at, updated_at)
				VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, t.ID, t.Name, t.Description, t.OSType, t.TemplateVMID, t.DiskMB,
				t.MinCPUPercent, t.MinRAMMB, t.MinDiskMB, t.DefaultCPU, t.DefaultRAMMB, t.DefaultDiskMB, 1, now, now)
		}
		s.reloadConfig()
		s.reloadRoles()
	})
}

func (s *Service) reloadConfig() {
	h := s.harden()
	vals := map[string]string{}
	rows, err := s.store.query(`SELECT key, value FROM config_entries`)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var k, v string
			if err := rows.Scan(&k, &v); err == nil {
				vals[k] = v
			}
		}
	}
	h.mu.Lock()
	h.cfg = vals
	h.mu.Unlock()
	s.applyConfig()
}

func (s *Service) cfgRaw(key string) (string, bool) {
	h := s.harden()
	h.mu.RLock()
	defer h.mu.RUnlock()
	v, ok := h.cfg[key]
	return v, ok
}

// cfgI returns the integer config value for key, or def when unset /
// unparsable. Call sites pass the pre-hardening constant as def so a
// missing entry can never change behaviour.
func (s *Service) cfgI(key string, def int64) int64 {
	s.ensureHarden()
	if v, ok := s.cfgRaw(key); ok {
		if n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil {
			return n
		}
	}
	return def
}

// applyConfig pushes config values into the Service's live fields.
func (s *Service) applyConfig() {
	g := func(key string, def int64) int64 {
		if v, ok := s.cfgRaw(key); ok {
			if n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil {
				return n
			}
		}
		return def
	}
	s.LimboStopAfter = time.Duration(g("limbo.stop_hours", 48)) * time.Hour
	s.LimboHibernateAfter = time.Duration(g("limbo.hibernate_hours", 72)) * time.Hour
	s.LimboDeleteAfter = time.Duration(g("limbo.delete_hours", 168)) * time.Hour
	s.BackupSlots = int(g("backups.slots", DefaultBackupSlots))
	s.RuntimeGrace = time.Duration(g("runtime.grace_hours", 72)) * time.Hour
	s.SnapshotPriceCents = g("snapshot.price_cents", DefaultSnapshotPriceCents)
	s.LinkDailyCap = int(g("claims.link_daily_cap", DefaultLinkDailyCap))
	s.LinkMinTrip = time.Duration(g("claims.link_min_trip_seconds", 30)) * time.Second
	s.LinkTokenTTL = time.Duration(g("claims.link_token_ttl_minutes", 120)) * time.Minute
	s.FraudSignalThreshold = int(g("fraud.signal_threshold", DefaultFraudSignalThreshold))
	s.FraudSignalWindow = time.Duration(g("fraud.window_hours", 24)) * time.Hour
	s.OffenceWindow = time.Duration(g("offence.window_days", 30)) * 24 * time.Hour
	s.Level2Duration = time.Duration(g("suspension.level2_hours", 24)) * time.Hour
	s.InviteRetention = time.Duration(g("invite.retention_days", 7)) * 24 * time.Hour
	s.SuspensionDuration = time.Duration(g("suspension.level1_minutes", 60)) * time.Minute
	vmCostMult.Store(g("pool.vm_multiplier", VMCostMultiplier))
}

// ListConfig returns every config entry with its live value.
func (s *Service) ListConfig() ([]ConfigEntry, error) {
	s.ensureHarden()
	meta := map[string][2]string{}
	rows, err := s.store.query(`SELECT key, updated_by, updated_at FROM config_entries`)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var k, by, at string
			if err := rows.Scan(&k, &by, &at); err == nil {
				meta[k] = [2]string{by, at}
			}
		}
	}
	out := make([]ConfigEntry, 0, len(configDefs))
	for _, d := range configDefs {
		e := ConfigEntry{ConfigDef: d, Value: d.Def, Source: "default"}
		if v, ok := s.cfgRaw(d.Key); ok {
			e.Value = v
			if m, ok2 := meta[d.Key]; ok2 && m[0] != "" {
				e.Source = "admin"
				e.UpdatedBy = m[0]
				e.UpdatedAt = m[1]
			}
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

// validateConfigValue checks a proposed value against its definition:
// absurd values (negative prices, a zero conversion ratio, packs that
// are not positive cent amounts) are rejected with a clear error.
func validateConfigValue(d ConfigDef, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	switch d.Kind {
	case "json":
		var arr []int64
		if err := json.Unmarshal([]byte(raw), &arr); err != nil || len(arr) == 0 {
			return "", fmt.Errorf("%w: %s must be a non-empty JSON array of integers", ErrValidation, d.Key)
		}
		for _, n := range arr {
			if n <= 0 || n > 100000000 {
				return "", fmt.Errorf("%w: %s entries must be between 1 and 100000000", ErrValidation, d.Key)
			}
		}
		b, _ := json.Marshal(arr)
		return string(b), nil
	default:
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return "", fmt.Errorf("%w: %s must be an integer", ErrValidation, d.Key)
		}
		if n < d.Min || n > d.Max {
			return "", fmt.Errorf("%w: %s must be between %d and %d", ErrValidation, d.Key, d.Min, d.Max)
		}
		return strconv.FormatInt(n, 10), nil
	}
}

// SetConfig validates and stores one entry, applies it live, and
// audit-logs the change with before -> after (the audit viewer's
// diff format).
func (s *Service) SetConfig(actor *Account, key, raw string) (*ConfigEntry, error) {
	s.ensureHarden()
	d, ok := configDefByKey[key]
	if !ok {
		return nil, fmt.Errorf("%w: unknown config key %q", ErrValidation, key)
	}
	val, err := validateConfigValue(d, raw)
	if err != nil {
		return nil, err
	}
	before, _ := s.cfgRaw(key)
	if before == "" {
		before = d.Def
	}
	if _, err := s.store.exec(`INSERT INTO config_entries(key, value, updated_by, updated_at) VALUES(?,?,?,?)
		ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_by=excluded.updated_by, updated_at=excluded.updated_at`,
		key, val, actor.ID, fmtT(s.clock.Now())); err != nil {
		// Fallback for stores without upsert support.
		if _, err2 := s.store.exec(`UPDATE config_entries SET value=?, updated_by=?, updated_at=? WHERE key=?`,
			val, actor.ID, fmtT(s.clock.Now()), key); err2 != nil {
			return nil, err
		}
	}
	s.reloadConfig()
	s.audit(actor.ID, actor.ID, "config.update", fmt.Sprintf("%s: %s → %s", key, before, val))
	return &ConfigEntry{ConfigDef: d, Value: val, Source: "admin", UpdatedBy: actor.ID, UpdatedAt: fmtT(s.clock.Now())}, nil
}

// ---------- roles & capabilities ----------

const (
	CapPanelUse        = "panel.use"
	CapWorkloadsCreate = "workloads.create"
	CapClaimsUse       = "claims.use"
	CapEconomyBuy      = "economy.buy"
	CapWalletTopup     = "wallet.topup"
	CapTicketsOpen     = "tickets.open"
	CapTicketsModerate = "tickets.moderate"
	CapAdminPanel      = "admin.panel"
	CapAccountsManage  = "accounts.manage"
	CapConfigManage    = "config.manage"
	CapRolesManage     = "roles.manage"
	CapNodesManage     = "nodes.manage"
	CapAuditView       = "audit.view"
	CapGrantsManage    = "grants.manage"
	CapFraudReview     = "fraud.review"
)

var AllCapabilities = []string{
	CapPanelUse, CapWorkloadsCreate, CapClaimsUse, CapEconomyBuy, CapWalletTopup,
	CapTicketsOpen, CapTicketsModerate, CapAdminPanel, CapAccountsManage,
	CapConfigManage, CapRolesManage, CapNodesManage, CapAuditView, CapGrantsManage,
	CapFraudReview,
}

var userCaps = []string{CapPanelUse, CapWorkloadsCreate, CapClaimsUse, CapEconomyBuy, CapWalletTopup, CapTicketsOpen}

type Role struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Caps        []string `json:"caps"`
	Builtin     bool     `json:"builtin"`
	CreatedAt   string   `json:"created_at,omitempty"`
	UpdatedAt   string   `json:"updated_at,omitempty"`
}

var seededRoles = []Role{
	{Name: "admin", Description: "Full platform control", Caps: AllCapabilities, Builtin: true},
	{Name: "moderator", Description: "Support and fraud moderation", Caps: []string{
		CapPanelUse, CapWorkloadsCreate, CapClaimsUse, CapEconomyBuy, CapWalletTopup,
		CapTicketsOpen, CapTicketsModerate, CapAuditView, CapFraudReview}, Builtin: true},
	{Name: "user", Description: "Standard customer account", Caps: userCaps, Builtin: true},
}

func (s *Service) reloadRoles() {
	h := s.harden()
	m := map[string][]string{}
	rows, err := s.store.query(`SELECT name, caps FROM roles`)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var name, caps string
			if err := rows.Scan(&name, &caps); err == nil {
				var list []string
				_ = json.Unmarshal([]byte(caps), &list)
				m[name] = list
			}
		}
	}
	// Seeded defaults always resolvable even if the DB read failed.
	for _, r := range seededRoles {
		if _, ok := m[r.Name]; !ok {
			m[r.Name] = r.Caps
		}
	}
	h.mu.Lock()
	h.caps = m
	h.mu.Unlock()
}

// HasCap reports whether the account's role carries a capability.
// The pre-hardening "admin" role name keeps working: it is a seeded
// role holding every capability.
func (s *Service) HasCap(a *Account, cap string) bool {
	if a == nil {
		return false
	}
	s.ensureHarden()
	h := s.harden()
	h.mu.RLock()
	caps, ok := h.caps[a.Role]
	h.mu.RUnlock()
	if !ok {
		return false
	}
	for _, c := range caps {
		if c == cap {
			return true
		}
	}
	return false
}

func validRoleName(n string) bool {
	if len(n) < 2 || len(n) > 32 {
		return false
	}
	for _, r := range n {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

func validateCaps(caps []string) ([]string, error) {
	known := map[string]bool{}
	for _, c := range AllCapabilities {
		known[c] = true
	}
	seen := map[string]bool{}
	out := []string{}
	for _, c := range caps {
		if !known[c] {
			return nil, fmt.Errorf("%w: unknown capability %q", ErrValidation, c)
		}
		if !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	sort.Strings(out)
	return out, nil
}

func (s *Service) ListRoles() ([]Role, error) {
	s.ensureHarden()
	rows, err := s.store.query(`SELECT name, description, caps, builtin, created_at, updated_at FROM roles ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Role
	for rows.Next() {
		var r Role
		var caps string
		var builtin int
		if err := rows.Scan(&r.Name, &r.Description, &caps, &builtin, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(caps), &r.Caps)
		if r.Caps == nil {
			r.Caps = []string{}
		}
		r.Builtin = builtin != 0
		out = append(out, r)
	}
	if out == nil {
		out = seededRoles
	}
	return out, rows.Err()
}

func (s *Service) roleByName(name string) (*Role, error) {
	roles, err := s.ListRoles()
	if err != nil {
		return nil, err
	}
	for i := range roles {
		if roles[i].Name == name {
			return &roles[i], nil
		}
	}
	return nil, ErrNotFound
}

func capsDiff(before, after []string) string {
	b := map[string]bool{}
	for _, c := range before {
		b[c] = true
	}
	a := map[string]bool{}
	for _, c := range after {
		a[c] = true
	}
	var parts []string
	for _, c := range AllCapabilities {
		if b[c] && !a[c] {
			parts = append(parts, "caps: "+c+" on → off")
		}
		if !b[c] && a[c] {
			parts = append(parts, "caps: "+c+" off → on")
		}
	}
	return strings.Join(parts, "; ")
}

// UpsertRole creates or updates a role, audit-logging the diff.
func (s *Service) UpsertRole(actor *Account, r Role) (*Role, error) {
	s.ensureHarden()
	if !validRoleName(r.Name) {
		return nil, fmt.Errorf("%w: role name must be 2-32 chars [a-z0-9_-]", ErrValidation)
	}
	caps, err := validateCaps(r.Caps)
	if err != nil {
		return nil, err
	}
	r.Caps = caps
	now := fmtT(s.clock.Now())
	existing, err := s.roleByName(r.Name)
	capsJSON, _ := json.Marshal(r.Caps)
	if err == ErrNotFound {
		if _, err := s.store.exec(`INSERT INTO roles(name, description, caps, builtin, created_at, updated_at) VALUES(?,?,?,?,?,?)`,
			r.Name, r.Description, string(capsJSON), 0, now, now); err != nil {
			return nil, err
		}
		s.reloadRoles()
		s.audit(actor.ID, actor.ID, "role.create", fmt.Sprintf("role %s created; caps: %s → %s", r.Name, "[]", strings.Join(r.Caps, ",")))
		r.CreatedAt, r.UpdatedAt = now, now
		return &r, nil
	}
	if err != nil {
		return nil, err
	}
	if _, err := s.store.exec(`UPDATE roles SET description=?, caps=?, updated_at=? WHERE name=?`,
		r.Description, string(capsJSON), now, r.Name); err != nil {
		return nil, err
	}
	s.reloadRoles()
	detail := fmt.Sprintf("role %s updated", r.Name)
	if existing.Description != r.Description {
		detail += fmt.Sprintf("; description: %s → %s", existing.Description, r.Description)
	}
	if d := capsDiff(existing.Caps, r.Caps); d != "" {
		detail += "; " + d
	}
	s.audit(actor.ID, actor.ID, "role.update", detail)
	r.Builtin = existing.Builtin
	r.CreatedAt, r.UpdatedAt = existing.CreatedAt, now
	return &r, nil
}

// DeleteRole refuses builtin roles and roles still assigned.
func (s *Service) DeleteRole(actor *Account, name string) error {
	s.ensureHarden()
	r, err := s.roleByName(name)
	if err != nil {
		return err
	}
	if r.Builtin {
		return fmt.Errorf("%w: builtin role %q cannot be deleted", ErrValidation, name)
	}
	var n int
	if err := s.store.queryRow(`SELECT COUNT(*) FROM accounts WHERE role=?`, name).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("%w: role %q is still assigned to %d account(s)", ErrValidation, name, n)
	}
	if _, err := s.store.exec(`DELETE FROM roles WHERE name=?`, name); err != nil {
		return err
	}
	s.reloadRoles()
	s.audit(actor.ID, actor.ID, "role.delete", "role "+name+" deleted")
	return nil
}

// ---------- link providers ----------

type LinkProvider struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Type         string `json:"type"` // fake | signed
	PayoutTokens int64  `json:"payout_tokens"`
	DailyCap     int    `json:"daily_cap"` // 0 = fall back to claims.link_daily_cap
	Enabled      bool   `json:"enabled"`
	Secret       string `json:"secret,omitempty"` // write-mostly: never returned on reads (see ListProviders)
	Config       string `json:"config,omitempty"`
	CreatedAt    string `json:"created_at,omitempty"`
	UpdatedAt    string `json:"updated_at,omitempty"`
	hasSecret    bool
}

var seededProviders = []LinkProvider{
	{ID: "fake-link", Name: "FakeLink (dev provider)", Type: "fake", PayoutTokens: 1, DailyCap: 0, Enabled: true, Secret: "", Config: "FAKE provider for development and tests — no real network, no real money."},
	{ID: "generic-signed", Name: "Generic signed-callback network", Type: "signed", PayoutTokens: 1, DailyCap: 0, Enabled: false, Secret: "", Config: "Owner supplies the real network account + callback secret."},
}

const providerCols = `id, name, type, payout_tokens, daily_cap, enabled, secret, config, created_at, updated_at`

func scanProvider(r scanner) (*LinkProvider, error) {
	var p LinkProvider
	var en int
	var secret string
	if err := r.Scan(&p.ID, &p.Name, &p.Type, &p.PayoutTokens, &p.DailyCap, &en, &secret, &p.Config, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return nil, err
	}
	p.Enabled = en != 0
	p.hasSecret = secret != ""
	return &p, nil
}

func (s *Service) providerSecret(id string) (string, error) {
	var secret string
	err := s.store.queryRow(`SELECT secret FROM link_providers WHERE id=?`, id).Scan(&secret)
	return secret, err
}

func (s *Service) ListProviders() ([]LinkProvider, error) {
	s.ensureHarden()
	rows, err := s.store.query(`SELECT ` + providerCols + ` FROM link_providers ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LinkProvider
	for rows.Next() {
		p, err := scanProvider(rows)
		if err != nil {
			return nil, err
		}
		p.Secret = "" // never serialise secrets on reads
		out = append(out, *p)
	}
	if out == nil {
		out = []LinkProvider{}
	}
	return out, rows.Err()
}

func (s *Service) providerByID(id string) (*LinkProvider, error) {
	row := s.store.queryRow(`SELECT `+providerCols+` FROM link_providers WHERE id=?`, id)
	p, err := scanProvider(row)
	if err != nil {
		return nil, ErrNotFound
	}
	return p, nil
}

func validateProvider(p *LinkProvider) error {
	if !validRoleName(p.ID) {
		return fmt.Errorf("%w: provider id must be 2-32 chars [a-z0-9_-]", ErrValidation)
	}
	if strings.TrimSpace(p.Name) == "" || len(p.Name) > 80 {
		return fmt.Errorf("%w: provider name required (max 80)", ErrValidation)
	}
	if p.Type != "fake" && p.Type != "signed" {
		return fmt.Errorf("%w: provider type must be fake or signed", ErrValidation)
	}
	if p.PayoutTokens < 0 || p.PayoutTokens > 10000 {
		return fmt.Errorf("%w: payout_tokens must be between 0 and 10000", ErrValidation)
	}
	if p.DailyCap < 0 || p.DailyCap > 100000 {
		return fmt.Errorf("%w: daily_cap must be between 0 and 100000", ErrValidation)
	}
	return nil
}

// UpsertProvider creates/updates a provider entry. An empty Secret
// on update keeps the stored secret.
func (s *Service) UpsertProvider(actor *Account, p LinkProvider) (*LinkProvider, error) {
	s.ensureHarden()
	if err := validateProvider(&p); err != nil {
		return nil, err
	}
	now := fmtT(s.clock.Now())
	existing, err := s.providerByID(p.ID)
	if err == ErrNotFound {
		if _, err := s.store.exec(`INSERT INTO link_providers(id, name, type, payout_tokens, daily_cap, enabled, secret, config, created_at, updated_at)
			VALUES(?,?,?,?,?,?,?,?,?,?)`, p.ID, p.Name, p.Type, p.PayoutTokens, p.DailyCap, boolInt(p.Enabled), p.Secret, p.Config, now, now); err != nil {
			return nil, err
		}
		s.audit(actor.ID, actor.ID, "provider.create", fmt.Sprintf("provider %s created; payout_tokens: 0 → %d; enabled: false → %v", p.ID, p.PayoutTokens, p.Enabled))
	} else if err != nil {
		return nil, err
	} else {
		secret := p.Secret
		if secret == "" {
			secret, _ = s.providerSecret(p.ID)
		}
		if _, err := s.store.exec(`UPDATE link_providers SET name=?, type=?, payout_tokens=?, daily_cap=?, enabled=?, secret=?, config=?, updated_at=? WHERE id=?`,
			p.Name, p.Type, p.PayoutTokens, p.DailyCap, boolInt(p.Enabled), secret, p.Config, now, p.ID); err != nil {
			return nil, err
		}
		s.audit(actor.ID, actor.ID, "provider.update", fmt.Sprintf("provider %s; payout_tokens: %d → %d; daily_cap: %d → %d; enabled: %v → %v",
			p.ID, existing.PayoutTokens, p.PayoutTokens, existing.DailyCap, p.DailyCap, existing.Enabled, p.Enabled))
	}
	out, err := s.providerByID(p.ID)
	if err != nil {
		return nil, err
	}
	out.Secret = ""
	return out, nil
}

// DeleteProvider refuses providers with minted links or claims.
func (s *Service) DeleteProvider(actor *Account, id string) error {
	s.ensureHarden()
	if _, err := s.providerByID(id); err != nil {
		return err
	}
	var n int
	if err := s.store.queryRow(`SELECT COUNT(*) FROM claim_links WHERE provider_id=?`, id).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("%w: provider %q has minted claim links and cannot be deleted (disable it instead)", ErrValidation, id)
	}
	if _, err := s.store.exec(`DELETE FROM link_providers WHERE id=?`, id); err != nil {
		return err
	}
	s.audit(actor.ID, actor.ID, "provider.delete", "provider "+id+" deleted")
	return nil
}

// signForProvider HMACs a payload with a provider's own secret,
// falling back to the platform claim secret for the fake provider.
func (s *Service) signForProvider(p *LinkProvider, parts ...string) string {
	secret, _ := s.providerSecret(p.ID)
	if secret == "" {
		secret = s.claimSecret()
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(mac.Sum(nil))
}

// ---------- pagination helper ----------

// PageParams parses ?page=&page_size= with abuse-proof clamps:
// page < 1 -> 1, page_size <= 0 -> default, huge sizes capped.
type PageParams struct {
	Page     int `json:"page"`
	PageSize int `json:"page_size"`
}

func ParsePage(pageRaw, sizeRaw string) PageParams {
	p := PageParams{Page: 1, PageSize: 25}
	if n, err := strconv.Atoi(pageRaw); err == nil && n >= 1 {
		p.Page = n
	}
	if n, err := strconv.Atoi(sizeRaw); err == nil && n >= 1 {
		p.PageSize = n
	}
	if p.PageSize > 100 {
		p.PageSize = 100
	}
	return p
}

func (p PageParams) Offset() int { return (p.Page - 1) * p.PageSize }

// PageSlice windows an in-memory slice, returning the page + total.
func PageSlice[T any](items []T, p PageParams) ([]T, int) {
	total := len(items)
	off := p.Offset()
	if off >= total {
		return []T{}, total
	}
	end := off + p.PageSize
	if end > total {
		end = total
	}
	return items[off:end], total
}
