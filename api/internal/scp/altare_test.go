package scp

import (
	"errors"
	"strings"
	"testing"
)

// ---------- Altare Part B: strict resource limitation ----------

// bigPool raises the starter pool via config so strict-limit tests
// can use sizes above the DECIDED starter pool.
func bigPool(t *testing.T, s *Service, admin *Account) {
	t.Helper()
	for k, v := range map[string]string{
		"pool.starter_cpu": "1000", "pool.starter_ram_mb": "16384", "pool.starter_disk_mb": "102400",
	} {
		if _, err := s.SetConfig(admin, k, v); err != nil {
			t.Fatalf("set config %s: %v", k, err)
		}
	}
}

func TestLXCCreateSendsStrictLimitPayload(t *testing.T) {
	s, _ := newSvc(t)
	admin := mustAccount(t, s, "lxcadmin")
	bigPool(t, s, admin)
	user := mustAccount(t, s, "lxcuser")
	f := newFakeProxmox(t)
	defer f.Close()
	onlineProxmoxNode(t, s, admin, f)

	w, err := s.CreateWorkload(user, "strict-ct", "container", 150, 512, 2048)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if w.Driver != "proxmox" {
		t.Fatalf("driver = %q, want proxmox", w.Driver)
	}
	form := f.LastLXCCreateForm
	// cpulimit is the reservation CPU% in whole-core units: 150% -> 1.5.
	if form["cpulimit"] != "1.5" {
		t.Fatalf("cpulimit = %q, want \"1.5\"", form["cpulimit"])
	}
	if form["cpuunits"] != "1024" {
		t.Fatalf("cpuunits = %q, want 1024", form["cpuunits"])
	}
	if form["swap"] != "0" {
		t.Fatalf("swap = %q, want 0 (strict default)", form["swap"])
	}
	if form["memory"] != "512" || form["cores"] != "2" {
		t.Fatalf("memory/cores = %q/%q, want 512/2", form["memory"], form["cores"])
	}
	// Read-back agrees with the reservation.
	lim, err := s.provFor(w).(LimitsChecker).ReadLimits(w.ProviderID)
	if err != nil {
		t.Fatalf("read limits: %v", err)
	}
	if lim.CPUPercent != 150 || lim.RAMMB != 512 || lim.SwapMB != 0 {
		t.Fatalf("read-back = %+v, want 150%%/512MB/swap 0", lim)
	}
}

func TestLXCCreateReadBackTamperOnceIsFixed(t *testing.T) {
	s, _ := newSvc(t)
	admin := mustAccount(t, s, "lxcadmin2")
	bigPool(t, s, admin)
	user := mustAccount(t, s, "lxcuser2")
	f := newFakeProxmox(t)
	defer f.Close()
	f.TamperOnce = true // node reports 2x RAM until a config PUT lands
	onlineProxmoxNode(t, s, admin, f)

	w, err := s.CreateWorkload(user, "fixed-ct", "container", 50, 512, 2048)
	if err != nil {
		t.Fatalf("create with fixable drift must succeed: %v", err)
	}
	if f.LXCConfigPUTs < 1 {
		t.Fatalf("expected a corrective config PUT, got %d", f.LXCConfigPUTs)
	}
	if f.LastLXCConfigForm["memory"] != "512" || f.LastLXCConfigForm["cpulimit"] != "0.5" {
		t.Fatalf("corrective PUT = %v, want memory 512 + cpulimit 0.5", f.LastLXCConfigForm)
	}
	if w.State == "" || f.CTCount() != 1 {
		t.Fatalf("container must survive a successful fix (state %q, cts %d)", w.State, f.CTCount())
	}
}

func TestLXCCreateReadBackTamperAlwaysDeletes(t *testing.T) {
	s, _ := newSvc(t)
	admin := mustAccount(t, s, "lxcadmin3")
	bigPool(t, s, admin)
	user := mustAccount(t, s, "lxcuser3")
	f := newFakeProxmox(t)
	defer f.Close()
	f.TamperAlways = true // node never reports the reserved RAM
	onlineProxmoxNode(t, s, admin, f)

	_, err := s.CreateWorkload(user, "doomed-ct", "container", 50, 512, 2048)
	if err == nil {
		t.Fatal("create with uncorrectable limit drift must fail")
	}
	if !strings.Contains(err.Error(), "read-back") {
		t.Fatalf("error = %v, want a read-back failure", err)
	}
	if f.CTCount() != 0 {
		t.Fatalf("over-limit container must be deleted, %d remain", f.CTCount())
	}
	// Nothing persisted: the pool reservation rolled back too.
	pool, _ := s.PoolFor(user)
	if pool.UsedRAMMB != 0 {
		t.Fatalf("pool used RAM = %d after failed create, want 0", pool.UsedRAMMB)
	}
}

func TestStrictCapsAre400Not409(t *testing.T) {
	s, _, _ := newTestService(t)
	admin := mustAccount(t, s, "capadmin")
	user := mustAccount(t, s, "capuser")
	if _, err := s.SetConfig(admin, "limits.lxc_max_ram_mb", "256"); err != nil {
		t.Fatal(err)
	}
	// 512 MB RAM fits the pool (1024) but exceeds the LXC strict cap.
	_, err := s.CreateWorkload(user, "toobig", "container", 25, 512, 1024)
	if !errors.Is(err, ErrValidation) {
		t.Fatalf("err = %v, want ErrValidation (400)", err)
	}
	if errors.Is(err, ErrOverAllocation) {
		t.Fatalf("strict cap breach must not be the pool 409: %v", err)
	}
	if !strings.Contains(err.Error(), "strict LXC cap") {
		t.Fatalf("error should name the cap: %v", err)
	}
	// Docker cap: a game above the Docker RAM cap is also a 400.
	if _, err := s.SetConfig(admin, "limits.docker_max_ram_mb", "128"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateWorkloadWithDriver(user, "toobigapp", "game", 25, 256, 1024, "mock"); !errors.Is(err, ErrValidation) {
		t.Fatalf("docker cap err = %v, want ErrValidation", err)
	}
	// Resize is capped too.
	w, err := s.CreateWorkloadWithDriver(user, "small", "container", 25, 128, 1024, "mock")
	if err != nil {
		t.Fatalf("create under cap: %v", err)
	}
	big := 512
	if _, err := s.ResizeWorkload(user, w.ID, ResizeRequest{RAMMB: &big}); !errors.Is(err, ErrValidation) {
		t.Fatalf("resize over cap err = %v, want ErrValidation", err)
	}
	// Turning strict limits off lifts the caps (pool still binds).
	if _, err := s.SetConfig(admin, "limits.strict_enabled", "0"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ResizeWorkload(user, w.ID, ResizeRequest{RAMMB: &big}); err != nil {
		t.Fatalf("resize with strict off: %v", err)
	}
}

func TestComplianceCorrectsMockDrift(t *testing.T) {
	s, _, prov := newTestService(t)
	user := mustAccount(t, s, "driftuser")
	w, err := s.CreateWorkload(user, "game1", "game", 50, 512, 1024)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := s.StartWorkload(user, w.ID); err != nil {
		t.Fatalf("start: %v", err)
	}
	// Inject drift behind the service's back: double the RAM cap.
	prov.SetLimits(w.ProviderID, EnforcedLimits{CPUPercent: 50, RAMMB: 1024, DiskMB: 1024, SwapMB: 0, PidsLimit: 512})
	checked, corrected, stopped := s.ComplianceTick()
	if checked != 1 || corrected != 1 || stopped != 0 {
		t.Fatalf("compliance = %d/%d/%d, want 1/1/0", checked, corrected, stopped)
	}
	lim, err := prov.ReadLimits(w.ProviderID)
	if err != nil || lim.RAMMB != 512 {
		t.Fatalf("limits after correction = %+v, %v; want RAM 512", lim, err)
	}
	var n int
	if err := s.store.queryRow(`SELECT COUNT(*) FROM audit_log WHERE account_id=? AND action='limits.drift_corrected'`, user.ID).Scan(&n); err != nil || n != 1 {
		t.Fatalf("drift_corrected audit entries = %d (%v), want 1", n, err)
	}
	// Throttle: an immediate second tick checks nothing.
	if checked, _, _ := s.ComplianceTick(); checked != 0 {
		t.Fatalf("second immediate tick checked %d, want 0 (throttled)", checked)
	}
}

func TestComplianceStopsUncorrectableDrift(t *testing.T) {
	s, _, prov := newTestService(t)
	user := mustAccount(t, s, "baduser")
	w, err := s.CreateWorkload(user, "ct1", "container", 50, 512, 1024)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := s.StartWorkload(user, w.ID); err != nil {
		t.Fatalf("start: %v", err)
	}
	prov.SetLimits(w.ProviderID, EnforcedLimits{CPUPercent: 400, RAMMB: 512, DiskMB: 1024, SwapMB: 0})
	prov.FailApplyLimits = true
	checked, corrected, stopped := s.ComplianceTick()
	if checked != 1 || corrected != 0 || stopped != 1 {
		t.Fatalf("compliance = %d/%d/%d, want 1/0/1", checked, corrected, stopped)
	}
	got, err := s.GetWorkload(user.ID, w.ID)
	if err != nil || got.State != "stopped" {
		t.Fatalf("workload state = %q (%v), want stopped", got.State, err)
	}
	var kind string
	if err := s.store.queryRow(`SELECT kind FROM standing_entries WHERE account_id=? ORDER BY created_at DESC LIMIT 1`, user.ID).Scan(&kind); err != nil || kind != "limit_drift_signal" {
		t.Fatalf("standing kind = %q (%v), want limit_drift_signal", kind, err)
	}
}

func TestNodePinningValidatedServerSide(t *testing.T) {
	s, _ := newSvc(t)
	admin := mustAccount(t, s, "pinadmin")
	user := mustAccount(t, s, "pinuser")
	f := newFakeProxmox(t)
	defer f.Close()
	pve := onlineProxmoxNode(t, s, admin, f)
	// An offline node cannot be pinned.
	off, _, err := s.RegisterNode(admin.ID, "agent-off", "agent", "http://127.0.0.1:1", "", "agent-secret-0123456789", 100, 1024, 10240)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateWorkloadOpts(user, CreateOpts{Name: "x", Kind: "game", CPUPercent: 25, RAMMB: 256, DiskMB: 1024, NodeID: off.ID}); !errors.Is(err, ErrValidation) {
		t.Fatalf("pin offline node err = %v, want ErrValidation", err)
	}
	// A Proxmox node cannot take a game workload.
	if _, err := s.CreateWorkloadOpts(user, CreateOpts{Name: "x", Kind: "game", CPUPercent: 25, RAMMB: 256, DiskMB: 1024, NodeID: pve.ID}); !errors.Is(err, ErrValidation) {
		t.Fatalf("pin game to proxmox err = %v, want ErrValidation", err)
	}
	// Unknown node id.
	if _, err := s.CreateWorkloadOpts(user, CreateOpts{Name: "x", Kind: "container", CPUPercent: 25, RAMMB: 256, DiskMB: 1024, NodeID: "nope"}); !errors.Is(err, ErrValidation) {
		t.Fatalf("pin unknown node err = %v, want ErrValidation", err)
	}
	// A valid pin lands on the node.
	w, err := s.CreateWorkloadOpts(user, CreateOpts{Name: "pinned", Kind: "container", CPUPercent: 25, RAMMB: 256, DiskMB: 1024, NodeID: pve.ID})
	if err != nil {
		t.Fatalf("valid pin: %v", err)
	}
	if w.NodeID != pve.ID || w.Driver != "proxmox" {
		t.Fatalf("pinned workload node/driver = %q/%q", w.NodeID, w.Driver)
	}
}

func TestWorkloadLimitsViewAndPlatformInfo(t *testing.T) {
	s, _, _ := newTestService(t)
	admin := mustAccount(t, s, "viewadmin")
	user := mustAccount(t, s, "viewuser")
	w, err := s.CreateWorkload(user, "app", "game", 50, 512, 1024)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	view, err := s.WorkloadLimits(user, w.ID)
	if err != nil {
		t.Fatalf("limits view: %v", err)
	}
	if !view.Strict || !view.Dedicated {
		t.Fatalf("view strict/dedicated = %v/%v, want true/true", view.Strict, view.Dedicated)
	}
	if view.Enforced == nil || view.Enforced.RAMMB != 512 || view.Enforced.PidsLimit != 512 {
		t.Fatalf("enforced = %+v, want RAM 512 + pids 512 from the mock read-back", view.Enforced)
	}
	if view.Reserved.CPUPercent != 50 {
		t.Fatalf("reserved = %+v", view.Reserved)
	}
	// Another account cannot see the limits.
	other := mustAccount(t, s, "viewother")
	if _, err := s.WorkloadLimits(other, w.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign limits err = %v, want ErrNotFound", err)
	}
	// Platform info: nodes without secrets, caps, region fallback.
	if _, _, err := s.RegisterNode(admin.ID, "n1", "mock", "", "", "", 100, 1024, 10240); err != nil {
		t.Fatal(err)
	}
	info, err := s.PlatformInfo()
	if err != nil {
		t.Fatalf("platform info: %v", err)
	}
	if len(info.Nodes) != 1 || info.Nodes[0].Location != "Frankfurt, Germany" {
		t.Fatalf("nodes = %+v, want one node with the default region", info.Nodes)
	}
	if info.DockerCaps.PidsLimit != 512 || info.LXCCaps.SwapMB != 0 {
		t.Fatalf("caps = %+v / %+v", info.LXCCaps, info.DockerCaps)
	}
}

// ---------- break-it: the server never trusts the client ----------

func TestCreateRateLimitTripsAtConfiguredCount(t *testing.T) {
	c, svc, _ := newHTTPTest(t)
	admin, err := svc.accountByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetConfig(admin, "limits.create_per_hour", "3"); err != nil {
		t.Fatal(err)
	}
	tok := c.register("ratelimited")
	body := map[string]any{"name": "w", "kind": "game", "cpu_percent": 10, "ram_mb": 128, "disk_mb": 512, "driver": "mock"}
	for i := 1; i <= 3; i++ {
		if code, out := c.do("POST", "/api/workloads", tok, body); code != 201 {
			t.Fatalf("create %d = %d (%v), want 201", i, code, out)
		}
	}
	code, out := c.do("POST", "/api/workloads", tok, body)
	if code != 429 {
		t.Fatalf("4th create = %d (%v), want 429", code, out)
	}
	if !strings.Contains(out["error"].(string), "rate limit") {
		t.Fatalf("429 body = %v, want a clear rate-limit message", out)
	}
	var n int
	uid := ""
	if err := svc.store.queryRow(`SELECT id FROM accounts WHERE username='ratelimited'`).Scan(&uid); err != nil {
		t.Fatal(err)
	}
	if err := svc.store.queryRow(`SELECT COUNT(*) FROM audit_log WHERE account_id=? AND action='workload.create_rate_limited'`, uid).Scan(&n); err != nil || n != 1 {
		t.Fatalf("rate-limit audit entries = %d (%v), want exactly 1", n, err)
	}
}

func TestTamperedPaidCreateRecomputedServerSide(t *testing.T) {
	c, svc, _ := newHTTPTest(t)
	tok := c.register("tamperer")
	// The client claims a price of 1 cent and a giant size for free:
	// the decoder ignores price fields entirely, and the size is
	// re-validated against the strict caps + pool server-side.
	code, out := c.do("POST", "/api/workloads", tok, map[string]any{
		"name": "sneaky", "kind": "game", "cpu_percent": 25, "ram_mb": 256, "disk_mb": 1024,
		"driver": "mock", "paid": true, "price_cents": 1, "price": 0,
	})
	if code != 409 && code != 400 {
		// No Funds: the server-computed EUR 2.00 first month cannot be
		// charged, so the create must fail (never at the claimed 1c).
		t.Fatalf("tampered paid create = %d (%v), want a funds failure", code, out)
	}
	// Grant Funds and retry: the stored price is the SERVER's price.
	admin, _ := svc.accountByUsername("admin")
	user, _ := svc.accountByUsername("tamperer")
	if _, _, err := svc.LedgerPost(user.ID, admin.ID, "funds", 1000, "test grant", "tamper-test-grant"); err != nil {
		t.Fatal(err)
	}
	code, out = c.do("POST", "/api/workloads", tok, map[string]any{
		"name": "sneaky", "kind": "game", "cpu_percent": 25, "ram_mb": 256, "disk_mb": 1024,
		"driver": "mock", "paid": true, "price_cents": 1,
	})
	if code != 201 {
		t.Fatalf("paid create with funds = %d (%v), want 201", code, out)
	}
	if out["price_cents"] != float64(200) {
		t.Fatalf("stored price = %v, want the server-computed 200 cents (client claimed 1)", out["price_cents"])
	}
}
