package scp

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	_ "github.com/lib/pq"
	_ "github.com/mattn/go-sqlite3"
)

// DECIDED starter pool (owner, Plan v2): 1 core CPU (100%), 1 GB RAM, 10 GB disk.
const (
	StarterCPUPercent = 100
	StarterRAMMB      = 1024
	StarterDiskMB     = 10240
	// DECIDED: linking Discord adds +1 GB RAM while linked.
	DiscordBonusRAMMB = 1024
	// DECIDED: VMs reserve at 2x from the pool.
	VMCostMultiplier = 2
)

type Account struct {
	ID              string `json:"id"`
	Username        string `json:"username"`
	Role            string `json:"role"` // user | admin
	DiscordUsername string `json:"discord_username,omitempty"`
	DiscordLinked   bool   `json:"discord_linked"`
	// Phase 5: membership tier (free | plus | premium). Phase 5 only
	// wired the tier into queue priority and the Runtime token rate.
	Tier string `json:"tier"`
	// Phase 6: real membership state behind the tier — where it came
	// from (tokens | cash_fake | admin), when it runs, and whether it
	// auto-renews from Tokens at expiry (owner-enabled flag; default
	// off). ReviewState is the enforcement ladder's level-3/4 marker
	// ("" | "review" | "terminated"). AltSignal is the placeholder
	// field alt-account signals land in (Phase 6 enforcement wiring).
	MembershipSource    string     `json:"membership_source,omitempty"`
	MembershipStartsAt  *time.Time `json:"membership_starts_at,omitempty"`
	MembershipEndsAt    *time.Time `json:"membership_ends_at,omitempty"`
	MembershipAutoRenew bool       `json:"membership_auto_renew"`
	ReviewState         string     `json:"review_state,omitempty"`
	AltSignal           string     `json:"alt_signal,omitempty"`
	CreatedAt           time.Time  `json:"created_at"`

	passwordHash string
	// Runtime clock state (Phase 5), materialised by settlement.
	runtimeSeconds  int64
	runtimeUpdated  time.Time
	runtimeLapsedAt time.Time
}

type Workload struct {
	ID         string `json:"id"`
	AccountID  string `json:"-"`
	Name       string `json:"name"`
	Kind       string `json:"kind"` // game | container | vm
	CPUPercent int    `json:"cpu_percent"`
	RAMMB      int    `json:"ram_mb"`
	DiskMB     int    `json:"disk_mb"`
	State      string `json:"state"` // creating | running | stopped | suspended | deleting(deleted row removed)
	ProviderID string `json:"provider_id,omitempty"`
	// Driver records which provisioner created this workload
	// ("mock" | "proxmox" | "agent"); NodeID is the registered node it
	// lives on ("" for the mock driver). Phase 2/3.
	Driver string `json:"driver,omitempty"`
	NodeID string `json:"node_id,omitempty"`
	// Phase 3: game/app workloads created from a template carry the
	// template id, the container image, the host ports allocated from
	// the platform range, and the effective environment.
	TemplateID string            `json:"template_id,omitempty"`
	Image      string            `json:"image,omitempty"`
	// Design4: for containers created from a sandbox OS template,
	// the Proxmox vztmpl reference the LXC driver must use as
	// ostemplate (persisted: a queued container is only created on
	// the node at queue release, long after the create call).
	LXCTemplate string `json:"lxc_template,omitempty"`
	Ports      []int             `json:"ports,omitempty"`
	Env        map[string]string `json:"env,omitempty"`
	// Phase 4: VM (KVM) cloud-init identity. CIUser and SSHKeys are
	// public material and are stored; CIPassword is write-only — it is
	// passed to the driver at create time and NEVER persisted or
	// serialised. VMTemplateVMID / VMTemplateDiskMB are transient
	// driver inputs resolved from the VM template catalogue.
	CIUser           string `json:"ci_user,omitempty"`
	SSHKeys          string `json:"ssh_keys,omitempty"`
	CIPassword       string `json:"-"`
	VMTemplateVMID   int    `json:"-"`
	VMTemplateDiskMB int    `json:"-"`
	// Phase 5: lifecycle automation state.
	// LastActivityAt drives limbo (game workloads). QueuedAt /
	// QueuePriority drive the start queue. LimboSince / HibernatedAt
	// anchor the parked -> hibernated -> deleted countdowns.
	// RuntimeHold marks a VPS-kind workload stopped by a Runtime lapse.
	LastActivityAt time.Time  `json:"last_activity_at"`
	QueuedAt       *time.Time `json:"queued_at,omitempty"`
	QueuePriority  int        `json:"queue_priority"`
	LimboSince     *time.Time `json:"limbo_since,omitempty"`
	HibernatedAt   *time.Time `json:"hibernated_at,omitempty"`
	RuntimeHold    bool       `json:"runtime_hold,omitempty"`
	wasRunning     bool
	// Phase 7: paid dedicated workloads (Plan v2 §12 rail 3). A paid
	// workload is billed monthly from Funds instead of the free pool:
	// Paid marks it, PriceCents is the monthly price in EUR cents,
	// BillingState is "active" | "past_due" | "cancelled",
	// NextChargeAt is the next renewal (or, when cancelled, the end
	// of the paid period), PastDueSince anchors the 3-day
	// suspend-then-delete path. Paid workloads consume NO pool, burn
	// NO Runtime, are never queued, limbo-parked, allowance-cut or
	// enforcement-suspended (Plan v2 §10/§12).
	Paid       bool  `json:"paid,omitempty"`
	PriceCents int64 `json:"price_cents,omitempty"`
	// Altare pass (Part B): transient strict-limit driver inputs,
	// resolved from config at create/resize time, never persisted:
	// LXCSwapMB is the swap the LXC driver must enforce (default 0),
	// DockerPidsLimit the PidsLimit the agent must set.
	LXCSwapMB       int        `json:"-"`
	DockerPidsLimit int64      `json:"-"`
	BillingState    string     `json:"billing_state,omitempty"`
	NextChargeAt    *time.Time `json:"next_charge_at,omitempty"`
	PastDueSince    *time.Time `json:"past_due_since,omitempty"`
	// Computed read-model fields (set on List/Get, never persisted):
	// queue position in the fairness order, idle age, and the next
	// limbo transition deadlines for the parked/hibernated states.
	QueuePosition int        `json:"queue_position,omitempty"`
	IdleSeconds   int64      `json:"idle_seconds,omitempty"`
	HibernatesAt  *time.Time `json:"hibernates_at,omitempty"`
	DeletesAt     *time.Time `json:"deletes_at,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

// Backup is one user backup of a game/app workload (Phase 5). The
// archive itself lives behind the driver (agent data dir / mock
// record); ArchiveRef is the driver-side handle, SizeBytes its size.
type Backup struct {
	ID         string    `json:"id"`
	AccountID  string    `json:"-"`
	WorkloadID string    `json:"workload_id"`
	Name       string    `json:"name"`
	ArchiveRef string    `json:"archive_ref"`
	SizeBytes  int64     `json:"size_bytes"`
	CreatedAt  time.Time `json:"created_at"`
}

// Cost returns the pool reservation for this workload (VM = 2x, DECIDED).
// Phase 7: a PAID workload reserves nothing from the free pool — it is
// billed in Funds instead (Plan v2 §12 rail 3).
func (w *Workload) Cost() (cpu, ram, disk int) {
	if w.Paid {
		return 0, 0, 0
	}
	m := 1
	if w.Kind == "vm" {
		m = int(vmCostMult.Load())
	}
	return w.CPUPercent * m, w.RAMMB * m, w.DiskMB * m
}

// Payment is one provider checkout for real-money Funds credit
// (Phase 7). The row exists BEFORE the provider confirms — the same
// "a claim exists as a row before it can pay" rule as Plan v2 §14 —
// and only a signed "paid" callback moves it to state "paid" and
// credits the Funds ledger (exactly once; see money.go).
// State: pending | paid | failed | cancelled | refunded.
// RefundBlockedReason records why a refund was refused (the Funds
// were already spent) so the block is visible to admins and support
// instead of a silent failure.
type Payment struct {
	ID                  string     `json:"id"`
	AccountID           string     `json:"-"`
	Provider            string     `json:"provider"`
	ProviderRef         string     `json:"provider_ref"`
	ProviderPaymentID   string     `json:"provider_payment_id,omitempty"`
	Kind                string     `json:"kind"` // topup
	AmountCents         int64      `json:"amount_cents"`
	State               string     `json:"state"`
	RefundBlockedReason string     `json:"refund_blocked_reason,omitempty"`
	CreatedAt           time.Time  `json:"created_at"`
	PaidAt              *time.Time `json:"paid_at,omitempty"`
	RefundedAt          *time.Time `json:"refunded_at,omitempty"`
}

// Snapshot is one paid VPS snapshot (Phase 7; Plan v2 §4 paid
// add-on). The snapshot itself lives on the node behind the driver
// (ProviderRef is the driver-side handle — the Proxmox snapshot
// name); this row carries the billing: PriceCents per 30-day month,
// NextChargeAt the next renewal.
type Snapshot struct {
	ID           string     `json:"id"`
	AccountID    string     `json:"-"`
	WorkloadID   string     `json:"workload_id"`
	Name         string     `json:"name"`
	ProviderRef  string     `json:"provider_ref"`
	PriceCents   int64      `json:"price_cents"`
	NextChargeAt *time.Time `json:"next_charge_at,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
}

type LedgerEntry struct {
	ID             int64     `json:"id"`
	AccountID      string    `json:"account_id"`
	Currency       string    `json:"currency"` // credits | tokens | funds
	Amount         int64     `json:"amount"`   // signed; funds are EUR cents
	Reason         string    `json:"reason"`
	IdempotencyKey string    `json:"idempotency_key"`
	CreatedAt      time.Time `json:"created_at"`
}

type Suspension struct {
	ID        string `json:"id"`
	AccountID string `json:"account_id"`
	Reason    string `json:"reason"`
	// Level is the enforcement-ladder level (Phase 6): 1 = automatic
	// 1 hour (DECIDED), 2 = 24 hours, 3 = until human review,
	// 4 = termination. Phase 1-5 suspensions are all level 1.
	Level     int        `json:"level"`
	StartedAt time.Time  `json:"started_at"`
	EndsAt    time.Time  `json:"ends_at"`
	LiftedAt  *time.Time `json:"lifted_at,omitempty"`
}

type StandingEntry struct {
	ID        int64     `json:"id"`
	AccountID string    `json:"account_id"`
	Kind      string    `json:"kind"` // suspension | suspension_lifted | note
	Reason    string    `json:"reason"`
	CreatedAt time.Time `json:"created_at"`
}

type AuditEntry struct {
	ID        int64     `json:"id"`
	AccountID string    `json:"account_id"`
	ActorID   string    `json:"actor_id"`
	Action    string    `json:"action"`
	Detail    string    `json:"detail"`
	CreatedAt time.Time `json:"created_at"`
	// Username is a read-model convenience populated only by the
	// Phase 8 admin audit viewer (joined from accounts); AuditFor
	// leaves it empty.
	Username string `json:"username,omitempty"`
}

// Node is a registered fleet host (Phase 2 telemetry). A node with
// Driver "proxmox" is a Proxmox VE host the LXC driver can provision on;
// "mock" nodes exist for dev/tests. Capacity is what the operator says the
// host offers the platform; Used* is what the node's heartbeat reports.
type Node struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Driver         string `json:"driver"` // mock | proxmox | agent
	Endpoint       string `json:"endpoint,omitempty"`
	PVENode        string `json:"pve_node,omitempty"`
	CapacityCPU    int    `json:"capacity_cpu_percent"`
	CapacityRAMMB  int    `json:"capacity_ram_mb"`
	CapacityDiskMB int    `json:"capacity_disk_mb"`
	UsedCPU        int    `json:"used_cpu_percent"`
	UsedRAMMB      int    `json:"used_ram_mb"`
	UsedDiskMB     int    `json:"used_disk_mb"`
	RunningCount   int    `json:"running_count"`
	// Location is the node's region label (Altare pass): the wizard's
	// Region & Node step groups nodes by it. Empty = the platform
	// default region from config.
	Location        string     `json:"location,omitempty"`
	Status          string     `json:"status"` // online | offline (derived from heartbeat age)
	LastHeartbeatAt *time.Time `json:"last_heartbeat_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	secretHash      string
	apiToken        string
}

// Store is the repository layer. Phase 1 ran on SQLite for dev/tests;
// Phase 2 adds a real PostgreSQL driver alongside it. All SQL in the
// service goes through the exec/query/queryRow/insertID helpers, which
// rebind `?` placeholders to `$n` on Postgres, so business logic never
// sees the dialect difference.
type Store struct {
	db     *sql.DB
	driver string // sqlite | postgres
}

func NewStore(dsn string) (*Store, error) {
	return NewStoreWithDriver("sqlite", dsn)
}

// NewStoreWithDriver opens a Store on "sqlite" (DSN = file path / :memory:)
// or "postgres" (DSN = lib/pq connection string).
func NewStoreWithDriver(driver, dsn string) (*Store, error) {
	sqlDriver := "sqlite3"
	switch driver {
	case "sqlite":
		sqlDriver = "sqlite3"
	case "postgres":
		sqlDriver = "postgres"
	default:
		return nil, fmt.Errorf("unknown store driver %q", driver)
	}
	db, err := sql.Open(sqlDriver, dsn)
	if err != nil {
		return nil, err
	}
	if driver == "sqlite" {
		db.SetMaxOpenConns(1) // SQLite: single writer; also serialises pool math at the DB layer.
	}
	return newStoreWithDB(driver, db)
}

func newStoreWithDB(driver string, db *sql.DB) (*Store, error) {
	s := &Store{db: db, driver: driver}
	if err := s.migrate(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }
func (s *Store) DB() *sql.DB  { return s.db }
func (s *Store) Driver() string {
	return s.driver
}

// rebind converts `?` placeholders to Postgres `$n` form when needed.
func (s *Store) rebind(q string) string {
	if s.driver != "postgres" {
		return q
	}
	var b strings.Builder
	n := 0
	for _, r := range q {
		if r == '?' {
			n++
			fmt.Fprintf(&b, "$%d", n)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (s *Store) exec(q string, args ...any) (sql.Result, error) {
	return s.db.Exec(s.rebind(q), args...)
}

func (s *Store) query(q string, args ...any) (*sql.Rows, error) {
	return s.db.Query(s.rebind(q), args...)
}

func (s *Store) queryRow(q string, args ...any) *sql.Row {
	return s.db.QueryRow(s.rebind(q), args...)
}

// insertID runs an INSERT and returns the generated integer id.
// SQLite: LastInsertId. Postgres: appends RETURNING id (lib/pq does not
// support LastInsertId).
func (s *Store) insertID(q string, args ...any) (int64, error) {
	if s.driver == "postgres" {
		var id int64
		err := s.db.QueryRow(s.rebind(q)+" RETURNING id", args...).Scan(&id)
		return id, err
	}
	res, err := s.db.Exec(s.rebind(q), args...)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// isUniqueViolation reports whether err is a unique-constraint failure in
// either dialect (SQLite: "UNIQUE constraint failed"; Postgres/lib/pq:
// "duplicate key value violates unique constraint").
func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	m := err.Error()
	return strings.Contains(m, "UNIQUE") || strings.Contains(m, "duplicate key")
}

func (s *Store) migrate() error {
	// Auto-increment spelling is the one DDL difference between dialects.
	autoID := "INTEGER PRIMARY KEY AUTOINCREMENT"
	if s.driver == "postgres" {
		autoID = "BIGSERIAL PRIMARY KEY"
	}
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS accounts(
			id TEXT PRIMARY KEY, username TEXT UNIQUE NOT NULL, password_hash TEXT NOT NULL,
			role TEXT NOT NULL DEFAULT 'user', discord_username TEXT NOT NULL DEFAULT '',
			tier TEXT NOT NULL DEFAULT 'free',
			runtime_seconds INTEGER NOT NULL DEFAULT 259200,
			runtime_updated_at TEXT NOT NULL DEFAULT '', runtime_lapsed_at TEXT NOT NULL DEFAULT '',
			membership_source TEXT NOT NULL DEFAULT '', membership_starts_at TEXT NOT NULL DEFAULT '',
			membership_ends_at TEXT NOT NULL DEFAULT '', membership_auto_renew INTEGER NOT NULL DEFAULT 0,
			review_state TEXT NOT NULL DEFAULT '', alt_signal TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS sessions(
			token_hash TEXT PRIMARY KEY, account_id TEXT NOT NULL, created_at TEXT NOT NULL, expires_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS workloads(
			id TEXT PRIMARY KEY, account_id TEXT NOT NULL, name TEXT NOT NULL, kind TEXT NOT NULL,
			cpu_percent INTEGER NOT NULL, ram_mb INTEGER NOT NULL, disk_mb INTEGER NOT NULL,
			state TEXT NOT NULL, provider_id TEXT NOT NULL DEFAULT '', suspended_by TEXT NOT NULL DEFAULT '',
			driver TEXT NOT NULL DEFAULT '', node_id TEXT NOT NULL DEFAULT '',
			template_id TEXT NOT NULL DEFAULT '', image TEXT NOT NULL DEFAULT '',
			lxc_template TEXT NOT NULL DEFAULT '',
			ports TEXT NOT NULL DEFAULT '', env TEXT NOT NULL DEFAULT '',
			ci_user TEXT NOT NULL DEFAULT '', ssh_keys TEXT NOT NULL DEFAULT '',
			last_activity_at TEXT NOT NULL DEFAULT '', queued_at TEXT NOT NULL DEFAULT '',
			queue_priority INTEGER NOT NULL DEFAULT 0,
			limbo_since TEXT NOT NULL DEFAULT '', hibernated_at TEXT NOT NULL DEFAULT '',
			runtime_hold INTEGER NOT NULL DEFAULT 0, was_running INTEGER NOT NULL DEFAULT 0,
			paid INTEGER NOT NULL DEFAULT 0, price_cents INTEGER NOT NULL DEFAULT 0,
			billing_state TEXT NOT NULL DEFAULT '', next_charge_at TEXT NOT NULL DEFAULT '',
			past_due_since TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS backups(
			id TEXT PRIMARY KEY, account_id TEXT NOT NULL, workload_id TEXT NOT NULL,
			name TEXT NOT NULL, archive_ref TEXT NOT NULL DEFAULT '',
			size_bytes INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS ledger_entries(
			id ` + autoID + `, account_id TEXT NOT NULL, currency TEXT NOT NULL,
			amount INTEGER NOT NULL, reason TEXT NOT NULL, idempotency_key TEXT NOT NULL,
			created_at TEXT NOT NULL, UNIQUE(account_id, currency, idempotency_key))`,
		`CREATE TABLE IF NOT EXISTS suspensions(
			id TEXT PRIMARY KEY, account_id TEXT NOT NULL, reason TEXT NOT NULL,
			level INTEGER NOT NULL DEFAULT 1,
			started_at TEXT NOT NULL, ends_at TEXT NOT NULL, lifted_at TEXT)`,
		`CREATE TABLE IF NOT EXISTS standing_entries(
			id ` + autoID + `, account_id TEXT NOT NULL, kind TEXT NOT NULL,
			reason TEXT NOT NULL, created_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS audit_log(
			id ` + autoID + `, account_id TEXT NOT NULL, actor_id TEXT NOT NULL,
			action TEXT NOT NULL, detail TEXT NOT NULL, created_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS nodes(
			id TEXT PRIMARY KEY, name TEXT UNIQUE NOT NULL, driver TEXT NOT NULL DEFAULT 'mock',
			endpoint TEXT NOT NULL DEFAULT '', pve_node TEXT NOT NULL DEFAULT '',
			api_token TEXT NOT NULL DEFAULT '', secret_hash TEXT NOT NULL DEFAULT '',
			capacity_cpu INTEGER NOT NULL DEFAULT 0, capacity_ram_mb INTEGER NOT NULL DEFAULT 0,
			capacity_disk_mb INTEGER NOT NULL DEFAULT 0,
			used_cpu INTEGER NOT NULL DEFAULT 0, used_ram_mb INTEGER NOT NULL DEFAULT 0,
			used_disk_mb INTEGER NOT NULL DEFAULT 0, running_count INTEGER NOT NULL DEFAULT 0,
			location TEXT NOT NULL DEFAULT '',
			last_heartbeat_at TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL)`,
		// Phase 6 tables: economy + claims + enforcement.
		`CREATE TABLE IF NOT EXISTS store_purchases(
			id TEXT PRIMARY KEY, account_id TEXT NOT NULL, item_id TEXT NOT NULL,
			step INTEGER NOT NULL, price INTEGER NOT NULL, created_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS claims(
			id TEXT PRIMARY KEY, account_id TEXT NOT NULL, type TEXT NOT NULL,
			provider_ref TEXT NOT NULL DEFAULT '', state TEXT NOT NULL DEFAULT 'pending',
			amount INTEGER NOT NULL DEFAULT 0, currency TEXT NOT NULL DEFAULT '',
			detail TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL,
			paid_at TEXT NOT NULL DEFAULT '', reversed_at TEXT NOT NULL DEFAULT '')`,
		`CREATE TABLE IF NOT EXISTS claim_tokens(
			token_hash TEXT PRIMARY KEY, account_id TEXT NOT NULL,
			created_at TEXT NOT NULL, expires_at TEXT NOT NULL, used_at TEXT NOT NULL DEFAULT '')`,
		`CREATE TABLE IF NOT EXISTS invites(
			id TEXT PRIMARY KEY, inviter_id TEXT NOT NULL, invited_id TEXT NOT NULL,
			state TEXT NOT NULL DEFAULT 'pending', created_at TEXT NOT NULL,
			paid_at TEXT NOT NULL DEFAULT '')`,
		// Phase 7 tables: provider payments (Funds top-ups) + paid
		// VPS snapshots.
		`CREATE TABLE IF NOT EXISTS payments(
			id TEXT PRIMARY KEY, account_id TEXT NOT NULL, provider TEXT NOT NULL DEFAULT '',
			provider_ref TEXT NOT NULL DEFAULT '', provider_payment_id TEXT NOT NULL DEFAULT '',
			kind TEXT NOT NULL DEFAULT 'topup', amount_cents INTEGER NOT NULL DEFAULT 0,
			state TEXT NOT NULL DEFAULT 'pending', refund_blocked_reason TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL, paid_at TEXT NOT NULL DEFAULT '',
			refunded_at TEXT NOT NULL DEFAULT '')`,
		`CREATE TABLE IF NOT EXISTS snapshots(
			id TEXT PRIMARY KEY, account_id TEXT NOT NULL, workload_id TEXT NOT NULL,
			name TEXT NOT NULL, provider_ref TEXT NOT NULL DEFAULT '',
			price_cents INTEGER NOT NULL DEFAULT 0, next_charge_at TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL)`,
		// Phase 8 tables: support tickets (threads + per-viewer read
		// markers for the unread badges). Attachments are out of scope.
		`CREATE TABLE IF NOT EXISTS tickets(
			id TEXT PRIMARY KEY, account_id TEXT NOT NULL, subject TEXT NOT NULL,
			category TEXT NOT NULL DEFAULT 'general', status TEXT NOT NULL DEFAULT 'open',
			standing_entry_id INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS ticket_messages(
			id ` + autoID + `, ticket_id TEXT NOT NULL, author_id TEXT NOT NULL,
			author_role TEXT NOT NULL DEFAULT 'user', body TEXT NOT NULL,
			created_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS ticket_reads(
			ticket_id TEXT NOT NULL, account_id TEXT NOT NULL,
			last_read_id INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY(ticket_id, account_id))`,
		// Hardening phase tables: entry-based configuration, roles,
		// link providers, DB-backed catalogues, minted claim links.
		`CREATE TABLE IF NOT EXISTS config_entries(
			key TEXT PRIMARY KEY, value TEXT NOT NULL DEFAULT '',
			updated_by TEXT NOT NULL DEFAULT '', updated_at TEXT NOT NULL DEFAULT '')`,
		`CREATE TABLE IF NOT EXISTS roles(
			name TEXT PRIMARY KEY, description TEXT NOT NULL DEFAULT '',
			caps TEXT NOT NULL DEFAULT '[]', builtin INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL DEFAULT '', updated_at TEXT NOT NULL DEFAULT '')`,
		`CREATE TABLE IF NOT EXISTS link_providers(
			id TEXT PRIMARY KEY, name TEXT NOT NULL, type TEXT NOT NULL DEFAULT 'fake',
			payout_tokens INTEGER NOT NULL DEFAULT 1, daily_cap INTEGER NOT NULL DEFAULT 0,
			enabled INTEGER NOT NULL DEFAULT 1, secret TEXT NOT NULL DEFAULT '',
			config TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL DEFAULT '',
			updated_at TEXT NOT NULL DEFAULT '')`,
		`CREATE TABLE IF NOT EXISTS store_items(
			id TEXT PRIMARY KEY, name TEXT NOT NULL DEFAULT '',
			cpu_percent INTEGER NOT NULL DEFAULT 0, ram_mb INTEGER NOT NULL DEFAULT 0,
			disk_mb INTEGER NOT NULL DEFAULT 0, base_price INTEGER NOT NULL DEFAULT 0,
			cap_purchases INTEGER NOT NULL DEFAULT 0, enabled INTEGER NOT NULL DEFAULT 1,
			created_at TEXT NOT NULL DEFAULT '', updated_at TEXT NOT NULL DEFAULT '')`,
		`CREATE TABLE IF NOT EXISTS tpl_game(
			id TEXT PRIMARY KEY, name TEXT NOT NULL DEFAULT '', description TEXT NOT NULL DEFAULT '',
			image TEXT NOT NULL DEFAULT '', container_ports TEXT NOT NULL DEFAULT '[]',
			env TEXT NOT NULL DEFAULT '{}',
			min_cpu INTEGER NOT NULL DEFAULT 0, min_ram_mb INTEGER NOT NULL DEFAULT 0,
			min_disk_mb INTEGER NOT NULL DEFAULT 0, def_cpu INTEGER NOT NULL DEFAULT 0,
			def_ram_mb INTEGER NOT NULL DEFAULT 0, def_disk_mb INTEGER NOT NULL DEFAULT 0,
			enabled INTEGER NOT NULL DEFAULT 1,
			created_at TEXT NOT NULL DEFAULT '', updated_at TEXT NOT NULL DEFAULT '')`,
		`CREATE TABLE IF NOT EXISTS tpl_os(
			id TEXT PRIMARY KEY, name TEXT NOT NULL DEFAULT '', description TEXT NOT NULL DEFAULT '',
			family TEXT NOT NULL DEFAULT '', lxc_template TEXT NOT NULL DEFAULT '',
			docker_image TEXT NOT NULL DEFAULT '',
			min_cpu INTEGER NOT NULL DEFAULT 0, min_ram_mb INTEGER NOT NULL DEFAULT 0,
			min_disk_mb INTEGER NOT NULL DEFAULT 0, def_cpu INTEGER NOT NULL DEFAULT 0,
			def_ram_mb INTEGER NOT NULL DEFAULT 0, def_disk_mb INTEGER NOT NULL DEFAULT 0,
			enabled INTEGER NOT NULL DEFAULT 1,
			created_at TEXT NOT NULL DEFAULT '', updated_at TEXT NOT NULL DEFAULT '')`,
		`CREATE TABLE IF NOT EXISTS tpl_vm(
			id TEXT PRIMARY KEY, name TEXT NOT NULL DEFAULT '', description TEXT NOT NULL DEFAULT '',
			os_type TEXT NOT NULL DEFAULT '', template_vmid INTEGER NOT NULL DEFAULT 0,
			disk_mb INTEGER NOT NULL DEFAULT 0,
			min_cpu INTEGER NOT NULL DEFAULT 0, min_ram_mb INTEGER NOT NULL DEFAULT 0,
			min_disk_mb INTEGER NOT NULL DEFAULT 0, def_cpu INTEGER NOT NULL DEFAULT 0,
			def_ram_mb INTEGER NOT NULL DEFAULT 0, def_disk_mb INTEGER NOT NULL DEFAULT 0,
			enabled INTEGER NOT NULL DEFAULT 1,
			created_at TEXT NOT NULL DEFAULT '', updated_at TEXT NOT NULL DEFAULT '')`,
		`CREATE TABLE IF NOT EXISTS claim_links(
			id TEXT PRIMARY KEY, token_hash TEXT UNIQUE NOT NULL, account_id TEXT NOT NULL,
			provider_id TEXT NOT NULL, state TEXT NOT NULL DEFAULT 'minted',
			created_at TEXT NOT NULL, expires_at TEXT NOT NULL, used_at TEXT NOT NULL DEFAULT '',
			claim_id TEXT NOT NULL DEFAULT '')`,
	}
	for _, q := range stmts {
		if _, err := s.db.Exec(q); err != nil {
			return fmt.Errorf("migrate: %w", err)
		}
	}
	// Phase 2 column additions for databases created by Phase 1. The
	// CREATE above already includes them on fresh DBs; on old DBs the
	// ALTER succeeds once and then fails with "duplicate column" on
	// every later boot — that specific failure is expected, ignore it.
	for _, q := range []string{
		`ALTER TABLE workloads ADD COLUMN driver TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE workloads ADD COLUMN node_id TEXT NOT NULL DEFAULT ''`,
		// Phase 3 column additions (same pattern as Phase 2).
		`ALTER TABLE workloads ADD COLUMN template_id TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE workloads ADD COLUMN image TEXT NOT NULL DEFAULT ''`,
		// Design4 column addition (sandbox OS template reference).
		`ALTER TABLE workloads ADD COLUMN lxc_template TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE workloads ADD COLUMN ports TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE workloads ADD COLUMN env TEXT NOT NULL DEFAULT ''`,
		// Phase 4 column additions (cloud-init identity for VMs).
		`ALTER TABLE workloads ADD COLUMN ci_user TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE workloads ADD COLUMN ssh_keys TEXT NOT NULL DEFAULT ''`,
		// Phase 5 column additions (queue, limbo, runtime).
		`ALTER TABLE accounts ADD COLUMN tier TEXT NOT NULL DEFAULT 'free'`,
		`ALTER TABLE accounts ADD COLUMN runtime_seconds INTEGER NOT NULL DEFAULT 259200`,
		`ALTER TABLE accounts ADD COLUMN runtime_updated_at TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE accounts ADD COLUMN runtime_lapsed_at TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE workloads ADD COLUMN last_activity_at TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE workloads ADD COLUMN queued_at TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE workloads ADD COLUMN queue_priority INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE workloads ADD COLUMN limbo_since TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE workloads ADD COLUMN hibernated_at TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE workloads ADD COLUMN runtime_hold INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE workloads ADD COLUMN was_running INTEGER NOT NULL DEFAULT 0`,
		// Phase 6 column additions (membership state, ladder, review).
		`ALTER TABLE accounts ADD COLUMN membership_source TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE accounts ADD COLUMN membership_starts_at TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE accounts ADD COLUMN membership_ends_at TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE accounts ADD COLUMN membership_auto_renew INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE accounts ADD COLUMN review_state TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE accounts ADD COLUMN alt_signal TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE suspensions ADD COLUMN level INTEGER NOT NULL DEFAULT 1`,
		// Hardening column additions (alt-signals, ticket priority,
		// account soft-delete).
		`ALTER TABLE accounts ADD COLUMN reg_ip TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE accounts ADD COLUMN last_ip TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE accounts ADD COLUMN fingerprint TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE accounts ADD COLUMN deleted_at TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE tickets ADD COLUMN priority TEXT NOT NULL DEFAULT 'normal'`,
		// Phase 7 column additions (paid dedicated workloads).
		`ALTER TABLE workloads ADD COLUMN paid INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE workloads ADD COLUMN price_cents INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE workloads ADD COLUMN billing_state TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE workloads ADD COLUMN next_charge_at TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE workloads ADD COLUMN past_due_since TEXT NOT NULL DEFAULT ''`,
		// Altare pass column additions (node region label).
		`ALTER TABLE nodes ADD COLUMN location TEXT NOT NULL DEFAULT ''`,
	} {
		if _, err := s.db.Exec(q); err != nil && !strings.Contains(err.Error(), "duplicate column") && !strings.Contains(err.Error(), "already exists") {
			return fmt.Errorf("migrate alter: %w", err)
		}
	}
	return nil
}

func newID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func fmtT(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func parseT(s string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, s)
	return t
}
