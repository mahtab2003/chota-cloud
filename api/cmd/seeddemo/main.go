// Command seeddemo populates a FRESH Single Cloud Platform database
// with demo data, using ONLY real service paths (scp.Service methods
// and Worker.Tick) — no raw SQL inserts of domain rows. It refuses to
// run against a database that already holds any non-admin account.
//
// The seed drives a simulated timeline with a FakeClock that ends at
// real now: the past-due fixture is created 31 days ago (it needs a
// full 30-day paid period to elapse), and the main inventory spreads
// over the past week, so created_at / ledger / audit history looks
// like a platform that has been lived in for a while.
//
// Demo game workloads route to the demo agent node, which means the
// node agent must be RUNNING at SCP_DEMO_AGENT_ENDPOINT while seeding
// (its lifecycle HTTP calls are real). If a game workload lands on
// the mock driver instead, the seed fails loudly.
//
// Env (store construction matches cmd/server):
//
//	SCP_DB                   sqlite file path / postgres DSN (default ./scp.db)
//	SCP_DB_DRIVER            sqlite (default) | postgres
//	SCP_ADMIN_PASSWORD       password for the server-seeded "admin" (default admin-dev-password)
//	SCP_CLAIM_SECRET         if set, installed as ClaimSecret/Payments like cmd/server
//	SCP_DEMO_AGENT_ENDPOINT  demo node agent base URL (default http://127.0.0.1:9100)
//	SCP_DEMO_AGENT_SECRET    demo node secret, >= 16 chars; generated + printed if unset
//
// On success it prints a summary plus the two lines the deploy needs:
//
//	DEMO_NODE_ID=...
//	DEMO_NODE_SECRET=...
package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"os"
	"sort"
	"time"

	"scp/api/internal/scp"
)

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	if err := run(env("SCP_DB", "./scp.db")); err != nil {
		log.Fatalf("seeddemo: %v", err)
	}
}

type seeder struct {
	svc      *scp.Service
	fc       *scp.FakeClock
	end      time.Time
	endpoint string
	secret   string

	admin     *scp.Account
	demoAdmin *scp.Account
	node      *scp.Node

	lastCPU, lastRAM, lastDisk, lastRunning int

	demo      *scp.Account
	plus      *scp.Account
	premium   *scp.Account
	suspended *scp.Account
	pastdue   *scp.Account

	workloads map[string]*scp.Workload
}

// run seeds the database at dbPath (driver from SCP_DB_DRIVER, like
// cmd/server). It is the testable entry point; main() is a thin
// wrapper around it.
func run(dbPath string) error {
	endpoint := env("SCP_DEMO_AGENT_ENDPOINT", "http://127.0.0.1:9100")
	secret := os.Getenv("SCP_DEMO_AGENT_SECRET")
	generated := false
	if secret == "" {
		b := make([]byte, 16)
		if _, err := rand.Read(b); err != nil {
			return err
		}
		secret = hex.EncodeToString(b)
		generated = true
	}
	if len(secret) < 16 {
		return fmt.Errorf("SCP_DEMO_AGENT_SECRET must be at least 16 chars (agent node registration requires it)")
	}

	store, err := scp.NewStoreWithDriver(env("SCP_DB_DRIVER", "sqlite"), dbPath)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}
	defer store.Close()

	end := time.Now().UTC()
	fc := scp.NewFakeClock(end.Add(-32 * 24 * time.Hour))
	svc := scp.NewService(store, scp.NewMockProvisioner(), fc)
	if cs := os.Getenv("SCP_CLAIM_SECRET"); cs != "" {
		svc.ClaimSecret = cs
		svc.Payments = scp.FakePaymentProvider{Secret: cs}
	}

	// Fresh-DB guard: any non-admin account (or a previous seed's
	// demo-admin) means this database has already been lived in.
	_, rows, err := svc.AdminOverview()
	if err != nil {
		return fmt.Errorf("fresh-db check: %w", err)
	}
	for _, r := range rows {
		if r.Role != "admin" {
			return fmt.Errorf("database is not fresh: account %q (role %q) already exists — seeddemo only seeds a fresh database", r.Username, r.Role)
		}
		if r.Username == "demo-admin" {
			return fmt.Errorf("database already seeded: account %q exists", r.Username)
		}
	}

	s := &seeder{svc: svc, fc: fc, end: end, endpoint: endpoint, secret: secret, workloads: map[string]*scp.Workload{}}
	if err := s.seed(); err != nil {
		return err
	}
	if generated {
		fmt.Println("seeddemo: SCP_DEMO_AGENT_SECRET was unset — generated a demo node secret (printed below).")
	}
	return s.summary()
}

func (s *seeder) at(d time.Duration) time.Time { return s.end.Add(-d) }

// advanceTo moves the fake clock forward to an absolute time and,
// once the demo node exists, heartbeats it (with the last reported
// usage) so the node reads online at every timeline step — the
// online window is only 90s of clock time.
func (s *seeder) advanceTo(t time.Time) error {
	if d := t.Sub(s.fc.Now()); d > 0 {
		s.fc.Advance(d)
	}
	if s.node != nil {
		return s.beat(s.lastCPU, s.lastRAM, s.lastDisk, s.lastRunning)
	}
	return nil
}

func (s *seeder) beat(cpu, ram, disk, running int) error {
	s.lastCPU, s.lastRAM, s.lastDisk, s.lastRunning = cpu, ram, disk, running
	_, err := s.svc.NodeHeartbeat(s.node.ID, s.secret, cpu, ram, disk, running)
	return err
}

func (s *seeder) account(username, password, role string) (*scp.Account, error) {
	a, err := s.svc.CreateAccount(username, password, role)
	if err != nil {
		return nil, err
	}
	return a, nil
}

func (s *seeder) grant(a *scp.Account, currency string, amount int64, key string) error {
	_, _, err := s.svc.LedgerPost(a.ID, s.demoAdminID(), currency, amount, "seeddemo grant", key)
	return err
}

func (s *seeder) demoAdminID() string {
	if s.demoAdmin != nil {
		return s.demoAdmin.ID
	}
	return "system"
}

// game creates a game workload on the demo agent node and fails
// loudly if it lands anywhere else (the deploy runs the real agent
// during seeding; a silent mock fallback would seed fiction).
func (s *seeder) game(a *scp.Account, label, name, template string) (*scp.Workload, error) {
	w, err := s.svc.CreateWorkloadOpts(a, scp.CreateOpts{
		Name: name, Kind: "game", TemplateID: template, DriverPref: "agent",
	})
	if err != nil {
		return nil, fmt.Errorf("create game %s: %w — is the node agent running at %s?", name, err, s.endpoint)
	}
	if w.Driver != "agent" || w.NodeID != s.node.ID {
		return nil, fmt.Errorf("game %s landed on driver %q node %q, want agent on demo node %s — is the agent running at %s?",
			name, w.Driver, w.NodeID, s.node.ID, s.endpoint)
	}
	s.workloads[label] = w
	return w, nil
}

// mintedClaim mints a sponsored-link claim and completes it through
// the real mint+complete path after a plausible trip time.
func (s *seeder) mintedClaim(a *scp.Account, provider string) error {
	m, err := s.svc.MintClaimLink(a, provider)
	if err != nil {
		return err
	}
	s.fc.Advance(31 * time.Second) // LinkMinTrip is 30s
	_, err = s.svc.CompleteMintedLink(m.Token)
	return err
}

// forgedClaim mints a link and completes it instantly — faster than
// the plausible minimum trip time — which the platform records as a
// claim-fraud signal. The completion MUST be rejected.
func (s *seeder) forgedClaim(a *scp.Account, provider string) error {
	m, err := s.svc.MintClaimLink(a, provider)
	if err != nil {
		return err
	}
	if _, err := s.svc.CompleteMintedLink(m.Token); err == nil {
		return fmt.Errorf("forged (instant) claim completion was unexpectedly accepted")
	}
	return nil
}

func (s *seeder) seed() error {
	day := 24 * time.Hour
	step := func(name string, err error) error {
		if err != nil {
			return fmt.Errorf("seed step %s: %w", name, err)
		}
		return nil
	}
	var err error

	// ---- T-32d..T-31d: the past-due fixture (needs a full paid
	// period to elapse before the end of the timeline). ----
	if s.pastdue, err = s.account("pastdue-user", "PastdueUser-2026!", "user"); err != nil {
		return step("create pastdue-user", err)
	}
	if err = s.grant(s.pastdue, "funds", 500, "seed-pastdue-grant-funds"); err != nil {
		return step("grant pastdue funds", err)
	}
	if err = s.advanceTo(s.at(31 * day)); err != nil {
		return step("advance timeline", err)
	}
	pastW, err := s.svc.CreateWorkloadOpts(s.pastdue, scp.CreateOpts{
		Name: "pastdue-box", Kind: "container", CPUPercent: 100, RAMMB: 1024, DiskMB: 5120, Paid: true,
	})
	if err != nil {
		return step("create past-due paid workload", err)
	}
	s.workloads["pastdue"] = pastW
	// Drain Funds below the 200-cent renewal price via a legitimate
	// spend: a second paid workload (deleted again; paid creates are
	// not refunded on delete — that is the platform's real rule).
	drain, err := s.svc.CreateWorkloadOpts(s.pastdue, scp.CreateOpts{
		Name: "pastdue-drain", Kind: "container", CPUPercent: 100, RAMMB: 1024, DiskMB: 5120, Paid: true,
	})
	if err != nil {
		return step("create drain paid workload", err)
	}
	if err = s.svc.DeleteWorkload(s.pastdue, drain.ID); err != nil {
		return step("delete drain paid workload", err)
	}
	if bal, err := s.svc.Balance(s.pastdue.ID, "funds"); err != nil || bal >= pastW.PriceCents {
		return fmt.Errorf("seed step drain pastdue funds: balance %d (err %v), want < renewal price %d", bal, err, pastW.PriceCents)
	}

	// ---- T-8d: accounts, grants, demo node, providers. ----
	if err = s.advanceTo(s.at(8 * day)); err != nil {
		return step("advance timeline", err)
	}
	// The panel server seeds "admin" itself on boot; tolerate it
	// existing or not, exactly like cmd/server does.
	if s.admin, err = s.svc.CreateAccount("admin", env("SCP_ADMIN_PASSWORD", "admin-dev-password"), "admin"); err != nil && !errors.Is(err, scp.ErrDuplicateUsername) {
		return step("create admin", err)
	}
	if s.admin == nil { // duplicate: load the existing row
		if _, rows, err2 := s.svc.AdminOverview(); err2 == nil {
			for _, r := range rows {
				if r.Username == "admin" {
					if a, err3 := s.svc.AccountByID(r.ID); err3 == nil {
						s.admin = a
					}
				}
			}
		}
	}
	if s.demoAdmin, err = s.account("demo-admin", "DemoAdmin-2026!", "admin"); err != nil {
		return step("create demo-admin", err)
	}
	if s.demo, err = s.account("demo-user", "DemoUser-2026!", "user"); err != nil {
		return step("create demo-user", err)
	}
	if s.plus, err = s.account("plus-user", "PlusUser-2026!", "user"); err != nil {
		return step("create plus-user", err)
	}
	if s.premium, err = s.account("premium-user", "PremiumUser-2026!", "user"); err != nil {
		return step("create premium-user", err)
	}
	if s.suspended, err = s.account("suspended-user", "SuspendedUser-2026!", "user"); err != nil {
		return step("create suspended-user", err)
	}
	grants := []struct {
		a        *scp.Account
		currency string
		amount   int64
		key      string
	}{
		{s.demo, "tokens", 250, "seed-demo-grant-tokens"},
		{s.demo, "credits", 120, "seed-demo-grant-credits"},
		{s.demo, "funds", 2500, "seed-demo-grant-funds"},
		{s.plus, "tokens", 100, "seed-plus-grant-tokens"},
		{s.plus, "credits", 20, "seed-plus-grant-credits"},
		{s.premium, "tokens", 100, "seed-premium-grant-tokens"},
		{s.premium, "credits", 50, "seed-premium-grant-credits"},
		{s.premium, "funds", 1000, "seed-premium-grant-funds"},
		{s.suspended, "tokens", 50, "seed-suspended-grant-tokens"},
	}
	for _, g := range grants {
		if err = s.grant(g.a, g.currency, g.amount, g.key); err != nil {
			return step("grant "+g.key, err)
		}
	}
	if _, err = s.svc.LinkDiscord(s.demo.ID, "demo_discord"); err != nil {
		return step("link demo discord", err)
	}
	node, _, err := s.svc.RegisterNode(s.demoAdmin.ID, "demo-node-1 (simulated hardware)", "agent", s.endpoint, "", s.secret, 400, 4096, 40960)
	if err != nil {
		return step("register demo node", err)
	}
	// Altare pass: the wizard's Region & Node step groups nodes by
	// their location label; the demo node is simulated, and says so.
	if _, err = s.svc.UpdateNode(s.demoAdmin, node.ID, node.Name, node.Endpoint, node.PVENode,
		node.CapacityCPU, node.CapacityRAMMB, node.CapacityDiskMB, "Frankfurt, Germany (simulated)"); err != nil {
		return step("demo node location", err)
	}
	s.node = node
	if err = s.beat(0, 0, 0, 0); err != nil {
		return step("demo node heartbeat", err)
	}
	// Providers: the platform seeds the fake provider itself
	// ("fake-link"); add one generic signed provider via CRUD.
	if _, err = s.svc.UpsertProvider(s.demoAdmin, scp.LinkProvider{
		ID: "linkdemo-signed", Name: "LinkDemo (signed)", Type: "signed",
		PayoutTokens: 2, DailyCap: 0, Enabled: true,
		Secret: "linkdemo-secret-0123456789",
		Config: "Demo signed-callback provider seeded by seeddemo — no real network, no real money.",
	}); err != nil {
		return step("create LinkDemo provider", err)
	}

	// ---- T-7d: first daily claim. ----
	if err = s.advanceTo(s.at(7 * day)); err != nil {
		return step("advance timeline", err)
	}
	if _, _, err = s.svc.ClaimDaily(s.demo); err != nil {
		return step("daily claim T-7d", err)
	}

	// ---- T-6d: two minted-link claims, Premium purchase, an open ticket. ----
	if err = s.advanceTo(s.at(6 * day)); err != nil {
		return step("advance timeline", err)
	}
	for i := 0; i < 2; i++ {
		if err = s.mintedClaim(s.demo, "fake-link"); err != nil {
			return step("minted link claim T-6d", err)
		}
	}
	if _, _, err = s.svc.BuyMembership(s.premium, "premium", false, "seed-premium-membership"); err != nil {
		return step("premium buys Premium", err)
	}
	if _, err = s.svc.CreateTicket(s.demo, "Welcome question", "general", 0, "Hi! New here — where do I see my server's port? Thanks!"); err != nil {
		return step("open ticket", err)
	}

	// ---- T-5d: daily claim, store purchase, premium workloads, awaiting_staff ticket. ----
	if err = s.advanceTo(s.at(5 * day)); err != nil {
		return step("advance timeline", err)
	}
	if _, _, err = s.svc.ClaimDaily(s.demo); err != nil {
		return step("daily claim T-5d", err)
	}
	if _, _, err = s.svc.BuyStoreItem(s.demo, "ram-512", "seed-demo-store-ram"); err != nil {
		return step("demo store purchase", err)
	}
	// Runtime top-up BEFORE the first VPS workload exists, so the
	// settlement clock starts from a topped-up balance.
	if _, _, err = s.svc.TopUpRuntime(s.premium, 4, "seed-premium-runtime"); err != nil {
		return step("premium runtime top-up", err)
	}
	premGame, err := s.game(s.premium, "premium-game", "premium-minecraft", "minecraft-paper")
	if err != nil {
		return err
	}
	if _, err = s.svc.StartWorkload(s.premium, premGame.ID); err != nil {
		return step("start premium game", err)
	}
	premCT, err := s.svc.CreateWorkload(s.premium, "premium-container", "container", 25, 256, 1024)
	if err != nil {
		return step("create premium container", err)
	}
	s.workloads["premium-container"] = premCT
	if err = s.beat(50, 512, 2048, 1); err != nil {
		return step("heartbeat T-5d", err)
	}
	tk, err := s.svc.CreateTicket(s.demo, "Container keeps stopping", "technical", 0, "My container stopped twice today. Logs attached in spirit.")
	if err != nil {
		return step("awaiting_staff ticket create", err)
	}
	if _, _, err = s.svc.ReplyTicket(s.demo, tk.ID, "It happened again just now, around the daily restart window."); err != nil {
		return step("awaiting_staff ticket reply", err)
	}

	// ---- T-4d: Plus purchase, token->credit conversion, awaiting_user ticket. ----
	if err = s.advanceTo(s.at(4 * day)); err != nil {
		return step("advance timeline", err)
	}
	if _, _, err = s.svc.BuyMembership(s.plus, "plus", false, "seed-plus-membership"); err != nil {
		return step("plus buys Plus", err)
	}
	if _, err = s.svc.ConvertTokensToCredits(s.demo, 20, "seed-demo-convert"); err != nil {
		return step("demo token conversion", err)
	}
	tk, err = s.svc.CreateTicket(s.plus, "Billing question", "billing", 0, "Does Plus renew automatically from Tokens?")
	if err != nil {
		return step("awaiting_user ticket create", err)
	}
	if _, _, err = s.svc.ReplyTicket(s.demoAdmin, tk.ID, "Only if you switch auto-renew on — by default it does not. Shout if you want a hand."); err != nil {
		return step("awaiting_user ticket staff reply", err)
	}

	// ---- T-3d: daily claim, the limbo candidate, suspended-user's game, resolved ticket. ----
	if err = s.advanceTo(s.at(3 * day)); err != nil {
		return step("advance timeline", err)
	}
	if _, _, err = s.svc.ClaimDaily(s.demo); err != nil {
		return step("daily claim T-3d", err)
	}
	if _, err = s.game(s.plus, "parked-game", "plus-idle-world", "node-app"); err != nil {
		return err
	}
	if _, err = s.game(s.suspended, "suspended-game", "suspended-node-app", "node-app"); err != nil {
		return err
	}
	tk, err = s.svc.CreateTicket(s.premium, "Password reset help", "general", 0, "I rotated my password and the old sessions still work — is that expected?")
	if err != nil {
		return step("resolved ticket create", err)
	}
	if _, err = s.svc.SetTicketStatus(s.demoAdmin, tk.ID, "resolved"); err != nil {
		return step("resolved ticket resolve", err)
	}

	// ---- T-2d: minted claim, demo-user's workload set, fraud signals, closed ticket. ----
	if err = s.advanceTo(s.at(2 * day)); err != nil {
		return step("advance timeline", err)
	}
	if err = s.mintedClaim(s.demo, "fake-link"); err != nil {
		return step("minted link claim T-2d", err)
	}
	if _, _, err = s.svc.TopUpRuntime(s.demo, 2, "seed-demo-runtime"); err != nil {
		return step("demo runtime top-up", err)
	}
	demoGame, err := s.game(s.demo, "demo-game", "demo-minecraft", "minecraft-paper")
	if err != nil {
		return err
	}
	if _, err = s.svc.StartWorkload(s.demo, demoGame.ID); err != nil {
		return step("start demo game", err)
	}
	demoCT, err := s.svc.CreateWorkload(s.demo, "demo-container", "container", 25, 256, 1024)
	if err != nil {
		return step("create demo container", err)
	}
	s.workloads["demo-container"] = demoCT
	if _, err = s.svc.StartWorkload(s.demo, demoCT.ID); err != nil {
		return step("start demo container", err)
	}
	demoVM, err := s.svc.CreateWorkloadOpts(s.demo, scp.CreateOpts{
		Name: "demo-paid-vm", Kind: "vm", CPUPercent: 50, RAMMB: 512, DiskMB: 5120, Paid: true,
	})
	if err != nil {
		return step("create demo paid VM", err)
	}
	s.workloads["demo-vm"] = demoVM
	if _, _, err = s.svc.CreateSnapshot(s.demo, demoVM.ID, "demo-vm-baseline", "seed-demo-snapshot"); err != nil {
		return step("snapshot demo paid VM", err)
	}
	if _, err = s.game(s.plus, "plus-stopped-game", "plus-weekend-app", "node-app"); err != nil {
		return err
	}
	// Fraud signals for suspended-user: three instant (forged)
	// completions — the third crosses the fraud threshold and the
	// enforcement ladder records an offence + a level-1 suspension.
	for i := 0; i < 3; i++ {
		if err = s.forgedClaim(s.suspended, "fake-link"); err != nil {
			return step("forged claim for suspended-user", err)
		}
	}
	tk, err = s.svc.CreateTicket(s.demo, "Old invoice copy", "billing", 0, "Please close this once read — I found the invoice in my email after all.")
	if err != nil {
		return step("closed ticket create", err)
	}
	if _, err = s.svc.SetTicketStatus(s.demo, tk.ID, "closed"); err != nil {
		return step("closed ticket close", err)
	}
	if err = s.beat(100, 1024, 4096, 2); err != nil {
		return step("heartbeat T-2d", err)
	}

	// ---- T-23h: refresh activity on everything that must NOT be
	// limbo-parked by the next tick (the parked candidate is the one
	// workload deliberately left untouched). ----
	if err = s.advanceTo(s.at(23 * time.Hour)); err != nil {
		return step("advance timeline", err)
	}
	// suspended-user's fraud suspension (T-2d, 1h) has expired by
	// now; lift it through the real restore path so its workloads
	// return to stopped before we touch activity.
	if _, err = s.svc.CheckSuspension(s.suspended.ID); err != nil {
		return step("lift expired fraud suspension", err)
	}
	for _, label := range []string{"premium-game", "demo-game", "suspended-game", "plus-stopped-game"} {
		if _, err = s.svc.TouchActivity(s.ownerOf(label), s.workloads[label].ID); err != nil {
			return step("touch "+label, err)
		}
	}

	// ---- T-22h: one worker tick. The parked candidate has now been
	// idle ~50h (> 48h limbo threshold) so it parks; the past-due
	// workload's renewal moment (T-1d) has passed with insufficient
	// Funds, so it goes past_due. Its 3-day grace runs from here, so
	// no later tick in this seed can delete it. ----
	if err = s.advanceTo(s.at(22 * time.Hour)); err != nil {
		return step("advance timeline", err)
	}
	res := scp.NewWorker(s.svc, time.Minute).Tick()
	if res.LimboParked < 1 {
		return fmt.Errorf("seed step worker tick: expected at least 1 limbo parking, got %+v", res)
	}
	if res.PaidPastDue < 1 {
		return fmt.Errorf("seed step worker tick: expected at least 1 paid past-due, got %+v", res)
	}
	if got, err := s.svc.GetWorkload(s.plus.ID, s.workloads["parked-game"].ID); err != nil || got.State != "parked" {
		return fmt.Errorf("seed step worker tick: parked candidate state = %q (err %v), want parked", stateOf(got), err)
	}
	if got, err := s.svc.GetWorkload(s.pastdue.ID, s.workloads["pastdue"].ID); err != nil || got.BillingState != "past_due" {
		return fmt.Errorf("seed step worker tick: past-due workload billing_state = %q (err %v), want past_due", billingOf(got), err)
	}
	if err = s.beat(100, 1024, 4096, 2); err != nil {
		return step("heartbeat T-22h", err)
	}

	// ---- T-0 (real now): queued game, active suspension + appeal, newbie. ----
	if err = s.advanceTo(s.end); err != nil {
		return step("advance timeline", err)
	}
	if err = s.beat(100, 1024, 4096, 2); err != nil {
		return step("heartbeat final truthful", err)
	}
	// Engineer the queue deterministically: report the node as full,
	// create one more game (its reservation cannot fit the reported
	// usage), then report truthful usage again. No Worker.Tick runs
	// after this, so the workload stays queued in the seeded data.
	if err = s.beat(400, 4096, 40960, 99); err != nil {
		return step("heartbeat full node", err)
	}
	qw, err := s.game(s.plus, "queued-game", "plus-queued-minecraft", "minecraft-paper")
	if err != nil {
		return err
	}
	if qw.State != "queued" {
		return fmt.Errorf("seed step queued game: state = %q, want queued", qw.State)
	}
	if err = s.beat(100, 1024, 4096, 2); err != nil {
		return step("heartbeat restored", err)
	}
	// Actively suspend suspended-user at deploy time (level-1, 1h
	// from real now), then let them file the linked appeal.
	if _, err = s.svc.FlagSuspicious(s.demoAdmin.ID, s.suspended.ID, "demo seed: repeated forged claim-link completions"); err != nil {
		return step("flag suspended-user", err)
	}
	if sus, err := s.svc.ActiveSuspension(s.suspended.ID); err != nil || sus == nil {
		return fmt.Errorf("seed step flag suspended-user: no active suspension afterwards (err %v)", err)
	}
	standing, err := s.svc.StandingFor(s.suspended.ID, 50)
	if err != nil {
		return step("suspended-user standing", err)
	}
	var appealEntry int64
	for _, e := range standing {
		if e.Kind == "suspension" {
			appealEntry = e.ID
			break
		}
	}
	if appealEntry <= 0 {
		return fmt.Errorf("seed step appeal: suspended-user has no suspension standing entry to link")
	}
	if _, err = s.svc.CreateTicket(s.suspended, "Appeal: my suspension", "suspension_appeal", appealEntry,
		"I believe the flagged claim links were a browser glitch — please review my record."); err != nil {
		return step("appeal ticket", err)
	}
	if _, err = s.account("newbie-user", "NewbieUser-2026!", "user"); err != nil {
		return step("create newbie-user", err)
	}
	if err = s.beat(100, 1024, 4096, 2); err != nil {
		return step("heartbeat final", err)
	}
	return nil
}

func (s *seeder) ownerOf(label string) *scp.Account {
	switch label {
	case "premium-game":
		return s.premium
	case "demo-game":
		return s.demo
	case "suspended-game":
		return s.suspended
	default:
		return s.plus
	}
}

func stateOf(w *scp.Workload) string {
	if w == nil {
		return "<nil>"
	}
	return w.State
}

func billingOf(w *scp.Workload) string {
	if w == nil {
		return "<nil>"
	}
	return w.BillingState
}

func (s *seeder) summary() error {
	stats, rows, err := s.svc.AdminOverview()
	if err != nil {
		return err
	}
	fmt.Println("seeddemo: demo data seeded successfully")
	fmt.Printf("accounts: %d (%d admins)\n", stats.Accounts, stats.Admins)
	for _, r := range rows {
		fmt.Printf("  %-15s role=%-6s tier=%-8s balances=%v\n", r.Username, r.Role, r.Tier, r.Balances)
	}
	states := make([]string, 0, len(stats.WorkloadsByState))
	for k := range stats.WorkloadsByState {
		states = append(states, k)
	}
	sort.Strings(states)
	fmt.Print("workloads by state:")
	for _, k := range states {
		fmt.Printf(" %s=%d", k, stats.WorkloadsByState[k])
	}
	fmt.Println()
	tickets, err := s.svc.AdminListTickets(s.demoAdmin, "")
	if err != nil {
		return err
	}
	byStatus := map[string]int{}
	for _, t := range tickets {
		byStatus[t.Status]++
	}
	tkeys := make([]string, 0, len(byStatus))
	for k := range byStatus {
		tkeys = append(tkeys, k)
	}
	sort.Strings(tkeys)
	fmt.Print("tickets by status:")
	for _, k := range tkeys {
		fmt.Printf(" %s=%d", k, byStatus[k])
	}
	fmt.Println()
	fmt.Println("banners: skipped — banner slots are in-memory service config (Service.Banners), not DB-backed entries, so a seeder process cannot persist them for the panel server.")
	fmt.Println("demo logins: demo-admin/DemoAdmin-2026! demo-user/DemoUser-2026! plus-user/PlusUser-2026! premium-user/PremiumUser-2026! suspended-user/SuspendedUser-2026! pastdue-user/PastdueUser-2026! newbie-user/NewbieUser-2026!")
	fmt.Printf("DEMO_NODE_ID=%s\n", s.node.ID)
	fmt.Printf("DEMO_NODE_SECRET=%s\n", s.secret)
	return nil
}
