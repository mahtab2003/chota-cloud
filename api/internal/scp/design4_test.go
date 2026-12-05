package scp

import (
	"errors"

	"strings"
	"sync"
	"testing"
)

func ip(v int) *int { return &v }

// ---------- Design4: sandbox OS catalogue ----------

func TestDesign4OSCatalogueSeeded(t *testing.T) {
	s, _ := newSvc(t)
	got := s.osTemplates()
	if len(got) != 9 {
		t.Fatalf("os templates = %d, want 9", len(got))
	}
	ids := map[string]bool{}
	for _, tpl := range got {
		ids[tpl.ID] = true
		if tpl.LXCTemplate == "" || tpl.DockerImage == "" {
			t.Fatalf("template %s missing an engine image ref: %+v", tpl.ID, tpl)
		}
		if tpl.Category != "sandboxes" {
			t.Fatalf("template %s category = %q, want sandboxes", tpl.ID, tpl.Category)
		}
		if tpl.DefaultCPU < tpl.MinCPUPercent || tpl.DefaultRAMMB < tpl.MinRAMMB || tpl.DefaultDiskMB < tpl.MinDiskMB {
			t.Fatalf("template %s defaults below minimums", tpl.ID)
		}
	}
	for _, want := range []string{"os-debian-13", "os-debian-12", "os-ubuntu-2404", "os-ubuntu-2204", "os-alpine-321", "os-fedora-41", "os-rocky-9", "os-almalinux-10", "os-arch"} {
		if !ids[want] {
			t.Fatalf("catalogue missing %s", want)
		}
	}
	deb, ok := s.osTemplateByID("os-debian-13")
	if !ok || !strings.Contains(deb.LXCTemplate, "debian-13") || deb.DockerImage != "debian:13" {
		t.Fatalf("debian-13 entry = %+v ok=%v", deb, ok)
	}
}

func TestDesign4CreateContainerWithOS(t *testing.T) {
	s, _ := newSvc(t)
	user := mustAccount(t, s, "osuser")
	// Sizes left at 0 -> the OS template's defaults apply.
	w, err := s.CreateWorkloadOpts(user, CreateOpts{Name: "alpine-box", Kind: "container", TemplateID: "os-alpine-321"})
	if err != nil {
		t.Fatalf("create with OS: %v", err)
	}
	if w.TemplateID != "os-alpine-321" || w.Image != "alpine:3.21" {
		t.Fatalf("template/image = %q/%q", w.TemplateID, w.Image)
	}
	if !strings.Contains(w.LXCTemplate, "alpine-3.21") {
		t.Fatalf("lxc_template = %q, want the alpine vztmpl ref", w.LXCTemplate)
	}
	if w.CPUPercent != 25 || w.RAMMB != 512 || w.DiskMB != 2048 {
		t.Fatalf("defaults = %d/%d/%d, want the alpine defaults 25/512/2048", w.CPUPercent, w.RAMMB, w.DiskMB)
	}
	// The persisted row reloads with the LXC template intact (the
	// queue-release path depends on it).
	got, err := s.GetWorkload(user.ID, w.ID)
	if err != nil || got.LXCTemplate != w.LXCTemplate {
		t.Fatalf("reloaded lxc_template = %q err=%v", got.LXCTemplate, err)
	}
	// Below the OS minimum is a validation error, not a silent clamp.
	if _, err := s.CreateWorkloadOpts(user, CreateOpts{Name: "too-small", Kind: "container", TemplateID: "os-debian-13", RAMMB: 256}); !errors.Is(err, ErrValidation) {
		t.Fatalf("below-minimum create err = %v, want ErrValidation", err)
	}
	// Unknown OS id is rejected.
	if _, err := s.CreateWorkloadOpts(user, CreateOpts{Name: "nope", Kind: "container", TemplateID: "os-windows-11"}); !errors.Is(err, ErrValidation) {
		t.Fatalf("unknown OS err = %v, want ErrValidation", err)
	}
	// A game template id on a container is rejected (no cross-kind use).
	if _, err := s.CreateWorkloadOpts(user, CreateOpts{Name: "cross", Kind: "container", TemplateID: "minecraft"}); !errors.Is(err, ErrValidation) {
		t.Fatalf("cross-kind template err = %v, want ErrValidation", err)
	}
	// Resize below the OS minimum is rejected too.
	if _, err := s.ResizeWorkload(user, w.ID, ResizeRequest{CPUPercent: ip(25), RAMMB: ip(128), DiskMB: ip(2048)}); !errors.Is(err, ErrValidation) {
		t.Fatalf("resize below OS minimum err = %v, want ErrValidation", err)
	}
}

func TestDesign4ProxmoxUsesOSTemplate(t *testing.T) {
	s, _ := newSvc(t)
	admin := mustAccount(t, s, "osadmin")
	bigPool(t, s, admin)
	user := mustAccount(t, s, "osuser2")
	f := newFakeProxmox(t)
	defer f.Close()
	onlineProxmoxNode(t, s, admin, f)

	w, err := s.CreateWorkloadOpts(user, CreateOpts{Name: "deb13", Kind: "container", TemplateID: "os-debian-13", CPUPercent: 50, RAMMB: 512, DiskMB: 4096})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if w.Driver != "proxmox" {
		t.Fatalf("driver = %q, want proxmox", w.Driver)
	}
	if got := f.LastLXCCreateForm["ostemplate"]; !strings.Contains(got, "debian-13") {
		t.Fatalf("ostemplate = %q, want the Debian 13 vztmpl ref", got)
	}
	// A container without an OS template keeps the node default.
	if _, err := s.CreateWorkload(user, "plain-ct", "container", 50, 512, 2048); err != nil {
		t.Fatalf("plain create: %v", err)
	}
	if got := f.LastLXCCreateForm["ostemplate"]; !strings.Contains(got, "debian-12-standard") {
		t.Fatalf("default ostemplate = %q, want the node default (debian-12)", got)
	}
}

func TestDesign4AdminOSCRUD(t *testing.T) {
	s, _ := newSvc(t)
	admin := mustAccount(t, s, "osadmin2")
	user := mustAccount(t, s, "osuser3")
	custom := OSTemplate{
		ID: "os-custom-1", Name: "Custom OS", Family: "debian",
		LXCTemplate: "local:vztmpl/custom-1.tar.zst", DockerImage: "custom:1",
		MinCPUPercent: 25, MinRAMMB: 256, MinDiskMB: 1024,
		DefaultCPU: 25, DefaultRAMMB: 512, DefaultDiskMB: 2048,
	}
	if err := s.UpsertOSTemplate(admin, custom, true); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	if _, ok := s.osTemplateByID("os-custom-1"); !ok {
		t.Fatal("custom OS not listed after upsert")
	}
	w, err := s.CreateWorkloadOpts(user, CreateOpts{Name: "c1", Kind: "container", TemplateID: "os-custom-1"})
	if err != nil {
		t.Fatalf("create from custom OS: %v", err)
	}
	// In-use entries cannot be deleted (disable instead).
	if err := s.DeleteOSTemplate(admin, "os-custom-1"); !errors.Is(err, ErrValidation) {
		t.Fatalf("delete in-use err = %v, want ErrValidation", err)
	}
	// Disabling hides it from the user catalogue.
	if err := s.UpsertOSTemplate(admin, custom, false); err != nil {
		t.Fatalf("disable: %v", err)
	}
	if _, ok := s.osTemplateByID("os-custom-1"); ok {
		t.Fatal("disabled OS still listed")
	}
	// Invalid entries are rejected.
	bad := custom
	bad.ID = "os-bad"
	bad.DefaultRAMMB = 128 // below its own minimum
	if err := s.UpsertOSTemplate(admin, bad, true); !errors.Is(err, ErrValidation) {
		t.Fatalf("invalid upsert err = %v, want ErrValidation", err)
	}
	// Deleting the (now unused-after-disable is still used) workload
	// frees the entry for deletion.
	if err := s.DeleteWorkload(user, w.ID); err != nil {
		t.Fatalf("delete workload: %v", err)
	}
	if err := s.DeleteOSTemplate(admin, "os-custom-1"); err != nil {
		t.Fatalf("delete freed OS: %v", err)
	}
}

func TestDesign4OSTemplatesHTTP(t *testing.T) {
	c, _, _ := newHTTPTest(t)
	tok := c.register("os-http-user")
	code, out := c.do("GET", "/api/os-templates", tok, nil)
	if code != 200 {
		t.Fatalf("GET /api/os-templates = %d", code)
	}
	list, _ := out["os_templates"].([]any)
	if len(list) != 9 {
		t.Fatalf("os_templates = %d entries, want 9", len(list))
	}
	// A non-admin cannot reach the admin CRUD.
	if code, _ := c.do("GET", "/api/admin/os-templates", tok, nil); code != 403 {
		t.Fatalf("user on admin OS templates = %d, want 403", code)
	}
}

// ---------- Design4: over-limit creation battery ----------
// Every creation path must refuse to overshoot the pool, the quota,
// the strict caps or node capacity — inside the same lock as the
// reservation write.

// TestOverLimitConcurrentPoolRace: 16 goroutines race to create a
// 50%/512MB/2048MB workload on the starter pool (100/1024/10240).
// Exactly 2 fit; the other 14 must fail with OverAllocError and the
// final usage must equal the pool, never above it.
func TestOverLimitConcurrentPoolRace(t *testing.T) {
	s, _ := newSvc(t)
	user := mustAccount(t, s, "racer")
	const racers = 16
	var wg sync.WaitGroup
	results := make([]error, racers)
	for i := 0; i < racers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := s.CreateWorkload(user, "race", "container", 50, 512, 2048)
			results[i] = err
		}(i)
	}
	wg.Wait()
	ok, over := 0, 0
	for _, err := range results {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, ErrOverAllocation):
			over++
		default:
			t.Fatalf("unexpected create error: %v", err)
		}
	}
	if ok != 2 || over != racers-2 {
		t.Fatalf("succeeded %d / over-alloc %d, want 2 / %d", ok, over, racers-2)
	}
	pool, err := s.PoolFor(user)
	if err != nil {
		t.Fatal(err)
	}
	if pool.UsedCPU != 100 || pool.UsedRAMMB != 1024 || pool.UsedDiskMB != 4096 {
		t.Fatalf("final usage = %d/%d/%d, want exactly the fitting reservations", pool.UsedCPU, pool.UsedRAMMB, pool.UsedDiskMB)
	}
}

// TestOverLimitQuotaPlusOne: with the quota config at 3, the 4th
// create is refused even though the pool still has room.
func TestOverLimitQuotaPlusOne(t *testing.T) {
	s, _ := newSvc(t)
	admin := mustAccount(t, s, "quotadmin")
	if _, err := s.SetConfig(admin, "limits.max_workloads_per_account", "3"); err != nil {
		t.Fatal(err)
	}
	user := mustAccount(t, s, "quotuser")
	for i := 0; i < 3; i++ {
		if _, err := s.CreateWorkload(user, "q", "container", 25, 256, 1024); err != nil {
			t.Fatalf("create %d: %v", i+1, err)
		}
	}
	_, err := s.CreateWorkload(user, "q4", "container", 25, 256, 1024)
	if err == nil || !strings.Contains(err.Error(), "quota") {
		t.Fatalf("4th create err = %v, want a quota refusal", err)
	}
	// The platform info surfaces the same quota for the apps band.
	pi, err := s.PlatformInfo()
	if err != nil {
		t.Fatal(err)
	}
	if got := pi.MaxWorkloads; got != 3 {
		t.Fatalf("platform quota = %d, want 3", got)
	}
	// Deleting one frees a slot again.
	ws, _ := s.ListWorkloads(user.ID)
	if err := s.DeleteWorkload(user, ws[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateWorkload(user, "q5", "container", 25, 256, 1024); err != nil {
		t.Fatalf("create after delete: %v", err)
	}
}

// TestOverLimitResizePastPool: a resize that would push the account
// over its pool is refused with OverAllocError; the workload keeps
// its old size.
func TestOverLimitResizePastPool(t *testing.T) {
	s, _ := newSvc(t)
	user := mustAccount(t, s, "resizer")
	w1, err := s.CreateWorkload(user, "r1", "container", 50, 512, 2048)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateWorkload(user, "r2", "container", 50, 512, 2048); err != nil {
		t.Fatal(err)
	}
	// Pool is now exactly full on CPU and RAM. Any growth refuses.
	if _, err := s.ResizeWorkload(user, w1.ID, ResizeRequest{CPUPercent: ip(75)}); !errors.Is(err, ErrOverAllocation) {
		t.Fatalf("cpu resize err = %v, want OverAlloc", err)
	}
	if _, err := s.ResizeWorkload(user, w1.ID, ResizeRequest{RAMMB: ip(768)}); !errors.Is(err, ErrOverAllocation) {
		t.Fatalf("ram resize err = %v, want OverAlloc", err)
	}
	got, _ := s.GetWorkload(user.ID, w1.ID)
	if got.CPUPercent != 50 || got.RAMMB != 512 {
		t.Fatalf("size changed after refused resize: %d/%d", got.CPUPercent, got.RAMMB)
	}
	// Shrinking always works.
	if _, err := s.ResizeWorkload(user, w1.ID, ResizeRequest{CPUPercent: ip(25), RAMMB: ip(256), DiskMB: ip(1024)}); err != nil {
		t.Fatalf("shrink: %v", err)
	}
}

// TestOverLimitQueueReleaseCapacity: with the (mock) node capacity
// nearly full, the queue release must NOT start a queued workload
// that would overshoot it; it starts only once room frees up.
func TestOverLimitQueueReleaseCapacity(t *testing.T) {
	s, _ := newSvc(t)
	admin := mustAccount(t, s, "qadmin")
	bigPool(t, s, admin)
	// Mock node fits exactly one 512MB workload.
	s.MockCapacityRAMMB = 512
	user := mustAccount(t, s, "quser")
	w1, err := s.CreateWorkload(user, "first", "container", 25, 512, 1024)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartWorkload(user, w1.ID); err != nil {
		t.Fatal(err)
	}
	w1, err = s.GetWorkload(user.ID, w1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if w1.State != "running" {
		t.Fatalf("w1 state = %q, want running", w1.State)
	}
	w2, err := s.CreateWorkload(user, "second", "container", 25, 512, 1024)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartWorkload(user, w2.ID); err != nil {
		t.Fatal(err)
	}
	w2, err = s.GetWorkload(user.ID, w2.ID)
	if err != nil {
		t.Fatal(err)
	}
	if w2.State != "queued" {
		t.Fatalf("w2 state = %q, want queued (node capacity full)", w2.State)
	}
	// Release pass while the node is still full: nothing may start.
	if n, err := s.ProcessQueue(); err != nil || n != 0 {
		t.Fatalf("ProcessQueue = %d, %v; want 0 released", n, err)
	}
	got2, _ := s.GetWorkload(user.ID, w2.ID)
	if got2.State != "queued" {
		t.Fatalf("w2 state after release pass = %q, want still queued", got2.State)
	}
	// Free the node: w2 may now start.
	if _, err := s.StopWorkload(user, w1.ID); err != nil {
		t.Fatal(err)
	}
	if n, err := s.ProcessQueue(); err != nil || n != 1 {
		t.Fatalf("ProcessQueue after stop = %d, %v; want 1", n, err)
	}
	got2, _ = s.GetWorkload(user.ID, w2.ID)
	if got2.State != "running" {
		t.Fatalf("w2 state = %q, want running", got2.State)
	}
}

// TestOverLimitVMDoubleCost: a VM reserves at 2x — a 60% VM on the
// 100% starter pool must refuse even though 60 <= 100 naively.
func TestOverLimitVMDoubleCost(t *testing.T) {
	s, _ := newSvc(t)
	user := mustAccount(t, s, "vmuser")
	if _, err := s.CreateWorkload(user, "bigvm", "vm", 60, 512, 4096); !errors.Is(err, ErrOverAllocation) {
		t.Fatalf("60%% VM on starter pool err = %v, want OverAlloc (2x cost = 120)", err)
	}
	// A 50% VM costs exactly 100 and fits.
	if _, err := s.CreateWorkload(user, "fitvm", "vm", 50, 512, 4096); err != nil {
		t.Fatalf("50%% VM: %v", err)
	}
	// And now nothing else fits at all.
	if _, err := s.CreateWorkload(user, "tiny", "container", 25, 256, 1024); !errors.Is(err, ErrOverAllocation) {
		t.Fatalf("create on exhausted pool err = %v, want OverAlloc", err)
	}
}

// TestOverLimitCraftedPayloads: negative / zero / absurd sizes and
// wrong kinds are validation errors at the service level AND 400s
// at the HTTP boundary.
func TestOverLimitCraftedPayloads(t *testing.T) {
	s, _ := newSvc(t)
	user := mustAccount(t, s, "crafter")
	cases := []struct {
		name      string
		kind      string
		cpu       int
		ram, disk int
	}{
		{"negative cpu", "container", -50, 512, 2048},
		{"negative ram", "container", 50, -512, 2048},
		{"negative disk", "container", 50, 512, -2048},
		{"zero cpu", "container", 0, 512, 2048},
		{"zero ram", "container", 50, 0, 2048},
		{"zero disk", "container", 50, 512, 0},
		{"huge cpu", "container", 100000, 512, 2048},
		{"huge ram", "container", 50, 1 << 30, 2048},
		{"huge disk", "container", 50, 512, 1 << 30},
		{"unknown kind", "bare-metal", 50, 512, 2048},
	}
	for _, tc := range cases {
		if _, err := s.CreateWorkload(user, "crafted", tc.kind, tc.cpu, tc.ram, tc.disk); !errors.Is(err, ErrValidation) {
			t.Fatalf("%s: err = %v, want ErrValidation", tc.name, err)
		}
	}
	pool, _ := s.PoolFor(user)
	if pool.UsedCPU != 0 || pool.UsedRAMMB != 0 || pool.UsedDiskMB != 0 {
		t.Fatalf("crafted payloads reserved pool: %+v", pool)
	}

	c, _, _ := newHTTPTest(t)
	tok := c.register("craft-http")
	code, out := c.do("POST", "/api/workloads", tok, map[string]any{
		"name": "crafted", "kind": "container", "cpu_percent": -50, "ram_mb": 512, "disk_mb": 2048,
	})
	if code != 400 {
		t.Fatalf("HTTP negative create = %d (%v), want 400", code, out)
	}
	code, out = c.do("POST", "/api/workloads", tok, map[string]any{
		"name": "crafted2", "kind": "container", "cpu_percent": 999999, "ram_mb": 512, "disk_mb": 2048,
	})
	if code != 400 {
		t.Fatalf("HTTP huge create = %d (%v), want 400", code, out)
	}
	// Over-pool (but well-formed) is a 409, not a 400.
	code, out = c.do("POST", "/api/workloads", tok, map[string]any{
		"name": "toobig", "kind": "container", "cpu_percent": 200, "ram_mb": 512, "disk_mb": 2048,
	})
	if code != 409 {
		t.Fatalf("HTTP over-pool create = %d (%v), want 409", code, out)
	}
}
