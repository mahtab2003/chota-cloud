package scp

import (
	"strings"
	"sync"
	"testing"
)

// ---- Phase 4: KVM VMs on the Proxmox driver ----
// Everything below runs against the in-repo FAKE Proxmox API. The
// driver code is real; no real Proxmox node exists in this
// environment, so real-node KVM behaviour remains an owner-side gate
// (see PHASE4-REPORT.md).

// ---- driver level: QEMU lifecycle against the fake API ----

func TestProxmoxQEMUCloneLifecycleAgainstFake(t *testing.T) {
	f := newFakeProxmox(t)
	defer f.Close()
	f.SeedTemplate(9001, 5) // template disk 5 GB
	p := tokenDriver(f)

	w := &Workload{
		Name: "vm-web", Kind: "vm", CPUPercent: 150, RAMMB: 512, DiskMB: 10240,
		VMTemplateVMID: 9001, VMTemplateDiskMB: 5120,
		CIUser: "debian", SSHKeys: "ssh-ed25519 AAAAC3 test-key",
	}
	pid, err := p.Create(w)
	if err != nil {
		t.Fatalf("clone create: %v", err)
	}
	if !strings.HasPrefix(pid, "pveq:pve1:") {
		t.Fatalf("provider id = %q, want pveq:pve1:<vmid>", pid)
	}
	// The VM itself gets the REQUESTED size (150% -> 2 cores, 512 MB,
	// disk grown 5G -> 10G by resize); the 2x charge is pool-side only.
	cfg, err := p.VMConfig(pid)
	if err != nil {
		t.Fatalf("vm config: %v", err)
	}
	if cfg.Cores != 2 || cfg.MemoryMB != 512 || cfg.BootDisk != "local-lvm:10" || cfg.Name != "vm-web" || cfg.CIUser != "debian" {
		t.Fatalf("config read-back = %+v, want cores=2 memory=512 disk=local-lvm:10 name=vm-web ciuser=debian", cfg)
	}
	// Cloud-init sshkeys were passed (URL-escaped per the API convention).
	_, vmid, err := parsePVEProviderID(pid)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.VM(vmid).Config["sshkeys"]; !strings.Contains(got, "ssh-ed25519") {
		t.Fatalf("fake config sshkeys = %q, want the key passed through", got)
	}
	if st, _ := p.Status(pid); st != "stopped" {
		t.Fatalf("status after create = %q, want stopped", st)
	}
	if err := p.Start(pid); err != nil {
		t.Fatalf("start: %v", err)
	}
	if st, _ := p.Status(pid); st != "running" {
		t.Fatalf("status after start = %q, want running", st)
	}
	if err := p.Stop(pid); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if st, _ := p.Status(pid); st != "stopped" {
		t.Fatalf("status after stop = %q, want stopped", st)
	}
	// Delete of a running VM stops it first, then deletes.
	if err := p.Start(pid); err != nil {
		t.Fatalf("restart: %v", err)
	}
	if err := p.Delete(pid); err != nil {
		t.Fatalf("delete running: %v", err)
	}
	if f.VMCount() != 1 {
		t.Fatalf("fake holds %d VMs after delete, want 1 (the template)", f.VMCount())
	}
	if _, err := p.VMConfig(pid); err == nil {
		t.Fatal("config of deleted VM should error")
	}
}

func TestProxmoxQEMUDirectCreateFallback(t *testing.T) {
	f := newFakeProxmox(t)
	defer f.Close()
	p := tokenDriver(f)
	p.VMISO = "local:iso/debian-13-amd64-netinst.iso"

	w := &Workload{Name: "vm-iso", Kind: "vm", CPUPercent: 100, RAMMB: 1024, DiskMB: 10240, CIUser: "root"}
	pid, err := p.Create(w)
	if err != nil {
		t.Fatalf("direct create: %v", err)
	}
	cfg, err := p.VMConfig(pid)
	if err != nil {
		t.Fatalf("vm config: %v", err)
	}
	if cfg.Cores != 1 || cfg.MemoryMB != 1024 || cfg.BootDisk != "local-lvm:10" {
		t.Fatalf("config = %+v, want cores=1 memory=1024 disk=local-lvm:10", cfg)
	}
	_, vmid, _ := parsePVEProviderID(pid)
	raw := f.VM(vmid).Config
	if !strings.Contains(raw["ide0"], "debian-13-amd64-netinst.iso") {
		t.Fatalf("direct create should attach the ISO, ide0 = %q", raw["ide0"])
	}
	if raw["ide2"] != "local-lvm:cloudinit" || raw["ciuser"] != "root" {
		t.Fatalf("cloud-init drive/user missing: ide2=%q ciuser=%q", raw["ide2"], raw["ciuser"])
	}
}

func TestProxmoxQEMUCloneFailureCleansUp(t *testing.T) {
	f := newFakeProxmox(t)
	defer f.Close()
	f.SeedTemplate(9001, 5)
	f.FailVMCreateTask = true
	p := tokenDriver(f)
	_, err := p.Create(&Workload{Name: "doomed", Kind: "vm", CPUPercent: 50, RAMMB: 512, DiskMB: 5120, VMTemplateVMID: 9001, VMTemplateDiskMB: 5120})
	if err == nil {
		t.Fatal("create should fail when the clone task fails on the node")
	}
	if !strings.Contains(err.Error(), "clone failed") {
		t.Fatalf("error = %v, want node exit status", err)
	}
	if f.VMCount() != 1 {
		t.Fatalf("driver left %d VMs on the node (want 1 = template only)", f.VMCount())
	}
}

func TestProxmoxQEMUResizeFailureCleansUp(t *testing.T) {
	f := newFakeProxmox(t)
	defer f.Close()
	f.SeedTemplate(9001, 5)
	f.FailResize = true
	p := tokenDriver(f)
	// Request 10 GB against a 5 GB template -> resize runs and fails.
	_, err := p.Create(&Workload{Name: "toobig", Kind: "vm", CPUPercent: 50, RAMMB: 512, DiskMB: 10240, VMTemplateVMID: 9001, VMTemplateDiskMB: 5120})
	if err == nil {
		t.Fatal("create should fail when the resize fails")
	}
	if f.VMCount() != 1 {
		t.Fatalf("driver left %d VMs after resize failure (want template only)", f.VMCount())
	}
}

func TestProxmoxQEMUCloneMissingTemplateFails(t *testing.T) {
	f := newFakeProxmox(t)
	defer f.Close()
	p := tokenDriver(f)
	// Template VMID 9999 was never prepared on the node.
	if _, err := p.Create(&Workload{Name: "orphan", Kind: "vm", CPUPercent: 50, RAMMB: 512, DiskMB: 5120, VMTemplateVMID: 9999, VMTemplateDiskMB: 5120}); err == nil {
		t.Fatal("cloning a missing template should fail")
	}
	if f.VMCount() != 0 {
		t.Fatalf("node holds %d VMs after failed clone, want 0", f.VMCount())
	}
}

// ---- service level: catalogue, validation, routing, rollback ----

func TestVMTemplateCatalogueAndValidation(t *testing.T) {
	cats := VMTemplates()
	ids := map[string]bool{}
	for _, c := range cats {
		ids[c.ID] = true
	}
	if !ids["debian-13"] || !ids["ubuntu-24-04"] {
		t.Fatalf("VM catalogue ids = %v, want debian-13 + ubuntu-24-04", ids)
	}

	s, _ := newSvc(t)
	user := mustAccount(t, s, "vmtpluser")
	// Unknown VM template.
	if _, err := s.CreateWorkloadOpts(user, CreateOpts{Name: "x", Kind: "vm", TemplateID: "nope"}); err == nil {
		t.Fatal("unknown VM template should be rejected")
	}
	// VM template on a container.
	if _, err := s.CreateWorkloadOpts(user, CreateOpts{Name: "x", Kind: "container", TemplateID: "debian-13"}); err == nil {
		t.Fatal("template on a container should be rejected")
	}
	// Below the template minimum (ubuntu needs 512 MB RAM).
	if _, err := s.CreateWorkloadOpts(user, CreateOpts{Name: "x", Kind: "vm", TemplateID: "ubuntu-24-04", CPUPercent: 50, RAMMB: 256, DiskMB: 5120}); err == nil {
		t.Fatal("below-minimum VM should be rejected")
	}
	// Disk below the template's own disk (cannot shrink a clone).
	if _, err := s.CreateWorkloadOpts(user, CreateOpts{Name: "x", Kind: "vm", TemplateID: "debian-13", CPUPercent: 50, RAMMB: 512, DiskMB: 2048}); err == nil {
		t.Fatal("disk below the template disk should be rejected")
	}
	// Cloud-init fields on a non-VM kind.
	if _, err := s.CreateWorkloadOpts(user, CreateOpts{Name: "x", Kind: "container", CPUPercent: 25, RAMMB: 256, DiskMB: 1024, CIUser: "root"}); err == nil {
		t.Fatal("cloud-init fields on a container should be rejected")
	}
	// Defaults applied: debian-13 at 0 sizes -> 50/512/5120, and at 2x
	// that is exactly the whole starter pool (100/1024/10240).
	w, err := s.CreateWorkloadOpts(user, CreateOpts{Name: "vm-def", Kind: "vm", TemplateID: "debian-13"})
	if err != nil {
		t.Fatalf("defaulted VM create: %v", err)
	}
	if w.CPUPercent != 50 || w.RAMMB != 512 || w.DiskMB != 5120 || w.TemplateID != "debian-13" {
		t.Fatalf("defaulted VM = %+v", w)
	}
	pool, _ := s.PoolFor(user)
	if pool.UsedCPU != 100 || pool.UsedRAMMB != 1024 || pool.UsedDiskMB != 10240 {
		t.Fatalf("pool after defaulted VM = %d/%d/%d used, want 100/1024/10240 (2x reservation)", pool.UsedCPU, pool.UsedRAMMB, pool.UsedDiskMB)
	}
}

func TestVMRoutesToProxmoxKVMEndToEnd(t *testing.T) {
	s, _ := newSvc(t)
	admin := mustAccount(t, s, "kvmadmin")
	f := newFakeProxmox(t)
	defer f.Close()
	f.SeedTemplate(9001, 5)
	node := onlineProxmoxNode(t, s, admin, f)

	user := mustAccount(t, s, "kvmuser")
	w, err := s.CreateWorkloadOpts(user, CreateOpts{
		Name: "vm-auto", Kind: "vm", TemplateID: "debian-13",
		CPUPercent: 25, RAMMB: 256, DiskMB: 5120, CIUser: "debian",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if w.Driver != "proxmox" || w.NodeID != node.ID || !strings.HasPrefix(w.ProviderID, "pveq:") {
		t.Fatalf("workload = driver %q node %q provider %q, want proxmox KVM on the node", w.Driver, w.NodeID, w.ProviderID)
	}
	// Pool charges 2x (50/512/10240), the VM on the node gets the
	// requested size (25% -> 1 core, 256 MB).
	pool, _ := s.PoolFor(user)
	if pool.UsedCPU != 50 || pool.UsedRAMMB != 512 || pool.UsedDiskMB != 10240 {
		t.Fatalf("pool used = %d/%d/%d, want 50/512/10240", pool.UsedCPU, pool.UsedRAMMB, pool.UsedDiskMB)
	}
	_, vmid, _ := parsePVEProviderID(w.ProviderID)
	if vm := f.VM(vmid); vm == nil || vm.Cores != 1 || vm.Memory != 256 {
		t.Fatalf("node VM = %+v, want cores=1 memory=256 (requested, not 2x)", vm)
	}
	if w.CIUser != "debian" {
		t.Fatalf("persisted ci_user = %q", w.CIUser)
	}
	// Lifecycle routes back to the same (KVM) driver.
	if _, err := s.StartWorkload(user, w.ID); err != nil {
		t.Fatalf("start via proxmox: %v", err)
	}
	if _, err := s.StopWorkload(user, w.ID); err != nil {
		t.Fatalf("stop via proxmox: %v", err)
	}
	if err := s.DeleteWorkload(user, w.ID); err != nil {
		t.Fatalf("delete via proxmox: %v", err)
	}
	if f.VMCount() != 1 {
		t.Fatalf("node holds %d VMs after delete, want 1 (template)", f.VMCount())
	}
}

func TestVMExplicitProxmoxNoNodeFailsAutoFallsBackToMock(t *testing.T) {
	s, _ := newSvc(t)
	user := mustAccount(t, s, "vmnonode")
	// Explicit proxmox with no online node: clean error, nothing
	// persisted, pool untouched.
	if _, err := s.CreateWorkloadWithDriver(user, "vm-x", "vm", 25, 256, 2048, "proxmox"); err == nil {
		t.Fatal("explicit proxmox VM with no online node should fail")
	}
	list, _ := s.ListWorkloads(user.ID)
	if len(list) != 0 {
		t.Fatalf("failed explicit create persisted %d workloads", len(list))
	}
	pool, _ := s.PoolFor(user)
	if pool.UsedCPU != 0 || pool.UsedRAMMB != 0 || pool.UsedDiskMB != 0 {
		t.Fatalf("pool after failed explicit create = %d/%d/%d used, want 0", pool.UsedCPU, pool.UsedRAMMB, pool.UsedDiskMB)
	}
	// Auto with no node: mock fallback (the UI badges it as mock).
	w, err := s.CreateWorkload(user, "vm-auto", "vm", 25, 256, 2048)
	if err != nil {
		t.Fatalf("auto VM create: %v", err)
	}
	if w.Driver != "mock" || !strings.HasPrefix(w.ProviderID, "mock-") {
		t.Fatalf("auto VM with no node = driver %q provider %q, want mock", w.Driver, w.ProviderID)
	}
}

func TestVMNeverRoutesToAgent(t *testing.T) {
	s, _ := newSvc(t)
	user := mustAccount(t, s, "vmagentuser")
	// Explicit agent for a VM is rejected outright.
	if _, err := s.CreateWorkloadWithDriver(user, "vm-a", "vm", 25, 256, 2048, "agent"); err == nil {
		t.Fatal("agent driver for a VM should be rejected")
	}
	// With only an agent node online, an auto VM still uses mock —
	// never the Docker agent.
	admin := mustAccount(t, s, "vmagentadmin")
	st := newAgentStack(t)
	onlineAgentNode(t, s, admin, st, "")
	w, err := s.CreateWorkload(user, "vm-auto2", "vm", 25, 256, 2048)
	if err != nil {
		t.Fatalf("auto VM create: %v", err)
	}
	if w.Driver != "mock" {
		t.Fatalf("auto VM with only an agent node online = driver %q, want mock", w.Driver)
	}
}

func TestProxmoxVMCreateFailureRollsBackPool(t *testing.T) {
	s, _ := newSvc(t)
	admin := mustAccount(t, s, "kvmrollbackadmin")
	f := newFakeProxmox(t)
	defer f.Close()
	f.SeedTemplate(9001, 5)
	onlineProxmoxNode(t, s, admin, f)
	f.FailVMCreateTask = true

	user := mustAccount(t, s, "kvmrollbackuser")
	if _, err := s.CreateWorkloadOpts(user, CreateOpts{Name: "doomed-vm", Kind: "vm", TemplateID: "debian-13", CPUPercent: 50, RAMMB: 512, DiskMB: 5120}); err == nil {
		t.Fatal("create should fail when the clone task fails on the node")
	}
	list, _ := s.ListWorkloads(user.ID)
	if len(list) != 0 {
		t.Fatalf("failed VM create persisted %d workloads", len(list))
	}
	pool, _ := s.PoolFor(user)
	if pool.UsedCPU != 0 || pool.UsedRAMMB != 0 || pool.UsedDiskMB != 0 {
		t.Fatalf("pool after rollback = %d/%d/%d used, want 0/0/0", pool.UsedCPU, pool.UsedRAMMB, pool.UsedDiskMB)
	}
	if f.VMCount() != 1 {
		t.Fatalf("node holds %d VMs after rollback, want 1 (template only)", f.VMCount())
	}
}

// Break-it: concurrent VM creates through the KVM path racing for the
// whole pool at 2x cost — exactly one wins, exactly one VM is cloned.
func TestConcurrentProxmoxVMCreatesRacePool(t *testing.T) {
	s, _ := newSvc(t)
	admin := mustAccount(t, s, "kvmraceadmin")
	f := newFakeProxmox(t)
	defer f.Close()
	f.SeedTemplate(9001, 5)
	onlineProxmoxNode(t, s, admin, f)
	user := mustAccount(t, s, "kvmraceuser")

	const racers = 8
	var wg sync.WaitGroup
	var mu sync.Mutex
	wins := 0
	for i := 0; i < racers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// 50/512/5120 at 2x = the entire starter pool.
			if _, err := s.CreateWorkloadOpts(user, CreateOpts{Name: "racer", Kind: "vm", TemplateID: "debian-13", CPUPercent: 50, RAMMB: 512, DiskMB: 5120}); err == nil {
				mu.Lock()
				wins++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if wins != 1 {
		t.Fatalf("concurrent full-pool VM creates: %d winners, want exactly 1", wins)
	}
	if f.VMCount() != 2 {
		t.Fatalf("node holds %d VMs, want 2 (template + the winner)", f.VMCount())
	}
}

// ---- HTTP level ----

func TestVMTemplatesHTTP(t *testing.T) {
	c, _, _ := newHTTPTest(t)
	if code, _ := c.do("GET", "/api/vm-templates", "", nil); code != 401 {
		t.Fatalf("unauthenticated vm-templates = %d, want 401", code)
	}
	tok := c.register("httpvmuser")
	code, body := c.do("GET", "/api/vm-templates", tok, nil)
	if code != 200 {
		t.Fatalf("vm-templates code = %d", code)
	}
	tmpls, _ := body["vm_templates"].([]any)
	ids := map[string]bool{}
	for _, tm := range tmpls {
		m, _ := tm.(map[string]any)
		ids[m["id"].(string)] = true
	}
	if !ids["debian-13"] || !ids["ubuntu-24-04"] {
		t.Fatalf("VM catalogue ids = %v", ids)
	}
	// Create a VM from a template over HTTP (mock fallback: no node).
	code, wl := c.do("POST", "/api/workloads", tok, map[string]any{
		"name": "webvm", "kind": "vm", "template_id": "debian-13",
		"ci_user": "debian", "ci_password": "secret-pw-123", "ssh_keys": "ssh-ed25519 AAAA k",
	})
	if code != 201 {
		t.Fatalf("VM template create over HTTP = %d (%v)", code, wl)
	}
	if wl["template_id"] != "debian-13" || wl["driver"] != "mock" || wl["ci_user"] != "debian" {
		t.Fatalf("created VM = %v", wl)
	}
	// The write-only cloud-init password must never come back.
	if _, leaked := wl["ci_password"]; leaked {
		t.Fatal("ci_password leaked in the create response")
	}
	if _, leaked := wl["CIPassword"]; leaked {
		t.Fatal("CIPassword leaked in the create response")
	}
}
