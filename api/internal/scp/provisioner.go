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
	// Phase 5: fake backup archives (providerID -> ref -> contents).
	// The "archive" is a recorded snapshot marker, NOT a real tar —
	// labelled fake wherever it surfaces.
	backups   map[string]map[string]string
	backupSeq int
	// Phase 7: fake VPS snapshots (providerID -> ref -> name). Same
	// honesty rule as backups: recorded handles, no real data.
	snapshots   map[string]map[string]string
	snapshotSeq int
	// Altare Part B: enforced limits per instance (providerID ->
	// caps). Set from the reservation at Create; changed by
	// ApplyLimits or by tests injecting drift via SetLimits.
	limits map[string]EnforcedLimits
	// FailApplyLimits makes ApplyLimits fail (compliance tests:
	// uncorrectable drift must stop the workload).
	FailApplyLimits bool
}

func NewMockProvisioner() *MockProvisioner {
	return &MockProvisioner{instances: map[string]string{}, backups: map[string]map[string]string{}, snapshots: map[string]map[string]string{}, limits: map[string]EnforcedLimits{}}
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
	// The mock enforces exactly the reservation, like the real
	// engines do after this pass (tests can drift it via SetLimits).
	lim := EnforcedLimits{CPUPercent: w.CPUPercent, RAMMB: w.RAMMB, DiskMB: w.DiskMB, SwapMB: -1}
	if w.Kind == "container" {
		lim.SwapMB = w.LXCSwapMB
	}
	if w.Kind == "game" {
		lim.SwapMB = 0 // Docker swap headroom above RAM
		lim.PidsLimit = w.DockerPidsLimit
	}
	m.limits[id] = lim
	return id, nil
}

// ReadLimits implements LimitsChecker for the mock driver.
func (m *MockProvisioner) ReadLimits(providerID string) (*EnforcedLimits, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	lim, ok := m.limits[providerID]
	if !ok {
		return nil, fmt.Errorf("mock provisioner: unknown instance %s", providerID)
	}
	return &lim, nil
}

// ApplyLimits implements LimitsChecker for the mock driver.
func (m *MockProvisioner) ApplyLimits(providerID string, lim EnforcedLimits) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.FailApplyLimits {
		return fmt.Errorf("mock provisioner: ApplyLimits disabled by test hook")
	}
	if _, ok := m.instances[providerID]; !ok {
		return fmt.Errorf("mock provisioner: unknown instance %s", providerID)
	}
	m.limits[providerID] = lim
	m.calls = append(m.calls, "apply-limits:"+providerID)
	return nil
}

// SetLimits is the drift-injection hook for compliance tests: it
// rewrites the mock's enforced caps behind the service's back, the
// way a tampered or drifted node would present.
func (m *MockProvisioner) SetLimits(providerID string, lim EnforcedLimits) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.limits[providerID] = lim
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
	delete(m.backups, providerID)
	delete(m.snapshots, providerID)
	delete(m.limits, providerID)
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

// --- Phase 5: fake backups (BackupDriver) ---
// The mock records an archive handle per backup; Restore/Delete just
// verify the handle exists and log the call. No real data moves —
// the real archive path is the Docker agent's tar endpoint.

func (m *MockProvisioner) CreateBackup(providerID, name string) (string, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.instances[providerID]; !ok {
		return "", 0, fmt.Errorf("mock provisioner: unknown instance %s", providerID)
	}
	m.backupSeq++
	ref := fmt.Sprintf("mock-archive-%d", m.backupSeq)
	if m.backups[providerID] == nil {
		m.backups[providerID] = map[string]string{}
	}
	m.backups[providerID][ref] = name
	m.calls = append(m.calls, "backup:"+providerID+":"+ref)
	return ref, int64(len(name) + 42), nil // deterministic fake size
}

func (m *MockProvisioner) RestoreBackup(providerID, archiveRef string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.backups[providerID][archiveRef]; !ok {
		return fmt.Errorf("mock provisioner: unknown archive %s", archiveRef)
	}
	m.calls = append(m.calls, "restore:"+providerID+":"+archiveRef)
	return nil
}

func (m *MockProvisioner) DeleteBackup(providerID, archiveRef string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.backups[providerID][archiveRef]; !ok {
		return fmt.Errorf("mock provisioner: unknown archive %s", archiveRef)
	}
	delete(m.backups[providerID], archiveRef)
	m.calls = append(m.calls, "delete-backup:"+providerID+":"+archiveRef)
	return nil
}

// BackupCount reports how many fake archives an instance holds (tests).
func (m *MockProvisioner) BackupCount(providerID string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.backups[providerID])
}

// --- Phase 7: fake VPS snapshots (SnapshotDriver) ---
// Recorded handles only — the real snapshot path is the Proxmox
// driver's native snapshot endpoints.

func (m *MockProvisioner) CreateSnapshot(providerID, name string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.instances[providerID]; !ok {
		return "", fmt.Errorf("mock provisioner: unknown instance %s", providerID)
	}
	m.snapshotSeq++
	ref := fmt.Sprintf("mock-snap-%d", m.snapshotSeq)
	if m.snapshots[providerID] == nil {
		m.snapshots[providerID] = map[string]string{}
	}
	m.snapshots[providerID][ref] = name
	m.calls = append(m.calls, "snapshot:"+providerID+":"+ref)
	return ref, nil
}

func (m *MockProvisioner) RestoreSnapshot(providerID, ref string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.snapshots[providerID][ref]; !ok {
		return fmt.Errorf("mock provisioner: unknown snapshot %s", ref)
	}
	m.calls = append(m.calls, "snapshot-restore:"+providerID+":"+ref)
	return nil
}

func (m *MockProvisioner) DeleteSnapshot(providerID, ref string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.snapshots[providerID][ref]; !ok {
		return fmt.Errorf("mock provisioner: unknown snapshot %s", ref)
	}
	delete(m.snapshots[providerID], ref)
	m.calls = append(m.calls, "snapshot-delete:"+providerID+":"+ref)
	return nil
}

// SnapshotCount reports how many fake snapshots an instance holds (tests).
func (m *MockProvisioner) SnapshotCount(providerID string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.snapshots[providerID])
}

// Calls returns a copy of the recorded driver call log (tests).
func (m *MockProvisioner) Calls() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, len(m.calls))
	copy(out, m.calls)
	return out
}
