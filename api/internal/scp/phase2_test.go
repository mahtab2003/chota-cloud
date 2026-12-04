package scp

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"
)

// ---- helpers ----

func newSvc(t *testing.T) (*Service, *FakeClock) {
	t.Helper()
	s, fc, _ := newTestService(t)
	return s, fc
}

// onlineProxmoxNode registers a Proxmox node pointing at the fake API and
// heartbeats it online. Returns the node.
func onlineProxmoxNode(t *testing.T, s *Service, admin *Account, f *fakeProxmox) *Node {
	t.Helper()
	n, secret, err := s.RegisterNode(admin.ID, "pve-fake-1", "proxmox", f.URL(), "pve1", f.Token, 400, 8192, 102400)
	if err != nil {
		t.Fatalf("register node: %v", err)
	}
	if _, err := s.NodeHeartbeat(n.ID, secret, 0, 0, 0, 0); err != nil {
		t.Fatalf("heartbeat: %v", err)
	}
	return n
}

// ---- node registry & telemetry ----

func TestNodeRegistryAndHeartbeat(t *testing.T) {
	s, fc := newSvc(t)
	admin := mustAccount(t, s, "nodeadmin")
	// admin role is just a field in Phase 1/2; registration is a service
	// call gated at the HTTP layer.
	n, secret, err := s.RegisterNode(admin.ID, "mock-node-1", "mock", "", "", "", 200, 4096, 51200)
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if secret == "" {
		t.Fatal("registration must return the heartbeat secret once")
	}
	nodes, _ := s.ListNodes()
	if len(nodes) != 1 || nodes[0].Status != "offline" {
		t.Fatalf("fresh node should be offline, got %+v", nodes)
	}
	// Wrong secret is rejected and changes nothing.
	if _, err := s.NodeHeartbeat(n.ID, "wrong-secret", 10, 10, 10, 1); err != ErrUnauthorized {
		t.Fatalf("wrong secret err = %v, want ErrUnauthorized", err)
	}
	got, err := s.NodeHeartbeat(n.ID, secret, 50, 1024, 2048, 3)
	if err != nil {
		t.Fatalf("heartbeat: %v", err)
	}
	if got.Status != "online" || got.UsedCPU != 50 || got.UsedRAMMB != 1024 || got.RunningCount != 3 {
		t.Fatalf("heartbeat read model = %+v", got)
	}
	// After the online window passes with no heartbeat, the node is
	// offline again — status is derived, never stored.
	fc.Advance(NodeOnlineWindow + time.Second)
	nodes, _ = s.ListNodes()
	if nodes[0].Status != "offline" {
		t.Fatalf("stale node status = %q, want offline", nodes[0].Status)
	}
	// Duplicate name rejected; proxmox without endpoint rejected.
	if _, _, err := s.RegisterNode(admin.ID, "mock-node-1", "mock", "", "", "", 0, 0, 0); err == nil {
		t.Fatal("duplicate node name should fail")
	}
	if _, _, err := s.RegisterNode(admin.ID, "pve-bad", "proxmox", "", "", "", 0, 0, 0); err == nil {
		t.Fatal("proxmox node without endpoint/pve_node should fail")
	}
}

// ---- driver routing through the service ----

func TestContainerAutoRoutesToProxmoxWhenNodeOnline(t *testing.T) {
	s, _ := newSvc(t)
	admin := mustAccount(t, s, "routeadmin")
	f := newFakeProxmox(t)
	defer f.Close()
	node := onlineProxmoxNode(t, s, admin, f)

	user := mustAccount(t, s, "routeuser")
	w, err := s.CreateWorkload(user, "ct-auto", "container", 50, 512, 5120)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if w.Driver != "proxmox" || w.NodeID != node.ID || !strings.HasPrefix(w.ProviderID, "pve:") {
		t.Fatalf("workload = driver %q node %q provider %q, want proxmox on the registered node", w.Driver, w.NodeID, w.ProviderID)
	}
	if f.CTCount() != 1 {
		t.Fatalf("fake node holds %d CTs, want 1", f.CTCount())
	}
	// Lifecycle routes to the same driver.
	if _, err := s.StartWorkload(user, w.ID); err != nil {
		t.Fatalf("start via proxmox: %v", err)
	}
	if st, _ := s.provFor(w).(*ProxmoxProvisioner); st == nil {
		t.Fatal("provFor should return the proxmox driver for a proxmox workload")
	}
	if err := s.DeleteWorkload(user, w.ID); err != nil {
		t.Fatalf("delete via proxmox: %v", err)
	}
	if f.CTCount() != 0 {
		t.Fatalf("fake node holds %d CTs after delete", f.CTCount())
	}
}

func TestDriverPreferenceMockAndExplicitProxmox(t *testing.T) {
	s, _ := newSvc(t)
	admin := mustAccount(t, s, "prefadmin")
	f := newFakeProxmox(t)
	defer f.Close()
	onlineProxmoxNode(t, s, admin, f)
	user := mustAccount(t, s, "prefuser")

	// Explicit mock wins even with an online Proxmox node.
	w, err := s.CreateWorkloadWithDriver(user, "ct-mock", "container", 25, 256, 1024, "mock")
	if err != nil {
		t.Fatalf("create mock: %v", err)
	}
	if w.Driver != "mock" || !strings.HasPrefix(w.ProviderID, "mock-") {
		t.Fatalf("explicit mock gave driver %q provider %q", w.Driver, w.ProviderID)
	}
	if f.CTCount() != 0 {
		t.Fatal("mock-preference create must not touch the proxmox node")
	}
	// Explicit proxmox works while a node is online...
	w2, err := s.CreateWorkloadWithDriver(user, "ct-pve", "container", 25, 256, 1024, "proxmox")
	if err != nil {
		t.Fatalf("create proxmox: %v", err)
	}
	if w2.Driver != "proxmox" {
		t.Fatalf("explicit proxmox gave driver %q", w2.Driver)
	}
	// Phase 2 rejected proxmox for VMs (LXC only); Phase 4 supersedes
	// that: a VM with an explicit proxmox preference now routes to the
	// online node as KVM. (Full Phase 4 coverage: phase4_test.go.)
	vmw, err := s.CreateWorkloadWithDriver(user, "vm-pve", "vm", 10, 128, 512, "proxmox")
	if err != nil {
		t.Fatalf("proxmox VM create (phase 4): %v", err)
	}
	if vmw.Driver != "proxmox" || !strings.HasPrefix(vmw.ProviderID, "pveq:") {
		t.Fatalf("VM = driver %q provider %q, want proxmox/pveq:", vmw.Driver, vmw.ProviderID)
	}
	if f.VMCount() != 1 {
		t.Fatalf("fake node holds %d VMs, want 1", f.VMCount())
	}
}

func TestExplicitProxmoxWithoutOnlineNodeFails(t *testing.T) {
	s, _ := newSvc(t)
	user := mustAccount(t, s, "nonodeuser")
	if _, err := s.CreateWorkloadWithDriver(user, "ct", "container", 25, 256, 1024, "proxmox"); err == nil {
		t.Fatal("explicit proxmox with no online node should fail")
	}
	// Auto with no node falls back to mock (the Phase 1 default).
	w, err := s.CreateWorkload(user, "ct", "container", 25, 256, 1024)
	if err != nil {
		t.Fatalf("auto create: %v", err)
	}
	if w.Driver != "mock" {
		t.Fatalf("auto with no node gave driver %q, want mock", w.Driver)
	}
}

// Partial failure: the node's create task fails -> CreateWorkload must
// error, persist nothing, and leave the pool fully free (rollback of the
// reservation), and the driver must leave no container on the node.
func TestProxmoxCreateFailureRollsBackPool(t *testing.T) {
	s, _ := newSvc(t)
	admin := mustAccount(t, s, "rollbackadmin")
	f := newFakeProxmox(t)
	defer f.Close()
	onlineProxmoxNode(t, s, admin, f)
	f.FailCreateTask = true

	user := mustAccount(t, s, "rollbackuser")
	if _, err := s.CreateWorkload(user, "doomed-ct", "container", 100, 1024, 10240); err == nil {
		t.Fatal("create should fail when the node create task fails")
	}
	list, _ := s.ListWorkloads(user.ID)
	if len(list) != 0 {
		t.Fatalf("failed create persisted %d workloads", len(list))
	}
	pool, _ := s.PoolFor(user)
	if pool.UsedCPU != 0 || pool.UsedRAMMB != 0 || pool.UsedDiskMB != 0 {
		t.Fatalf("pool after rollback = used %d/%d/%d, want 0/0/0", pool.UsedCPU, pool.UsedRAMMB, pool.UsedDiskMB)
	}
	if f.CTCount() != 0 {
		t.Fatalf("node still holds %d half-created CTs", f.CTCount())
	}
}

// Break-it: concurrent container creates against one Proxmox node racing
// for the whole pool — exactly one wins, exactly one CT exists.
func TestConcurrentProxmoxCreatesRacePool(t *testing.T) {
	s, _ := newSvc(t)
	admin := mustAccount(t, s, "raceadmin2")
	f := newFakeProxmox(t)
	defer f.Close()
	onlineProxmoxNode(t, s, admin, f)
	user := mustAccount(t, s, "raceuser2")

	const racers = 8
	var wg sync.WaitGroup
	var mu sync.Mutex
	wins := 0
	for i := 0; i < racers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := s.CreateWorkload(user, "racer", "container", 100, 1024, 10240); err == nil {
				mu.Lock()
				wins++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if wins != 1 {
		t.Fatalf("concurrent full-pool creates: %d winners, want exactly 1", wins)
	}
	if f.CTCount() != 1 {
		t.Fatalf("node holds %d CTs, want exactly 1 (the winner)", f.CTCount())
	}
}

// ---- background suspension restorer (fake clock) ----

func TestRestorerLiftsExpiredSuspensionWithoutUserTouch(t *testing.T) {
	s, fc := newSvc(t)
	user := mustAccount(t, s, "restuser")
	w, err := s.CreateWorkload(user, "victim", "container", 25, 256, 1024)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := s.FlagSuspicious(user.ID, user.ID, "test flag"); err != nil {
		t.Fatalf("flag: %v", err)
	}
	r := NewRestorer(s, time.Minute)

	// Not yet expired: a tick changes nothing.
	if n, err := r.Tick(); err != nil || n != 0 {
		t.Fatalf("early tick = %d, %v; want 0, nil", n, err)
	}
	got, _ := s.GetWorkload(user.ID, w.ID)
	if got.State != "suspended" {
		t.Fatalf("state before expiry = %q, want suspended", got.State)
	}
	// Past the 1-hour mark (fake clock — no user request happens; the
	// Phase 1 lazy path never runs): the restorer must lift it.
	fc.Advance(61 * time.Minute)
	if n, err := r.Tick(); err != nil || n != 1 {
		t.Fatalf("tick after expiry = %d, %v; want 1, nil", n, err)
	}
	got, _ = s.GetWorkload(user.ID, w.ID)
	if got.State != "stopped" {
		t.Fatalf("state after restore = %q, want stopped", got.State)
	}
	standing, _ := s.StandingFor(user.ID, 10)
	found := false
	for _, e := range standing {
		if e.Kind == "suspension_lifted" {
			found = true
		}
	}
	if !found {
		t.Fatal("restorer lift must write a standing entry")
	}
	// A second tick is a no-op.
	if n, _ := r.Tick(); n != 0 {
		t.Fatalf("second tick lifted %d, want 0", n)
	}
}

func TestRestorerRunLoopRestoresOnFakeClock(t *testing.T) {
	s, fc := newSvc(t)
	user := mustAccount(t, s, "runloopuser")
	if _, err := s.FlagSuspicious(user.ID, user.ID, "run loop flag"); err != nil {
		t.Fatalf("flag: %v", err)
	}
	r := NewRestorer(s, 5*time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.Run(ctx)
	fc.Advance(2 * time.Hour)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if sus, _ := s.ActiveSuspension(user.ID); sus == nil {
			// CheckSuspension inside ActiveSuspension path: verify the
			// row was actually lifted by the worker, not lazily.
			rows, _ := s.StandingFor(user.ID, 10)
			for _, e := range rows {
				if e.Kind == "suspension_lifted" {
					return // success
				}
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("restorer Run loop did not lift the expired suspension within 5s")
}
