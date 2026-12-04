package scp

import (
	"fmt"
	"strings"
	"sync"
)

// Provisioner is the driver interface every workload engine sits behind.
// Phase 1 ships a working in-memory mock driver. Real drivers (Proxmox VE
// for LXC/KVM, a Docker node agent for game/app workloads) land in Phase 2+
// and implement this same interface.
type Provisioner interface {
	Create(w *Workload) (providerID string, err error)
	Start(providerID string) error
	Stop(providerID string) error
	Delete(providerID string) error
}

// LogTailer is an optional driver capability (Phase 3): drivers that
// can return a workload's log tail implement it; the service exposes
// logs only for workloads whose driver does.
type LogTailer interface {
	Logs(providerID string, tail int) (string, error)
}

// MockProvisioner is a real, thread-safe in-memory driver used in dev and
// tests. It records every call so tests can assert lifecycle behaviour.
type MockProvisioner struct {
	mu        sync.Mutex
	instances map[string]string // providerID -> state
	calls     []string
	seq       int
	FailNext  bool // test hook: make the next Create fail
}

func NewMockProvisioner() *MockProvisioner {
	return &MockProvisioner{instances: map[string]string{}}
}

func (m *MockProvisioner) Create(w *Workload) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.FailNext {
		m.FailNext = false
		return "", fmt.Errorf("mock provisioner: injected create failure")
	}
	m.seq++
	id := fmt.Sprintf("mock-%s-%d", w.Kind, m.seq)
	m.instances[id] = "stopped"
	m.calls = append(m.calls, "create:"+id)
	return id, nil
}

func (m *MockProvisioner) Start(providerID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.instances[providerID]; !ok {
		return fmt.Errorf("mock provisioner: unknown instance %s", providerID)
	}
	m.instances[providerID] = "running"
	m.calls = append(m.calls, "start:"+providerID)
	return nil
}

func (m *MockProvisioner) Stop(providerID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.instances[providerID]; !ok {
		return fmt.Errorf("mock provisioner: unknown instance %s", providerID)
	}
	m.instances[providerID] = "stopped"
	m.calls = append(m.calls, "stop:"+providerID)
	return nil
}

func (m *MockProvisioner) Delete(providerID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.instances[providerID]; !ok {
		return fmt.Errorf("mock provisioner: unknown instance %s", providerID)
	}
	delete(m.instances, providerID)
	m.calls = append(m.calls, "delete:"+providerID)
	return nil
}

// Logs implements LogTailer for the mock driver: a deterministic line
// per recorded lifecycle call for this instance.
func (m *MockProvisioner) Logs(providerID string, tail int) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.instances[providerID]; !ok {
		return "", fmt.Errorf("mock provisioner: unknown instance %s", providerID)
	}
	var lines []string
	for _, c := range m.calls {
		if strings.HasSuffix(c, ":"+providerID) {
			lines = append(lines, "mock: "+c)
		}
	}
	if tail > 0 && len(lines) > tail {
		lines = lines[len(lines)-tail:]
	}
	return strings.Join(lines, "\n"), nil
}

// Calls returns a copy of the recorded driver call log (tests).
func (m *MockProvisioner) Calls() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, len(m.calls))
	copy(out, m.calls)
	return out
}
