package scp

import (
	"fmt"
	"strings"
	"time"
)

// ---------- Phase 8: admin console + public status (Plan v2 §15) ----------
// The admin overview ties together what the earlier phases built:
// accounts with their REAL pool read model (PoolFor — the same numbers
// the user sees), ledger balances, suspension state and ticket load,
// plus platform-wide stats. Suspend/restore from the console go
// through the EXISTING enforcement paths — FlagSuspicious (the Phase 1
// admin flag) and liftSuspensionLocked / ResolveReview — never a
// parallel implementation.

type AdminAccountRow struct {
	ID               string           `json:"id"`
	Username         string           `json:"username"`
	Role             string           `json:"role"`
	Tier             string           `json:"tier"`
	ReviewState      string           `json:"review_state,omitempty"`
	DiscordLinked    bool             `json:"discord_linked"`
	Pool             *Pool            `json:"pool"`
	Balances         map[string]int64 `json:"balances"`
	Suspended        bool             `json:"suspended"`
	SuspensionLevel  int              `json:"suspension_level,omitempty"`
	SuspensionEndsAt *time.Time       `json:"suspension_ends_at,omitempty"`
	Workloads        int              `json:"workloads"`
	OpenTickets      int              `json:"open_tickets"`
	CreatedAt        time.Time        `json:"created_at"`
}

type PlatformStats struct {
	Accounts         int              `json:"accounts"`
	Admins           int              `json:"admins"`
	Suspended        int              `json:"suspended_accounts"`
	OpenTickets      int              `json:"open_tickets"`
	WorkloadsByKind  map[string]int   `json:"workloads_by_kind"`
	WorkloadsByState map[string]int   `json:"workloads_by_state"`
	NodesTotal       int              `json:"nodes_total"`
	NodesOnline      int              `json:"nodes_online"`
	LedgerTotals     map[string]int64 `json:"ledger_totals"` // net per currency (funds = EUR cents)
	LedgerEntries    int              `json:"ledger_entries"`
}

func (s *Service) allAccounts() ([]*Account, error) {
	rows, err := s.store.query(`SELECT ` + accountCols + ` FROM accounts ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Account
	for rows.Next() {
		a, err := scanAccount(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Service) countBy(table, col string) (map[string]int, error) {
	rows, err := s.store.query(`SELECT ` + col + `, COUNT(*) FROM ` + table + ` GROUP BY ` + col)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var k string
		var n int
		if err := rows.Scan(&k, &n); err != nil {
			return nil, err
		}
		out[k] = n
	}
	return out, rows.Err()
}

// AdminOverview returns platform stats + one row per account.
func (s *Service) AdminOverview() (*PlatformStats, []AdminAccountRow, error) {
	accounts, err := s.allAccounts()
	if err != nil {
		return nil, nil, err
	}
	stats := &PlatformStats{
		WorkloadsByKind:  map[string]int{},
		WorkloadsByState: map[string]int{},
		LedgerTotals:     map[string]int64{},
	}
	stats.Accounts = len(accounts)
	if stats.WorkloadsByKind, err = s.countBy("workloads", "kind"); err != nil {
		return nil, nil, err
	}
	if stats.WorkloadsByState, err = s.countBy("workloads", "state"); err != nil {
		return nil, nil, err
	}
	nodes, err := s.ListNodes()
	if err != nil {
		return nil, nil, err
	}
	stats.NodesTotal = len(nodes)
	for _, n := range nodes {
		if n.Status == "online" {
			stats.NodesOnline++
		}
	}
	lrows, err := s.store.query(`SELECT currency, COALESCE(SUM(amount),0), COUNT(*) FROM ledger_entries GROUP BY currency`)
	if err != nil {
		return nil, nil, err
	}
	for lrows.Next() {
		var cur string
		var total int64
		var n int
		if err := lrows.Scan(&cur, &total, &n); err != nil {
			lrows.Close()
			return nil, nil, err
		}
		stats.LedgerTotals[cur] = total
		stats.LedgerEntries += n
	}
	lrows.Close()
	if err := lrows.Err(); err != nil {
		return nil, nil, err
	}
	_ = s.store.queryRow(
		`SELECT COUNT(*) FROM tickets WHERE status NOT IN ('resolved','closed')`).Scan(&stats.OpenTickets)

	out := make([]AdminAccountRow, 0, len(accounts))
	for _, a := range accounts {
		row := AdminAccountRow{ID: a.ID, Username: a.Username, Role: a.Role, Tier: a.Tier,
			ReviewState: a.ReviewState, DiscordLinked: a.DiscordLinked, CreatedAt: a.CreatedAt}
		if a.Role == "admin" {
			stats.Admins++
		}
		if p, err := s.PoolFor(a); err == nil {
			row.Pool = p
		}
		if b, err := s.Balances(a.ID); err == nil {
			row.Balances = b
		}
		_ = s.store.queryRow(`SELECT COUNT(*) FROM workloads WHERE account_id=?`, a.ID).Scan(&row.Workloads)
		_ = s.store.queryRow(
			`SELECT COUNT(*) FROM tickets WHERE account_id=? AND status NOT IN ('resolved','closed')`,
			a.ID).Scan(&row.OpenTickets)
		if sus, err := s.ActiveSuspension(a.ID); err == nil && sus != nil {
			row.Suspended = true
			row.SuspensionLevel = sus.Level
			ends := sus.EndsAt
			row.SuspensionEndsAt = &ends
			stats.Suspended++
		}
		out = append(out, row)
	}
	return stats, out, nil
}

// AuditFilter narrows the admin audit viewer. Account matches a
// username OR an account id; Action is a prefix match (e.g.
// "enforcement." or "ticket."); From/To bound created_at.
type AuditFilter struct {
	Account string
	Action  string
	From    time.Time
	To      time.Time
	Limit   int
}

// AdminAudit reads the platform audit log across accounts (AuditFor
// remains the per-account view a user sees of their own record).
func (s *Service) AdminAudit(f AuditFilter) ([]AuditEntry, error) {
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 200
	}
	q := `SELECT l.id, l.account_id, l.actor_id, l.action, l.detail, l.created_at, COALESCE(ac.username,'')
		FROM audit_log l LEFT JOIN accounts ac ON ac.id=l.account_id WHERE 1=1`
	var args []any
	if f.Account != "" {
		q += ` AND (l.account_id=? OR ac.username=?)`
		args = append(args, f.Account, f.Account)
	}
	if f.Action != "" {
		q += ` AND l.action LIKE ?`
		args = append(args, strings.ReplaceAll(f.Action, "%", "")+"%")
	}
	if !f.From.IsZero() {
		q += ` AND l.created_at>=?`
		args = append(args, fmtT(f.From))
	}
	if !f.To.IsZero() {
		q += ` AND l.created_at<=?`
		args = append(args, fmtT(f.To))
	}
	q += ` ORDER BY l.id DESC LIMIT ?`
	args = append(args, f.Limit)
	rows, err := s.store.query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AuditEntry
	for rows.Next() {
		var e AuditEntry
		var ca string
		if err := rows.Scan(&e.ID, &e.AccountID, &e.ActorID, &e.Action, &e.Detail, &ca, &e.Username); err != nil {
			return nil, err
		}
		e.CreatedAt = parseT(ca)
		out = append(out, e)
	}
	return out, rows.Err()
}

// AdminLiftSuspension is the console's Restore action: it lifts the
// account's active suspension through the SAME primitive the
// restorer and review resolution use (liftSuspensionLocked), so
// workloads restore, standing and audit entries are written exactly
// as everywhere else. Review-state accounts should be resolved via
// ResolveReview instead (it also clears the review marker).
func (s *Service) AdminLiftSuspension(actorID, accountID string) error {
	if _, err := s.AccountByID(accountID); err != nil {
		return err
	}
	_, _ = s.CheckSuspension(accountID) // an already-expired one restores itself here
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	sus, err := s.ActiveSuspension(accountID)
	if err != nil {
		return err
	}
	if sus == nil {
		return fmt.Errorf("%w: no active suspension", ErrNotFound)
	}
	return s.liftSuspensionLocked(actorID, sus, "suspension lifted by admin")
}

// StatusInfo is the PUBLIC status read model (Plan v2 §15 Phase 8:
// "status page public"). It exposes only aggregate service health —
// counts, never account data.
type StatusInfo struct {
	Status           string         `json:"status"`
	Time             time.Time      `json:"time"`
	NodesTotal       int            `json:"nodes_total"`
	NodesOnline      int            `json:"nodes_online"`
	NodesByDriver    map[string]int `json:"nodes_by_driver"`
	WorkloadsTotal   int            `json:"workloads_total"`
	WorkloadsRunning int            `json:"workloads_running"`
	WorkloadsByState map[string]int `json:"workloads_by_state"`
}

func (s *Service) PublicStatus() (*StatusInfo, error) {
	st := &StatusInfo{Status: "ok", Time: s.clock.Now(), NodesByDriver: map[string]int{}, WorkloadsByState: map[string]int{}}
	nodes, err := s.ListNodes()
	if err != nil {
		return nil, err
	}
	st.NodesTotal = len(nodes)
	for _, n := range nodes {
		st.NodesByDriver[n.Driver]++
		if n.Status == "online" {
			st.NodesOnline++
		}
	}
	byState, err := s.countBy("workloads", "state")
	if err != nil {
		return nil, err
	}
	st.WorkloadsByState = byState
	for state, n := range byState {
		st.WorkloadsTotal += n
		if state == "running" {
			st.WorkloadsRunning = n
		}
	}
	return st, nil
}
