package scp

import (
	"strings"
	"testing"
	"time"
)

func tokenDriver(f *fakeProxmox) *ProxmoxProvisioner {
	p := NewProxmoxProvisioner(f.URL(), "pve1")
	p.APIToken = f.Token
	p.TaskTimeout = 10 * time.Second
	return p
}

func TestProxmoxDriverLifecycleAgainstFake(t *testing.T) {
	f := newFakeProxmox(t)
	defer f.Close()
	p := tokenDriver(f)

	w := &Workload{Name: "web-ct", Kind: "container", CPUPercent: 150, RAMMB: 512, DiskMB: 10240}
	pid, err := p.Create(w)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if !strings.HasPrefix(pid, "pve:pve1:") {
		t.Fatalf("provider id = %q, want pve:pve1:<vmid>", pid)
	}
	// Config read-back must reflect the reservation mapping:
	// 150% CPU -> 2 cores, 512 MB RAM, 10240 MB disk -> rootfs 10G.
	cfg, err := p.Config(pid)
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	if cfg.Cores != 2 || cfg.MemoryMB != 512 || cfg.RootFS != "local-lvm:10" || cfg.Hostname != "web-ct" {
		t.Fatalf("config read-back = %+v, want cores=2 memory=512 rootfs=local-lvm:10 hostname=web-ct", cfg)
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
	// Delete of a running container must stop it first, then delete.
	if err := p.Start(pid); err != nil {
		t.Fatalf("restart: %v", err)
	}
	if err := p.Delete(pid); err != nil {
		t.Fatalf("delete running: %v", err)
	}
	if f.CTCount() != 0 {
		t.Fatalf("fake still holds %d containers after delete", f.CTCount())
	}
	if _, err := p.Config(pid); err == nil {
		t.Fatal("config of deleted container should error")
	}
}

func TestProxmoxDriverTicketAuth(t *testing.T) {
	f := newFakeProxmox(t)
	defer f.Close()
	p := NewProxmoxProvisioner(f.URL(), "pve1")
	p.Username, p.Password = f.Username, f.Password
	p.TaskTimeout = 10 * time.Second
	pid, err := p.Create(&Workload{Name: "ticket-ct", Kind: "container", CPUPercent: 100, RAMMB: 256, DiskMB: 2048})
	if err != nil {
		t.Fatalf("ticket-auth create: %v", err)
	}
	if err := p.Start(pid); err != nil {
		t.Fatalf("ticket-auth start (needs CSRF on POST): %v", err)
	}
	if err := p.Delete(pid); err != nil {
		t.Fatalf("ticket-auth delete: %v", err)
	}
}

func TestProxmoxDriverAuthFailure(t *testing.T) {
	f := newFakeProxmox(t)
	defer f.Close()
	f.RejectAuth = true
	p := tokenDriver(f)
	if _, err := p.Create(&Workload{Name: "x", Kind: "container", CPUPercent: 100, RAMMB: 256, DiskMB: 2048}); err == nil {
		t.Fatal("create with rejected auth should fail")
	} else if !strings.Contains(err.Error(), "401") {
		t.Fatalf("auth failure error = %v, want HTTP 401 surfaced", err)
	}
	// Wrong password via ticket auth also fails.
	p2 := NewProxmoxProvisioner(f.URL(), "pve1")
	p2.Username, p2.Password = f.Username, "wrong-password"
	if _, err := p2.Create(&Workload{Name: "x", Kind: "container", CPUPercent: 100, RAMMB: 256, DiskMB: 2048}); err == nil {
		t.Fatal("ticket auth with wrong password should fail")
	}
}

func TestProxmoxDriverNodeErrorPropagates(t *testing.T) {
	f := newFakeProxmox(t)
	defer f.Close()
	p := tokenDriver(f)
	pid, err := p.Create(&Workload{Name: "err-ct", Kind: "container", CPUPercent: 100, RAMMB: 256, DiskMB: 2048})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	f.FailStartTask = true
	err = p.Start(pid)
	if err == nil {
		t.Fatal("start should fail when the node task fails")
	}
	if !strings.Contains(err.Error(), "start failed") {
		t.Fatalf("start error = %v, want the node's exit status propagated", err)
	}
}

func TestProxmoxDriverCreateTaskFailureCleansUp(t *testing.T) {
	f := newFakeProxmox(t)
	defer f.Close()
	f.FailCreateTask = true
	p := tokenDriver(f)
	_, err := p.Create(&Workload{Name: "doomed", Kind: "container", CPUPercent: 100, RAMMB: 256, DiskMB: 2048})
	if err == nil {
		t.Fatal("create should fail when the create task fails on the node")
	}
	if !strings.Contains(err.Error(), "create failed") {
		t.Fatalf("create error = %v, want node exit status", err)
	}
	if f.CTCount() != 0 {
		t.Fatalf("driver left %d half-created containers on the node after a failed create", f.CTCount())
	}
}
