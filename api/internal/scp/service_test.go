package scp

import (
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func newTestService(t *testing.T) (*Service, *FakeClock, *MockProvisioner) {
	t.Helper()
	store, err := NewStore(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	t.Cleanup(func() { store.Close() })
	fc := NewFakeClock(time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC))
	prov := NewMockProvisioner()
	return NewService(store, prov, fc), fc, prov
}

func mustAccount(t *testing.T, s *Service, username string) *Account {
	t.Helper()
	a, err := s.CreateAccount(username, "password-123", "user")
	if err != nil {
		t.Fatalf("create account %s: %v", username, err)
	}
	return a
}

func TestStarterPoolExactOnSignup(t *testing.T) {
	s, _, _ := newTestService(t)
	a := mustAccount(t, s, "alice")
	p, err := s.PoolFor(a)
	if err != nil {
		t.Fatal(err)
	}
	if p.TotalCPU != 100 || p.TotalRAMMB != 1024 || p.TotalDiskMB != 10240 {
		t.Fatalf("starter pool = %d/%d/%d, want exactly 100/1024/10240 (DECIDED)", p.TotalCPU, p.TotalRAMMB, p.TotalDiskMB)
	}
	if p.UsedCPU != 0 || p.UsedRAMMB != 0 || p.UsedDiskMB != 0 {
		t.Fatalf("new account must have zero usage, got %d/%d/%d", p.UsedCPU, p.UsedRAMMB, p.UsedDiskMB)
	}
	if p.DiscordRAM != 0 {
		t.Fatalf("no discord bonus before linking, got %d", p.DiscordRAM)
	}
}

func TestDiscordBonusPlus1024(t *testing.T) {
	s, _, _ := newTestService(t)
	a := mustAccount(t, s, "bob")
	a, err := s.LinkDiscord(a.ID, "bob_discord")
	if err != nil {
		t.Fatal(err)
	}
	p, _ := s.PoolFor(a)
	if p.TotalRAMMB != 2048 || p.DiscordRAM != 1024 {
		t.Fatalf("after link: total RAM %d bonus %d, want 2048/1024", p.TotalRAMMB, p.DiscordRAM)
	}
	// The bonus is spendable: a 2048MB container fits now (but not CPU/disk beyond pool).
	if _, err := s.CreateWorkload(a, "big", "container", 50, 2048, 5120); err != nil {
		t.Fatalf("2048MB container should fit with discord bonus: %v", err)
	}
	a, err = s.UnlinkDiscord(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	p, _ = s.PoolFor(a)
	if p.TotalRAMMB != 1024 || p.DiscordRAM != 0 {
		t.Fatalf("after unlink: total RAM %d bonus %d, want 1024/0", p.TotalRAMMB, p.DiscordRAM)
	}
}

func TestOverAllocationRejectedPerDimension(t *testing.T) {
	s, _, _ := newTestService(t)
	cases := []struct {
		user string
		cpu  int
		ram  int
		disk int
		dim  string
	}{
		{"u_cpu", 101, 128, 128, "cpu"},
		{"u_ram", 10, 1025, 128, "ram"},
		{"u_disk", 10, 128, 10241, "disk"},
	}
	for _, c := range cases {
		a := mustAccount(t, s, c.user)
		_, err := s.CreateWorkload(a, "x", "container", c.cpu, c.ram, c.disk)
		var oa *OverAllocError
		if !errors.As(err, &oa) {
			t.Fatalf("%s: want OverAllocError, got %v", c.user, err)
		}
		if oa.Dimension != c.dim {
			t.Fatalf("%s: dimension = %s, want %s", c.user, oa.Dimension, c.dim)
		}
		list, _ := s.ListWorkloads(a.ID)
		if len(list) != 0 {
			t.Fatalf("%s: rejected create must persist nothing", c.user)
		}
	}
}

func TestPartialFillThenOverflow(t *testing.T) {
	s, _, _ := newTestService(t)
	a := mustAccount(t, s, "carol")
	if _, err := s.CreateWorkload(a, "a", "container", 60, 512, 5120); err != nil {
		t.Fatal(err)
	}
	// 60+41 CPU exceeds 100 even though RAM/disk would fit.
	if _, err := s.CreateWorkload(a, "b", "container", 41, 128, 128); err == nil {
		t.Fatal("second create should exceed CPU pool")
	}
	// Exactly filling the rest works.
	if _, err := s.CreateWorkload(a, "b", "container", 40, 512, 5120); err != nil {
		t.Fatalf("exact fill should succeed: %v", err)
	}
	p, _ := s.PoolFor(a)
	if p.FreeCPU != 0 || p.FreeRAMMB != 0 || p.FreeDiskMB != 0 {
		t.Fatalf("pool should be exactly full, free = %d/%d/%d", p.FreeCPU, p.FreeRAMMB, p.FreeDiskMB)
	}
}

func TestVMReservesDouble(t *testing.T) {
	s, _, _ := newTestService(t)
	a := mustAccount(t, s, "dave")
	// VM at 50/512/5120 costs 100/1024/10240 at 2x = the entire starter pool.
	w, err := s.CreateWorkload(a, "vm1", "vm", 50, 512, 5120)
	if err != nil {
		t.Fatalf("vm create: %v", err)
	}
	c, r, d := w.Cost()
	if c != 100 || r != 1024 || d != 10240 {
		t.Fatalf("vm cost = %d/%d/%d, want 100/1024/10240 (2x)", c, r, d)
	}
	p, _ := s.PoolFor(a)
	if p.UsedCPU != 100 || p.UsedRAMMB != 1024 || p.UsedDiskMB != 10240 {
		t.Fatalf("pool used = %d/%d/%d, want full", p.UsedCPU, p.UsedRAMMB, p.UsedDiskMB)
	}
	if _, err := s.CreateWorkload(a, "tiny", "game", 1, 1, 1); err == nil {
		t.Fatal("nothing else may fit after a full-pool VM")
	}
	// A VM one step bigger must be rejected on its doubled cost.
	b := mustAccount(t, s, "erin")
	if _, err := s.CreateWorkload(b, "vm2", "vm", 51, 512, 5120); err == nil {
		t.Fatal("VM 51%% CPU = 102%% at 2x must be rejected")
	}
}

func TestWorkloadLifecycleAndProvisionerCalls(t *testing.T) {
	s, _, prov := newTestService(t)
	a := mustAccount(t, s, "frank")
	w, err := s.CreateWorkload(a, "mc", "game", 50, 512, 1024)
	if err != nil {
		t.Fatal(err)
	}
	if w.State != "stopped" {
		t.Fatalf("new workload state = %s, want stopped", w.State)
	}
	w, err = s.StartWorkload(a, w.ID)
	if err != nil || w.State != "running" {
		t.Fatalf("start: %v state=%s", err, w.State)
	}
	if _, err := s.StartWorkload(a, w.ID); err == nil {
		t.Fatal("double start must fail")
	}
	w, err = s.StopWorkload(a, w.ID)
	if err != nil || w.State != "stopped" {
		t.Fatalf("stop: %v state=%s", err, w.State)
	}
	if err := s.DeleteWorkload(a, w.ID); err != nil {
		t.Fatal(err)
	}
	list, _ := s.ListWorkloads(a.ID)
	if len(list) != 0 {
		t.Fatal("deleted workload must not be listed")
	}
	p, _ := s.PoolFor(a)
	if p.UsedCPU != 0 {
		t.Fatal("delete must refund the pool")
	}
	calls := prov.Calls()
	if len(calls) != 4 { // create, start, stop, delete
		t.Fatalf("provisioner calls = %v, want 4 calls", calls)
	}
}

func TestProvisionerFailurePersistsNothing(t *testing.T) {
	s, _, prov := newTestService(t)
	a := mustAccount(t, s, "grace")
	prov.FailNext = true
	if _, err := s.CreateWorkload(a, "x", "container", 10, 128, 128); err == nil {
		t.Fatal("injected provisioner failure must surface")
	}
	list, _ := s.ListWorkloads(a.ID)
	if len(list) != 0 {
		t.Fatal("failed create must persist nothing")
	}
}

func TestLedgerRules(t *testing.T) {
	s, _, _ := newTestService(t)
	a := mustAccount(t, s, "heidi")
	admin := mustAccount(t, s, "root_admin")
	// Grant 100 tokens.
	if _, _, err := s.LedgerPost(a.ID, admin.ID, "tokens", 100, "grant", "g1"); err != nil {
		t.Fatal(err)
	}
	// Idempotent replay of the same grant: no double credit.
	_, replay, err := s.LedgerPost(a.ID, admin.ID, "tokens", 100, "grant", "g1")
	if err != nil || !replay {
		t.Fatalf("replay: err=%v replay=%v", err, replay)
	}
	if bal, _ := s.Balance(a.ID, "tokens"); bal != 100 {
		t.Fatalf("balance after replay = %d, want 100", bal)
	}
	// Spend 30.
	if _, _, err := s.LedgerPost(a.ID, a.ID, "tokens", -30, "runtime", "s1"); err != nil {
		t.Fatal(err)
	}
	// Idempotent replay of the spend: no double spend.
	_, replay, err = s.LedgerPost(a.ID, a.ID, "tokens", -30, "runtime", "s1")
	if err != nil || !replay {
		t.Fatalf("spend replay: err=%v replay=%v", err, replay)
	}
	if bal, _ := s.Balance(a.ID, "tokens"); bal != 70 {
		t.Fatalf("balance = %d, want 70", bal)
	}
	// Overspend rejected.
	if _, _, err := s.LedgerPost(a.ID, a.ID, "tokens", -71, "runtime", "s2"); !errors.Is(err, ErrInsufficientFunds) {
		t.Fatalf("overspend err = %v, want ErrInsufficientFunds", err)
	}
	if bal, _ := s.Balance(a.ID, "tokens"); bal != 70 {
		t.Fatalf("balance after rejected overspend = %d, want 70", bal)
	}
	// Currencies are independent.
	if bal, _ := s.Balance(a.ID, "credits"); bal != 0 {
		t.Fatalf("credits = %d, want 0", bal)
	}
	// Validation: unknown currency, zero amount, missing key.
	if _, _, err := s.LedgerPost(a.ID, a.ID, "gems", 1, "x", "k"); !errors.Is(err, ErrValidation) {
		t.Fatalf("unknown currency err = %v", err)
	}
	if _, _, err := s.LedgerPost(a.ID, a.ID, "tokens", 0, "x", "k"); !errors.Is(err, ErrValidation) {
		t.Fatalf("zero amount err = %v", err)
	}
	if _, _, err := s.LedgerPost(a.ID, a.ID, "tokens", 1, "x", ""); !errors.Is(err, ErrValidation) {
		t.Fatalf("missing key err = %v", err)
	}
}

func TestSuspensionLifecycleWithFakeClock(t *testing.T) {
	s, fc, _ := newTestService(t)
	a := mustAccount(t, s, "ivan")
	w, err := s.CreateWorkload(a, "srv", "container", 50, 512, 1024)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartWorkload(a, w.ID); err != nil {
		t.Fatal(err)
	}
	sus, err := s.FlagSuspicious("admin-1", a.ID, "suspicious activity: mining signature")
	if err != nil {
		t.Fatal(err)
	}
	if sus.EndsAt.Sub(sus.StartedAt) != time.Hour {
		t.Fatalf("suspension length = %v, want exactly 1h (DECIDED)", sus.EndsAt.Sub(sus.StartedAt))
	}
	// Workload suspended; actions blocked.
	got, _ := s.GetWorkload(a.ID, w.ID)
	if got.State != "suspended" {
		t.Fatalf("workload state = %s, want suspended", got.State)
	}
	if _, err := s.StartWorkload(a, w.ID); !errors.Is(err, ErrSuspended) {
		t.Fatalf("start while suspended err = %v, want ErrSuspended", err)
	}
	if _, err := s.CreateWorkload(a, "y", "game", 1, 1, 1); !errors.Is(err, ErrSuspended) {
		t.Fatalf("create while suspended err = %v, want ErrSuspended", err)
	}
	if err := s.DeleteWorkload(a, w.ID); !errors.Is(err, ErrSuspended) {
		t.Fatalf("delete while suspended err = %v, want ErrSuspended", err)
	}
	// 59 minutes in: still suspended.
	fc.Advance(59 * time.Minute)
	if active, _ := s.ActiveSuspension(a.ID); active == nil {
		t.Fatal("suspension must still be active at +59m")
	}
	// 61 minutes: auto-restore on check.
	fc.Advance(2 * time.Minute)
	lifted, err := s.CheckSuspension(a.ID)
	if err != nil || !lifted {
		t.Fatalf("CheckSuspension at +61m: lifted=%v err=%v", lifted, err)
	}
	got, _ = s.GetWorkload(a.ID, w.ID)
	if got.State != "stopped" {
		t.Fatalf("after restore workload state = %s, want stopped", got.State)
	}
	if _, err := s.StartWorkload(a, w.ID); err != nil {
		t.Fatalf("start after restore should work: %v", err)
	}
	// Standing has both entries; audit has both enforcement actions.
	standing, _ := s.StandingFor(a.ID, 10)
	kinds := map[string]bool{}
	for _, e := range standing {
		kinds[e.Kind] = true
	}
	if !kinds["suspension"] || !kinds["suspension_lifted"] {
		t.Fatalf("standing kinds = %v, want suspension + suspension_lifted", kinds)
	}
	audit, _ := s.AuditFor(a.ID, 100)
	actions := map[string]bool{}
	for _, e := range audit {
		actions[e.Action] = true
	}
	for _, want := range []string{"enforcement.suspension_started", "enforcement.suspension_lifted", "workload.create", "workload.start", "account.register"} {
		if !actions[want] {
			t.Fatalf("audit missing %q (have %v)", want, actions)
		}
	}
}

func TestRepeatedOverAllocAutoSuspends(t *testing.T) {
	s, _, _ := newTestService(t)
	a := mustAccount(t, s, "judy")
	for i := 0; i < 5; i++ {
		_, err := s.CreateWorkload(a, "probe", "container", 101, 128, 128)
		if err == nil {
			t.Fatal("over-alloc must fail")
		}
		if errors.Is(err, ErrSuspended) && i < 4 {
			t.Fatalf("suspended too early at attempt %d", i+1)
		}
	}
	// After 5 limit-crossing attempts the DECIDED auto-suspension applies.
	if active, _ := s.ActiveSuspension(a.ID); active == nil {
		t.Fatal("5 over-allocation attempts must trigger the 1-hour suspension")
	}
	if _, err := s.CreateWorkload(a, "ok", "game", 1, 1, 1); !errors.Is(err, ErrSuspended) {
		t.Fatalf("post-trigger create err = %v, want ErrSuspended", err)
	}
}

func TestConcurrentCreateRaceOnlyOneWins(t *testing.T) {
	s, _, _ := newTestService(t)
	a := mustAccount(t, s, "racer")
	const n = 16
	var wg sync.WaitGroup
	results := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// Each request wants the WHOLE pool; only one may win.
			_, err := s.CreateWorkload(a, "full", "container", 100, 1024, 10240)
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	wins := 0
	for err := range results {
		if err == nil {
			wins++
		}
	}
	if wins != 1 {
		t.Fatalf("concurrent full-pool creates: %d winners, want exactly 1", wins)
	}
	p, _ := s.PoolFor(a)
	if p.UsedCPU != 100 || p.UsedRAMMB != 1024 || p.UsedDiskMB != 10240 {
		t.Fatalf("pool used = %d/%d/%d, want exactly full, never over", p.UsedCPU, p.UsedRAMMB, p.UsedDiskMB)
	}
}

func TestConcurrentLedgerSpendsNeverNegative(t *testing.T) {
	s, _, _ := newTestService(t)
	a := mustAccount(t, s, "spender")
	admin := mustAccount(t, s, "admin2")
	if _, _, err := s.LedgerPost(a.ID, admin.ID, "tokens", 100, "grant", "seed"); err != nil {
		t.Fatal(err)
	}
	const n = 20
	var wg sync.WaitGroup
	results := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, _, err := s.LedgerPost(a.ID, a.ID, "tokens", -10, "spend", keyN(i))
			results <- err
		}(i)
	}
	wg.Wait()
	close(results)
	ok := 0
	for err := range results {
		if err == nil {
			ok++
		} else if !errors.Is(err, ErrInsufficientFunds) && !errors.Is(err, ErrSuspended) {
			t.Fatalf("unexpected spend error: %v", err)
		}
	}
	if ok != 10 {
		t.Fatalf("successful spends = %d, want exactly 10 (100 tokens / 10 each)", ok)
	}
	if bal, _ := s.Balance(a.ID, "tokens"); bal != 0 {
		t.Fatalf("final balance = %d, want 0, never negative", bal)
	}
}

func keyN(i int) string { return "spend-" + string(rune('a'+i)) + "-" + itoa(i) }
func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	s := ""
	for i > 0 {
		s = string(rune('0'+i%10)) + s
		i /= 10
	}
	return s
}

func TestValidationBreakIt(t *testing.T) {
	s, _, _ := newTestService(t)
	if _, err := s.CreateAccount("ab", "password-123", "user"); !errors.Is(err, ErrValidation) {
		t.Fatalf("short username err = %v", err)
	}
	if _, err := s.CreateAccount("bad name!", "password-123", "user"); !errors.Is(err, ErrValidation) {
		t.Fatalf("bad username chars err = %v", err)
	}
	if _, err := s.CreateAccount("okuser", "short", "user"); !errors.Is(err, ErrValidation) {
		t.Fatalf("short password err = %v", err)
	}
	a := mustAccount(t, s, "dupuser")
	if _, err := s.CreateAccount("dupuser", "password-123", "user"); !errors.Is(err, ErrDuplicateUsername) {
		t.Fatalf("duplicate err = %v", err)
	}
	bad := []struct {
		name string
		kind string
		cpu  int
		ram  int
		disk int
	}{
		{"x", "banana", 1, 1, 1},
		{"x", "game", 0, 1, 1},
		{"x", "game", -5, 1, 1},
		{"x", "game", 1, -1, 1},
		{"x", "game", 1, 1, 0},
		{"x", "game", 100000, 1, 1},
		{"x", "game", 1, 1 << 30, 1},
		{"", "game", 1, 1, 1},
	}
	for _, b := range bad {
		if _, err := s.CreateWorkload(a, b.name, b.kind, b.cpu, b.ram, b.disk); !errors.Is(err, ErrValidation) {
			t.Fatalf("create %+v err = %v, want ErrValidation", b, err)
		}
	}
	_ = a
}
