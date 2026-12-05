package scp

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"
)

// ---------- Altare pass, Part B: strict resource limitation ----------
//
// "Dedicated" allocation: with strict limits on, a workload's engine
// caps EQUAL its reservation — an LXC container gets cpulimit = its
// CPU% (no burst above it), memory = its RAM, swap = 0; a Docker
// container gets Memory = its RAM with MemorySwap = Memory (no swap
// beyond RAM) and NanoCpus = its CPU% exactly. Node capacity checks
// (pickProxmoxNode / pickAgentNode) already sum reservations with no
// oversubscription factor, so a reservation is exclusive capacity on
// the node, not a share of an overcommitted pool.
//
// Enforcement is three-layered:
//  1. Validation: per-kind strict caps (config entries) reject
//     oversize creates/resizes with a 400, distinct from the pool
//     over-allocation 409.
//  2. Create-time: drivers set the caps and READ THEM BACK; a node
//     that reports more than the reservation gets one config fix,
//     and if it still disagrees the workload is deleted and the
//     create fails.
//  3. Compliance: the 30s worker re-reads enforced limits for
//     running LXC/Docker workloads (throttled per workload by
//     limits.compliance_minutes), re-applies drifted caps, and stops
//     + flags workloads whose caps cannot be corrected.

// EnforcedLimits is one workload's engine-side caps, in panel units.
type EnforcedLimits struct {
	CPUPercent int   `json:"cpu_percent"`
	RAMMB      int   `json:"ram_mb"`
	DiskMB     int   `json:"disk_mb"`
	SwapMB     int   `json:"swap_mb"`    // LXC only; -1 = not applicable
	PidsLimit  int64 `json:"pids_limit"` // Docker only; 0 = not applicable/unset
}

// LimitsChecker is the optional driver capability behind strict
// enforcement: read the caps the engine currently enforces, and
// force them back to a reservation.
type LimitsChecker interface {
	ReadLimits(providerID string) (*EnforcedLimits, error)
	ApplyLimits(providerID string, lim EnforcedLimits) error
}

func (s *Service) strictEnabled() bool { return s.cfgInt("limits.strict_enabled", 1) == 1 }

// cfgInt is cfgI narrowed to int for the panel's size fields.
func (s *Service) cfgInt(key string, def int64) int { return int(s.cfgI(key, def)) }

// cfgStr reads a JSON-string config entry (kind "json").
func (s *Service) cfgStr(key, def string) string {
	raw, ok := s.cfgRaw(key)
	if !ok || raw == "" {
		return def
	}
	var v string
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return def
	}
	return v
}

// strictCaps returns the per-kind single-workload caps for the
// workload's engine: containers are LXC, game/app workloads are
// Docker. VMs are outside Part B and report ok=false.
func (s *Service) strictCaps(kind string) (cpu, ram, disk int, ok bool) {
	switch kind {
	case "container":
		return s.cfgInt("limits.lxc_max_cpu_percent", 1000),
			s.cfgInt("limits.lxc_max_ram_mb", 65536),
			s.cfgInt("limits.lxc_max_disk_mb", 102400), true
	case "game":
		return s.cfgInt("limits.docker_max_cpu_percent", 1000),
			s.cfgInt("limits.docker_max_ram_mb", 65536),
			s.cfgInt("limits.docker_max_disk_mb", 102400), true
	}
	return 0, 0, 0, false
}

// validateStrictCaps rejects a create/resize size above the per-kind
// strict cap with a validation error (HTTP 400) — deliberately a
// different failure from pool over-allocation (HTTP 409): the size
// itself is not permitted on this engine at all.
func (s *Service) validateStrictCaps(kind string, cpu, ram, disk int) error {
	if !s.strictEnabled() {
		return nil
	}
	mc, mr, md, ok := s.strictCaps(kind)
	if !ok {
		return nil
	}
	engine := "LXC"
	if kind == "game" {
		engine = "Docker"
	}
	switch {
	case cpu > mc:
		return fmt.Errorf("%w: cpu %d%% exceeds the strict %s cap of %d%% per workload", ErrValidation, cpu, engine, mc)
	case ram > mr:
		return fmt.Errorf("%w: ram %d MB exceeds the strict %s cap of %d MB per workload", ErrValidation, ram, engine, mr)
	case disk > md:
		return fmt.Errorf("%w: disk %d MB exceeds the strict %s cap of %d MB per workload", ErrValidation, disk, engine, md)
	}
	return nil
}

// applyLimitInputs stamps the transient strict-limit driver inputs
// (LXC swap, Docker PidsLimit) from live config onto a workload
// about to be handed to a driver. Called on every driver-create path
// (direct create and queue release), since the values are never
// persisted.
func (s *Service) applyLimitInputs(w *Workload) {
	w.LXCSwapMB = s.cfgInt("limits.lxc_swap_mb", 0)
	w.DockerPidsLimit = s.cfgI("limits.docker_pids_limit", 512)
}

// reservationLimits is the EnforcedLimits a workload SHOULD have:
// exactly its reservation, plus the engine extras from config.
func (s *Service) reservationLimits(w *Workload) EnforcedLimits {
	lim := EnforcedLimits{CPUPercent: w.CPUPercent, RAMMB: w.RAMMB, DiskMB: w.DiskMB, SwapMB: -1}
	switch w.Kind {
	case "container":
		lim.SwapMB = s.cfgInt("limits.lxc_swap_mb", 0)
	case "game":
		// For Docker, SwapMB is swap HEADROOM above RAM
		// (MemorySwap - Memory): the strict allowance is 0.
		lim.SwapMB = 0
		lim.PidsLimit = s.cfgI("limits.docker_pids_limit", 512)
	}
	return lim
}

// limitsExceed reports whether the engine-side caps exceed the
// reservation. LXC values arrive rounded UP by the node (cores are
// whole, rootfs is whole GB), so disk/cpu comparisons for LXC allow
// that rounding: the binding LXC caps are cpulimit (exact percent)
// and memory (exact MB), which the driver reports in panel units.
func limitsExceed(actual, want EnforcedLimits) (bool, string) {
	if actual.CPUPercent > want.CPUPercent {
		return true, fmt.Sprintf("cpu %d%% > reserved %d%%", actual.CPUPercent, want.CPUPercent)
	}
	if actual.RAMMB > want.RAMMB {
		return true, fmt.Sprintf("ram %d MB > reserved %d MB", actual.RAMMB, want.RAMMB)
	}
	if want.SwapMB >= 0 && actual.SwapMB > want.SwapMB {
		return true, fmt.Sprintf("swap %d MB > allowed %d MB", actual.SwapMB, want.SwapMB)
	}
	if want.PidsLimit > 0 && (actual.PidsLimit == 0 || actual.PidsLimit > want.PidsLimit) {
		return true, fmt.Sprintf("pids limit %d > allowed %d", actual.PidsLimit, want.PidsLimit)
	}
	return false, ""
}

// ---------- limits view (detail page "Limits" section) ----------

type WorkloadLimitsView struct {
	WorkloadID   string          `json:"workload_id"`
	Strict       bool            `json:"strict"`
	Dedicated    bool            `json:"dedicated"`
	Reserved     EnforcedLimits  `json:"reserved"`
	Enforced     *EnforcedLimits `json:"enforced,omitempty"`
	EnforcedNote string          `json:"enforced_note,omitempty"`
}

// WorkloadLimits returns the reserved vs enforced limits for one of
// the caller's workloads. Enforced values come from a live driver
// read-back; drivers without the capability report a note instead
// of invented numbers.
func (s *Service) WorkloadLimits(a *Account, id string) (*WorkloadLimitsView, error) {
	w, err := s.workloadByID(id)
	if err != nil || w.AccountID != a.ID {
		return nil, ErrNotFound
	}
	view := &WorkloadLimitsView{
		WorkloadID: w.ID,
		Strict:     s.strictEnabled(),
		Reserved:   s.reservationLimits(w),
	}
	view.Dedicated = view.Strict && (w.Kind == "container" || w.Kind == "game")
	if w.ProviderID == "" {
		view.EnforcedNote = "not provisioned yet"
		return view, nil
	}
	lc, ok := s.provFor(w).(LimitsChecker)
	if !ok {
		view.EnforcedNote = "driver does not expose live limit read-back"
		return view, nil
	}
	actual, err := lc.ReadLimits(w.ProviderID)
	if err != nil {
		view.EnforcedNote = "read-back failed: " + err.Error()
		return view, nil
	}
	view.Enforced = actual
	return view, nil
}

// ---------- compliance worker ----------

// complianceState throttles per-workload re-reads. Kept in memory:
// a restart simply re-checks everything once.
type complianceState struct {
	mu   sync.Mutex
	last map[string]time.Time
}

func (s *Service) compliance() *complianceState {
	if s.cs == nil {
		s.cs = &complianceState{last: map[string]time.Time{}}
	}
	return s.cs
}

func (c *complianceState) due(id string, now time.Time, interval time.Duration) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if t, ok := c.last[id]; ok && now.Sub(t) < interval {
		return false
	}
	c.last[id] = now
	return true
}

// ComplianceTick is the worker's strict-limits pass. For every
// running LXC/Docker workload (mock included — the mock implements
// the same read-back) it compares the engine's enforced caps with
// the reservation: drift is re-applied; a workload whose caps cannot
// be corrected is stopped and flagged on the owner's standing.
func (s *Service) ComplianceTick() (checked, corrected, stopped int) {
	if !s.strictEnabled() {
		return 0, 0, 0
	}
	interval := time.Duration(s.cfgInt("limits.compliance_minutes", 5)) * time.Minute
	now := s.clock.Now()
	rows, err := s.store.query(`SELECT ` + workloadCols + ` FROM workloads WHERE state='running' AND kind IN ('container','game') AND provider_id != ''`)
	if err != nil {
		return 0, 0, 0
	}
	defer rows.Close()
	var ws []*Workload
	for rows.Next() {
		if w, err := scanWorkload(rows); err == nil {
			ws = append(ws, w)
		}
	}
	rows.Close()
	for _, w := range ws {
		if !s.compliance().due(w.ID, now, interval) {
			continue
		}
		lc, ok := s.provFor(w).(LimitsChecker)
		if !ok {
			continue
		}
		checked++
		want := s.reservationLimits(w)
		actual, err := lc.ReadLimits(w.ProviderID)
		if err != nil {
			continue // node unreachable: nothing proven, try next round
		}
		over, why := limitsExceed(*actual, want)
		if !over {
			continue
		}
		if err := lc.ApplyLimits(w.ProviderID, want); err == nil {
			// Verify the correction landed before calling it fixed.
			if back, err := lc.ReadLimits(w.ProviderID); err == nil {
				if still, _ := limitsExceed(*back, want); !still {
					corrected++
					s.audit(w.AccountID, "system", "limits.drift_corrected",
						fmt.Sprintf("workload %s (%s): enforced limits exceeded reservation (%s); re-applied reservation caps", w.ID, w.Name, why))
					continue
				}
			}
		}
		// Uncorrectable drift: stop the workload and flag it.
		prov := s.provFor(w)
		_ = prov.Stop(w.ProviderID)
		s.writeMu.Lock()
		_, _ = s.store.exec(`UPDATE workloads SET state='stopped', updated_at=? WHERE id=?`, fmtT(s.clock.Now()), w.ID)
		s.recordLimitDriftSignalLocked(w.AccountID,
			fmt.Sprintf("workload %s (%s): %s; limits could not be re-applied, workload stopped", w.ID, w.Name, why))
		s.writeMu.Unlock()
		stopped++
	}
	return checked, corrected, stopped
}

// recordLimitDriftSignalLocked mirrors the claim-fraud signal
// pattern: the signal is standing-visible, and every
// FraudSignalThreshold-th signal inside the window becomes a ladder
// offence (class limit_drift). Caller holds writeMu.
func (s *Service) recordLimitDriftSignalLocked(accountID, detail string) {
	now := s.clock.Now()
	_, _ = s.store.exec(
		`INSERT INTO standing_entries(account_id, kind, reason, created_at) VALUES(?,?,?,?)`,
		accountID, "limit_drift_signal", detail, fmtT(now))
	s.audit(accountID, "system", "limits.drift_signal", detail)
	cutoff := fmtT(now.Add(-s.FraudSignalWindow))
	var n int
	if err := s.store.queryRow(
		`SELECT COUNT(*) FROM standing_entries WHERE account_id=? AND kind='limit_drift_signal' AND created_at>=?`,
		accountID, cutoff).Scan(&n); err != nil {
		return
	}
	if s.FraudSignalThreshold > 0 && n%int(s.FraudSignalThreshold) == 0 {
		_, _ = s.recordOffenceLocked("system", accountID, "limit_drift",
			fmt.Sprintf("%d resource-limit drift signals in %s (latest: %s)", n, s.FraudSignalWindow, detail))
	}
}

// ---------- create rate limit ----------

// CreateRateOK reports whether the account is inside its hourly
// create budget, counting successful creates from the audit trail.
// A tripped limit is itself audited (throttled to one entry per
// account per hour so the log cannot be flooded by retries).
func (s *Service) CreateRateOK(a *Account) bool {
	limit := s.cfgInt("limits.create_per_hour", 10)
	if limit <= 0 {
		return true
	}
	now := s.clock.Now()
	cutoff := fmtT(now.Add(-time.Hour))
	var n int
	if err := s.store.queryRow(
		`SELECT COUNT(*) FROM audit_log WHERE account_id=? AND action IN ('workload.create','workload.paid_create') AND created_at>=?`,
		a.ID, cutoff).Scan(&n); err != nil {
		return true // never block creates on a counting failure
	}
	if n < limit {
		return true
	}
	var recent int
	_ = s.store.queryRow(
		`SELECT COUNT(*) FROM audit_log WHERE account_id=? AND action='workload.create_rate_limited' AND created_at>=?`,
		a.ID, cutoff).Scan(&recent)
	if recent == 0 {
		s.audit(a.ID, a.ID, "workload.create_rate_limited",
			fmt.Sprintf("create rate limit hit: %d creates in the last hour (limit %d)", n, limit))
	}
	return false
}

// ---------- platform info for the wizard ----------

type NodePublic struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Driver   string `json:"driver"`
	Status   string `json:"status"`
	Location string `json:"location"`
}

type PlatformInfo struct {
	StrictEnabled bool           `json:"strict_enabled"`
	DefaultRegion string         `json:"default_region"`
	MaxWorkloads  int            `json:"max_workloads_per_account"`
	LXCCaps       EnforcedLimits `json:"lxc_caps"`
	DockerCaps    EnforcedLimits `json:"docker_caps"`
	Nodes         []NodePublic   `json:"nodes"`
}

// PlatformInfo serves the create wizard + list header: node registry
// (no secrets — endpoint/token never leave the admin surface), the
// strict caps that bound the size steppers, and the account quota.
func (s *Service) PlatformInfo() (*PlatformInfo, error) {
	nodes, err := s.ListNodes()
	if err != nil {
		return nil, err
	}
	out := &PlatformInfo{
		StrictEnabled: s.strictEnabled(),
		DefaultRegion: s.cfgStr("platform.default_region", "Frankfurt, Germany"),
		MaxWorkloads:  s.cfgInt("limits.max_workloads_per_account", 0),
		Nodes:         []NodePublic{},
	}
	lc, lr, ld, _ := s.strictCaps("container")
	out.LXCCaps = EnforcedLimits{CPUPercent: lc, RAMMB: lr, DiskMB: ld, SwapMB: s.cfgInt("limits.lxc_swap_mb", 0)}
	dc, dr, dd, _ := s.strictCaps("game")
	out.DockerCaps = EnforcedLimits{CPUPercent: dc, RAMMB: dr, DiskMB: dd, PidsLimit: s.cfgI("limits.docker_pids_limit", 512)}
	for _, n := range nodes {
		loc := n.Location
		if strings.TrimSpace(loc) == "" {
			loc = out.DefaultRegion
		}
		out.Nodes = append(out.Nodes, NodePublic{ID: n.ID, Name: n.Name, Driver: n.Driver, Status: n.Status, Location: loc})
	}
	return out, nil
}
