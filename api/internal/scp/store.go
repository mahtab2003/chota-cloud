package scp

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"time"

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
	ID              string    `json:"id"`
	Username        string    `json:"username"`
	Role            string    `json:"role"` // user | admin
	DiscordUsername string    `json:"discord_username,omitempty"`
	DiscordLinked   bool      `json:"discord_linked"`
	CreatedAt       time.Time `json:"created_at"`
	passwordHash    string
}

type Workload struct {
	ID         string    `json:"id"`
	AccountID  string    `json:"-"`
	Name       string    `json:"name"`
	Kind       string    `json:"kind"` // game | container | vm
	CPUPercent int       `json:"cpu_percent"`
	RAMMB      int       `json:"ram_mb"`
	DiskMB     int       `json:"disk_mb"`
	State      string    `json:"state"` // creating | running | stopped | suspended | deleting(deleted row removed)
	ProviderID string    `json:"provider_id,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// Cost returns the pool reservation for this workload (VM = 2x, DECIDED).
func (w *Workload) Cost() (cpu, ram, disk int) {
	m := 1
	if w.Kind == "vm" {
		m = VMCostMultiplier
	}
	return w.CPUPercent * m, w.RAMMB * m, w.DiskMB * m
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
	ID        string     `json:"id"`
	AccountID string     `json:"account_id"`
	Reason    string     `json:"reason"`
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
}

// Store is the repository layer. Phase 1 runs on SQLite for dev/tests;
// PostgreSQL is the production target (docker-compose.yml) — the SQL here is
// kept portable and all access goes through this layer so the driver can be
// swapped without touching business logic.
type Store struct {
	db *sql.DB
}

func NewStore(dsn string) (*Store, error) {
	db, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // SQLite: single writer; also serialises pool math at the DB layer.
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }
func (s *Store) DB() *sql.DB  { return s.db }

func (s *Store) migrate() error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS accounts(
			id TEXT PRIMARY KEY, username TEXT UNIQUE NOT NULL, password_hash TEXT NOT NULL,
			role TEXT NOT NULL DEFAULT 'user', discord_username TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS sessions(
			token_hash TEXT PRIMARY KEY, account_id TEXT NOT NULL, created_at TEXT NOT NULL, expires_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS workloads(
			id TEXT PRIMARY KEY, account_id TEXT NOT NULL, name TEXT NOT NULL, kind TEXT NOT NULL,
			cpu_percent INTEGER NOT NULL, ram_mb INTEGER NOT NULL, disk_mb INTEGER NOT NULL,
			state TEXT NOT NULL, provider_id TEXT NOT NULL DEFAULT '', suspended_by TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS ledger_entries(
			id INTEGER PRIMARY KEY AUTOINCREMENT, account_id TEXT NOT NULL, currency TEXT NOT NULL,
			amount INTEGER NOT NULL, reason TEXT NOT NULL, idempotency_key TEXT NOT NULL,
			created_at TEXT NOT NULL, UNIQUE(account_id, currency, idempotency_key))`,
		`CREATE TABLE IF NOT EXISTS suspensions(
			id TEXT PRIMARY KEY, account_id TEXT NOT NULL, reason TEXT NOT NULL,
			started_at TEXT NOT NULL, ends_at TEXT NOT NULL, lifted_at TEXT)`,
		`CREATE TABLE IF NOT EXISTS standing_entries(
			id INTEGER PRIMARY KEY AUTOINCREMENT, account_id TEXT NOT NULL, kind TEXT NOT NULL,
			reason TEXT NOT NULL, created_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS audit_log(
			id INTEGER PRIMARY KEY AUTOINCREMENT, account_id TEXT NOT NULL, actor_id TEXT NOT NULL,
			action TEXT NOT NULL, detail TEXT NOT NULL, created_at TEXT NOT NULL)`,
	}
	for _, q := range stmts {
		if _, err := s.db.Exec(q); err != nil {
			return fmt.Errorf("migrate: %w", err)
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
