package scp

import (
	"os"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

// Postgres coverage, honestly layered:
//  1. Pure unit tests of the dialect layer (rebind, insertID) — always run.
//  2. sqlmock tests that the migration + queries emit Postgres-shaped SQL
//     against a mocked driver — always run, but they are NOT a real server.
//  3. TestPostgresRealIntegration — a REAL Postgres server, gated on
//     SCP_TEST_PG_DSN because this VM has no system Postgres. In the
//     Phase 2 run it was executed against an embedded-postgres server
//     (real initdb/postgres binaries) started as an unprivileged user;
//     see docs/PHASE2-REPORT.md for exactly how it was run.

func TestRebindPostgresPlaceholders(t *testing.T) {
	pg := &Store{driver: "postgres"}
	got := pg.rebind("SELECT * FROM t WHERE a=? AND b=? AND c=?")
	want := "SELECT * FROM t WHERE a=$1 AND b=$2 AND c=$3"
	if got != want {
		t.Fatalf("rebind = %q, want %q", got, want)
	}
	lite := &Store{driver: "sqlite"}
	if lite.rebind("SELECT ?") != "SELECT ?" {
		t.Fatal("sqlite rebind must be a no-op")
	}
}

func TestPostgresInsertIDUsesReturning(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()
	s := &Store{db: db, driver: "postgres"}
	mock.ExpectQuery(`INSERT INTO ledger_entries\(account_id, currency, amount, reason, idempotency_key, created_at\) VALUES\(\$1,\$2,\$3,\$4,\$5,\$6\) RETURNING id`).
		WithArgs("acc", "tokens", int64(500), "grant", "k1", "2026-12-04T00:00:00Z").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(42))
	id, err := s.insertID(
		`INSERT INTO ledger_entries(account_id, currency, amount, reason, idempotency_key, created_at) VALUES(?,?,?,?,?,?)`,
		"acc", "tokens", int64(500), "grant", "k1", "2026-12-04T00:00:00Z")
	if err != nil {
		t.Fatalf("insertID: %v", err)
	}
	if id != 42 {
		t.Fatalf("insertID = %d, want 42 (from RETURNING id)", id)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("expectations: %v", err)
	}
}

func TestPostgresMigrateEmitsSerialDDL(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()
	s := &Store{db: db, driver: "postgres"}
	// Every migration statement succeeds; the ledger DDL must use
	// BIGSERIAL (Postgres has no AUTOINCREMENT).
	mock.ExpectExec(`CREATE TABLE IF NOT EXISTS accounts`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`CREATE TABLE IF NOT EXISTS sessions`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`CREATE TABLE IF NOT EXISTS workloads`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`CREATE TABLE IF NOT EXISTS backups`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`BIGSERIAL PRIMARY KEY`).WillReturnResult(sqlmock.NewResult(0, 0)) // ledger_entries
	mock.ExpectExec(`CREATE TABLE IF NOT EXISTS suspensions`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`BIGSERIAL PRIMARY KEY`).WillReturnResult(sqlmock.NewResult(0, 0)) // standing_entries
	mock.ExpectExec(`BIGSERIAL PRIMARY KEY`).WillReturnResult(sqlmock.NewResult(0, 0)) // audit_log
	mock.ExpectExec(`CREATE TABLE IF NOT EXISTS nodes`).WillReturnResult(sqlmock.NewResult(0, 0))
	// Phase 6 CREATEs, same pattern.
	mock.ExpectExec(`CREATE TABLE IF NOT EXISTS store_purchases`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`CREATE TABLE IF NOT EXISTS claims`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`CREATE TABLE IF NOT EXISTS claim_tokens`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`CREATE TABLE IF NOT EXISTS invites`).WillReturnResult(sqlmock.NewResult(0, 0))
	// Phase 7 CREATEs, same pattern.
	mock.ExpectExec(`CREATE TABLE IF NOT EXISTS payments`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`CREATE TABLE IF NOT EXISTS snapshots`).WillReturnResult(sqlmock.NewResult(0, 0))
	// Phase 8 CREATEs, same pattern.
	mock.ExpectExec(`CREATE TABLE IF NOT EXISTS tickets`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`BIGSERIAL PRIMARY KEY`).WillReturnResult(sqlmock.NewResult(0, 0)) // ticket_messages
	mock.ExpectExec(`CREATE TABLE IF NOT EXISTS ticket_reads`).WillReturnResult(sqlmock.NewResult(0, 0))
	// Hardening CREATEs, same pattern.
	mock.ExpectExec(`CREATE TABLE IF NOT EXISTS config_entries`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`CREATE TABLE IF NOT EXISTS roles`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`CREATE TABLE IF NOT EXISTS link_providers`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`CREATE TABLE IF NOT EXISTS store_items`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`CREATE TABLE IF NOT EXISTS tpl_game`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`CREATE TABLE IF NOT EXISTS tpl_os`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`CREATE TABLE IF NOT EXISTS tpl_vm`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`CREATE TABLE IF NOT EXISTS claim_links`).WillReturnResult(sqlmock.NewResult(0, 0))
	// Phase 2 ALTERs fail on a fresh Postgres ("already exists" path is
	// for sqlite wording; pg returns a duplicate-column error that the
	// migrator also tolerates) — simulate success here.
	mock.ExpectExec(`ALTER TABLE workloads ADD COLUMN driver`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`ALTER TABLE workloads ADD COLUMN node_id`).WillReturnResult(sqlmock.NewResult(0, 0))
	// Phase 3 ALTERs, same pattern.
	mock.ExpectExec(`ALTER TABLE workloads ADD COLUMN template_id`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`ALTER TABLE workloads ADD COLUMN image`).WillReturnResult(sqlmock.NewResult(0, 0))
	// Design4 ALTER, same pattern.
	mock.ExpectExec(`ALTER TABLE workloads ADD COLUMN lxc_template`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`ALTER TABLE workloads ADD COLUMN ports`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`ALTER TABLE workloads ADD COLUMN env`).WillReturnResult(sqlmock.NewResult(0, 0))
	// Phase 4 ALTERs, same pattern.
	mock.ExpectExec(`ALTER TABLE workloads ADD COLUMN ci_user`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`ALTER TABLE workloads ADD COLUMN ssh_keys`).WillReturnResult(sqlmock.NewResult(0, 0))
	// Phase 5 ALTERs, same pattern.
	mock.ExpectExec(`ALTER TABLE accounts ADD COLUMN tier`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`ALTER TABLE accounts ADD COLUMN runtime_seconds`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`ALTER TABLE accounts ADD COLUMN runtime_updated_at`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`ALTER TABLE accounts ADD COLUMN runtime_lapsed_at`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`ALTER TABLE workloads ADD COLUMN last_activity_at`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`ALTER TABLE workloads ADD COLUMN queued_at`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`ALTER TABLE workloads ADD COLUMN queue_priority`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`ALTER TABLE workloads ADD COLUMN limbo_since`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`ALTER TABLE workloads ADD COLUMN hibernated_at`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`ALTER TABLE workloads ADD COLUMN runtime_hold`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`ALTER TABLE workloads ADD COLUMN was_running`).WillReturnResult(sqlmock.NewResult(0, 0))
	// Phase 6 ALTERs, same pattern.
	mock.ExpectExec(`ALTER TABLE accounts ADD COLUMN membership_source`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`ALTER TABLE accounts ADD COLUMN membership_starts_at`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`ALTER TABLE accounts ADD COLUMN membership_ends_at`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`ALTER TABLE accounts ADD COLUMN membership_auto_renew`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`ALTER TABLE accounts ADD COLUMN review_state`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`ALTER TABLE accounts ADD COLUMN alt_signal`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`ALTER TABLE suspensions ADD COLUMN level`).WillReturnResult(sqlmock.NewResult(0, 0))
	// Hardening ALTERs, same pattern.
	mock.ExpectExec(`ALTER TABLE accounts ADD COLUMN reg_ip`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`ALTER TABLE accounts ADD COLUMN last_ip`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`ALTER TABLE accounts ADD COLUMN fingerprint`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`ALTER TABLE accounts ADD COLUMN deleted_at`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`ALTER TABLE tickets ADD COLUMN priority`).WillReturnResult(sqlmock.NewResult(0, 0))
	// Phase 7 ALTERs, same pattern.
	mock.ExpectExec(`ALTER TABLE workloads ADD COLUMN paid`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`ALTER TABLE workloads ADD COLUMN price_cents`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`ALTER TABLE workloads ADD COLUMN billing_state`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`ALTER TABLE workloads ADD COLUMN next_charge_at`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`ALTER TABLE workloads ADD COLUMN past_due_since`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`ALTER TABLE nodes ADD COLUMN location`).WillReturnResult(sqlmock.NewResult(0, 0))
	if err := s.migrate(); err != nil {
		t.Fatalf("postgres migrate: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("expectations: %v", err)
	}
}

func TestPostgresRealIntegration(t *testing.T) {
	dsn := os.Getenv("SCP_TEST_PG_DSN")
	if dsn == "" {
		t.Skip("SCP_TEST_PG_DSN not set — no real Postgres server available in this environment (see PHASE2-REPORT.md)")
	}
	store, err := NewStoreWithDriver("postgres", dsn)
	if err != nil {
		t.Fatalf("postgres store: %v", err)
	}
	defer store.Close()
	// Clean slate for repeat runs.
	for _, tbl := range []string{"audit_log", "standing_entries", "suspensions", "ledger_entries", "workloads", "sessions", "accounts", "nodes"} {
		if _, err := store.exec(`DELETE FROM ` + tbl); err != nil {
			t.Fatalf("clean %s: %v", tbl, err)
		}
	}
	s := NewService(store, NewMockProvisioner(), RealClock{})
	a, err := s.CreateAccount("pguser", "password-123", "user")
	if err != nil {
		t.Fatalf("create account on pg: %v", err)
	}
	pool, err := s.PoolFor(a)
	if err != nil || pool.TotalCPU != 100 || pool.TotalRAMMB != 1024 || pool.TotalDiskMB != 10240 {
		t.Fatalf("pg pool = %+v, %v; want starter 100/1024/10240", pool, err)
	}
	if _, _, err := s.LedgerPost(a.ID, a.ID, "tokens", 500, "pg grant", "pg-k1"); err != nil {
		t.Fatalf("pg ledger grant: %v", err)
	}
	if _, replay, err := s.LedgerPost(a.ID, a.ID, "tokens", 500, "pg grant", "pg-k1"); err != nil || !replay {
		t.Fatalf("pg ledger replay = %v, %v; want replay=true", replay, err)
	}
	if bal, _ := s.Balance(a.ID, "tokens"); bal != 500 {
		t.Fatalf("pg token balance = %d, want 500 (idempotent)", bal)
	}
	w, err := s.CreateWorkload(a, "pg-ct", "container", 50, 512, 5120)
	if err != nil {
		t.Fatalf("pg workload: %v", err)
	}
	if _, err := s.StartWorkload(a, w.ID); err != nil {
		t.Fatalf("pg workload start: %v", err)
	}
	n, secret, err := s.RegisterNode(a.ID, "pg-node", "mock", "", "", "", 100, 1024, 10240)
	if err != nil {
		t.Fatalf("pg node register: %v", err)
	}
	got, err := s.NodeHeartbeat(n.ID, secret, 10, 128, 256, 1)
	if err != nil || got.Status != "online" {
		t.Fatalf("pg heartbeat = %+v, %v", got, err)
	}
	if _, err := s.CreateAccount("pguser", "password-123", "user"); err == nil {
		t.Fatal("duplicate username on pg should fail (unique constraint, pg dialect)")
	} else if !strings.Contains(err.Error(), "username taken") {
		t.Fatalf("duplicate username err = %v, want ErrDuplicateUsername mapping", err)
	}
}
