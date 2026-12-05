package scp

import (
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ProxmoxProvisioner is the REAL Proxmox VE driver: LXC containers
// (Phase 2) and KVM/QEMU virtual machines (Phase 4) behind one driver
// instance. It talks to the Proxmox HTTP API at
// {BaseURL}/api2/json/... and implements the same Provisioner interface
// as the mock driver. Create dispatches on the workload kind; lifecycle
// calls dispatch on the provider-ID prefix ("pve:" = LXC, legacy from
// Phase 2; "pveq:" = QEMU), so a mixed fleet works through one driver.
//
// Auth: either an API token (APIToken = "user@realm!tokenid=secret", sent
// as `Authorization: PVEAPIToken=...`) or username/password ticket auth
// (POST /access/ticket -> PVEAuthCookie + CSRFPreventionToken), matching
// how Proxmox itself authenticates API clients.
//
// HONEST STATUS: this driver is real code, unit/integration-tested
// against an in-repo fake Proxmox API server. It has NOT been run
// against a real Proxmox node — that is an owner-side gate (no node
// exists in this environment).
type ProxmoxProvisioner struct {
	BaseURL  string // e.g. https://pve1.example:8006
	Node     string // Proxmox node name, e.g. "pve1"
	APIToken string // optional: user@realm!tokenid=secret
	Username string // optional: ticket auth (e.g. root@pam)
	Password string // optional: ticket auth
	// Storage and template defaults for new containers.
	Storage  string // default "local-lvm"
	Template string // default debian-12 standard template on local storage
	// Network bridge for net0. Default "vmbr0".
	Bridge string
	// VMISO is the install-media reference (e.g.
	// "local:iso/debian-13-amd64-netinst.iso") used ONLY by the QEMU
	// direct-create fallback, when a workload has no clone template
	// configured. Empty = the fallback creates a disk-only VM.
	VMISO string
	// InsecureSkipVerify is needed for the self-signed certs most
	// Proxmox installs ship with. Operators should install a real cert
	// and leave this false; it defaults false here too.
	InsecureSkipVerify bool
	HTTPClient         *http.Client
	// TaskTimeout bounds waiting for a Proxmox task (create/start/...).
	TaskTimeout time.Duration

	mu       sync.Mutex
	ticket   string
	csrf     string
	ticketAt time.Time
}

func NewProxmoxProvisioner(baseURL, node string) *ProxmoxProvisioner {
	return &ProxmoxProvisioner{
		BaseURL:     strings.TrimRight(baseURL, "/"),
		Node:        node,
		Storage:     "local-lvm",
		Template:    "local:vztmpl/debian-12-standard_12.7-1_amd64.tar.zst",
		Bridge:      "vmbr0",
		TaskTimeout: 120 * time.Second,
	}
}

// NewProxmoxFromNode builds a driver from a registered node record.
func NewProxmoxFromNode(n *Node) (*ProxmoxProvisioner, error) {
	if n.Driver != "proxmox" {
		return nil, fmt.Errorf("node %s is not a proxmox node", n.Name)
	}
	p := NewProxmoxProvisioner(n.Endpoint, n.PVENode)
	p.APIToken = n.apiToken
	return p, nil
}

func (p *ProxmoxProvisioner) httpClient() *http.Client {
	if p.HTTPClient != nil {
		return p.HTTPClient
	}
	tr := &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: p.InsecureSkipVerify}} //nolint:gosec // operator choice, documented
	return &http.Client{Transport: tr, Timeout: 30 * time.Second}
}

// do performs one API call and unwraps Proxmox's {"data": ...} envelope.
// Non-2xx responses become errors carrying the server's message so node
// errors propagate to the caller instead of being swallowed.
func (p *ProxmoxProvisioner) do(method, path string, form url.Values) (json.RawMessage, error) {
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequest(method, p.BaseURL+"/api2/json"+path, body)
	if err != nil {
		return nil, err
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if err := p.applyAuth(req, method); err != nil {
		return nil, err
	}
	resp, err := p.httpClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("proxmox %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(raw))
		var env struct {
			Message string `json:"message"`
			Data    any    `json:"data"`
		}
		if json.Unmarshal(raw, &env) == nil && env.Message != "" {
			msg = env.Message
		}
		return nil, fmt.Errorf("proxmox %s %s: HTTP %d: %s", method, path, resp.StatusCode, msg)
	}
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("proxmox %s %s: bad response: %w", method, path, err)
	}
	return env.Data, nil
}

func (p *ProxmoxProvisioner) applyAuth(req *http.Request, method string) error {
	if p.APIToken != "" {
		req.Header.Set("Authorization", "PVEAPIToken="+p.APIToken)
		return nil
	}
	if p.Username == "" {
		return fmt.Errorf("proxmox: no credentials configured (set APIToken or Username/Password)")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ticket == "" || time.Since(p.ticketAt) > time.Hour {
		form := url.Values{"username": {p.Username}, "password": {p.Password}}
		r, err := http.NewRequest("POST", p.BaseURL+"/api2/json/access/ticket", strings.NewReader(form.Encode()))
		if err != nil {
			return err
		}
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp, err := p.httpClient().Do(r)
		if err != nil {
			return fmt.Errorf("proxmox ticket auth: %w", err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if resp.StatusCode != 200 {
			return fmt.Errorf("proxmox ticket auth: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
		}
		var env struct {
			Data struct {
				Ticket              string `json:"ticket"`
				CSRFPreventionToken string `json:"CSRFPreventionToken"`
			} `json:"data"`
		}
		if err := json.Unmarshal(raw, &env); err != nil || env.Data.Ticket == "" {
			return fmt.Errorf("proxmox ticket auth: bad response")
		}
		p.ticket, p.csrf, p.ticketAt = env.Data.Ticket, env.Data.CSRFPreventionToken, time.Now()
	}
	req.Header.Set("Cookie", "PVEAuthCookie="+p.ticket)
	if method != http.MethodGet {
		req.Header.Set("CSRFPreventionToken", p.csrf)
	}
	return nil
}

// waitTask polls a task UPID until it stops; a non-OK exit status is an
// error carrying the node's own exit status.
func (p *ProxmoxProvisioner) waitTask(upid string) error {
	if upid == "" {
		return nil
	}
	path := "/nodes/" + p.Node + "/tasks/" + url.PathEscape(upid) + "/status"
	deadline := time.Now().Add(p.TaskTimeout)
	for {
		data, err := p.do("GET", path, nil)
		if err != nil {
			return err
		}
		var st struct {
			Status     string `json:"status"`
			ExitStatus string `json:"exitstatus"`
		}
		if err := json.Unmarshal(data, &st); err != nil {
			return fmt.Errorf("proxmox task status: %w", err)
		}
		if st.Status == "stopped" {
			if st.ExitStatus != "" && st.ExitStatus != "OK" {
				return fmt.Errorf("proxmox task failed: %s", st.ExitStatus)
			}
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("proxmox task %s did not finish within %s", upid, p.TaskTimeout)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func pveProviderID(node string, vmid int) string { return fmt.Sprintf("pve:%s:%d", node, vmid) }

func pveQEMUProviderID(node string, vmid int) string { return fmt.Sprintf("pveq:%s:%d", node, vmid) }

func parsePVEProviderID(id string) (node string, vmid int, err error) {
	node, _, vmid, err = parsePVEKind(id)
	return node, vmid, err
}

// parsePVEKind splits a provider ID into node, API segment
// ("lxc" | "qemu") and VMID. "pve:" IDs are LXC (Phase 2 legacy);
// "pveq:" IDs are QEMU/KVM (Phase 4).
func parsePVEKind(id string) (node, segment string, vmid int, err error) {
	parts := strings.Split(id, ":")
	if len(parts) != 3 {
		return "", "", 0, fmt.Errorf("proxmox: bad provider id %q", id)
	}
	switch parts[0] {
	case "pve":
		segment = "lxc"
	case "pveq":
		segment = "qemu"
	default:
		return "", "", 0, fmt.Errorf("proxmox: bad provider id %q", id)
	}
	vmid, err = strconv.Atoi(parts[2])
	if err != nil {
		return "", "", 0, fmt.Errorf("proxmox: bad provider id %q", id)
	}
	return parts[1], segment, vmid, nil
}

// Create dispatches on the workload kind: "vm" -> QEMU/KVM (Phase 4),
// anything else -> LXC (Phase 2).
func (p *ProxmoxProvisioner) Create(w *Workload) (string, error) {
	if w.Kind == "vm" {
		return p.createQEMU(w)
	}
	return p.createLXC(w)
}

// nextVMID asks the cluster for a free VMID.
func (p *ProxmoxProvisioner) nextVMID() (int, error) {
	data, err := p.do("GET", "/cluster/nextid", nil)
	if err != nil {
		return 0, err
	}
	var vmidRaw string
	if err := json.Unmarshal(data, &vmidRaw); err != nil {
		// Some versions return a bare number.
		var n int
		if err2 := json.Unmarshal(data, &n); err2 != nil {
			return 0, fmt.Errorf("proxmox nextid: %w", err)
		} else {
			vmidRaw = strconv.Itoa(n)
		}
	}
	vmid, err := strconv.Atoi(strings.TrimSpace(vmidRaw))
	if err != nil {
		return 0, fmt.Errorf("proxmox nextid %q: %w", vmidRaw, err)
	}
	return vmid, nil
}

// createLXC allocates a VMID, creates the LXC with the workload's reserved
// CPU/RAM/disk, and waits for the create task. If the task fails on the
// node, the half-created container is deleted again before returning the
// error, so a failed create leaves nothing behind on either side.
func (p *ProxmoxProvisioner) createLXC(w *Workload) (string, error) {
	vmid, err := p.nextVMID()
	if err != nil {
		return "", err
	}
	cores := int(math.Ceil(float64(w.CPUPercent) / 100))
	if cores < 1 {
		cores = 1
	}
	diskGB := int(math.Ceil(float64(w.DiskMB) / 1024))
	if diskGB < 1 {
		diskGB = 1
	}
	hostname := sanitizePVEName(w.Name)
	// Design4: a sandbox created from an OS template uses that
	// entry's vztmpl reference; containers without one keep the
	// node's configured default template.
	osTemplate := p.Template
	if w.LXCTemplate != "" {
		osTemplate = w.LXCTemplate
	}
	form := url.Values{
		"vmid":         {strconv.Itoa(vmid)},
		"hostname":     {hostname},
		"ostemplate":   {osTemplate},
		"cores":        {strconv.Itoa(cores)},
		"memory":       {strconv.Itoa(w.RAMMB)},
		"swap":         {strconv.Itoa(w.LXCSwapMB)},
		"rootfs":       {fmt.Sprintf("%s:%d", p.Storage, diskGB)},
		"net0":         {fmt.Sprintf("name=eth0,bridge=%s,ip=dhcp", p.Bridge)},
		"unprivileged": {"1"},
	}
	// Altare Part B — strict limits on the create payload itself:
	// cpulimit is the host-level cap in whole-core units, so the
	// reservation's CPU% maps to cpuPercent/100 (100% = "1"): the
	// container can never burst above its reservation even though
	// `cores` (ceil) may round the visible vCPU count up. cpuunits
	// is pinned to the Proxmox default so shares are explicit.
	// Disk IO throttling is deliberately NOT set: Proxmox exposes it
	// only as rootfs mount options on newer versions, and the
	// reservation model has no IO dimension — documented in
	// docs/ALTARE-REPORT.md.
	form.Set("cpulimit", formatCPULimit(w.CPUPercent))
	form.Set("cpuunits", "1024")
	data, err := p.do("POST", "/nodes/"+p.Node+"/lxc", form)
	if err != nil {
		return "", err
	}
	var upid string
	_ = json.Unmarshal(data, &upid)
	if err := p.waitTask(upid); err != nil {
		// Partial failure: remove the half-created container so the
		// node and the platform agree that nothing exists.
		_, _ = p.do("DELETE", fmt.Sprintf("/nodes/%s/lxc/%d", p.Node, vmid), nil)
		return "", err
	}
	pid := pveProviderID(p.Node, vmid)
	// Read-back verification: the node's own config must not exceed
	// the reservation. One corrective config PUT is attempted; if
	// the node still disagrees, the container is deleted and the
	// create fails — a workload is never left running over its cap.
	if err := p.verifyLXCLimits(pid, w); err != nil {
		_, _ = p.do("DELETE", fmt.Sprintf("/nodes/%s/lxc/%d", p.Node, vmid), nil)
		return "", err
	}
	return pid, nil
}

// formatCPULimit renders a CPU percent as Proxmox's cpulimit value
// (whole-core units): 50 -> "0.5", 100 -> "1", 250 -> "2.5".
func formatCPULimit(cpuPercent int) string {
	return strconv.FormatFloat(float64(cpuPercent)/100, 'f', -1, 64)
}

// lxcLimitForm is the config payload that pins an LXC to a
// reservation (used by create verification fixes, Resize and the
// compliance worker via ApplyLimits).
func lxcLimitForm(cpuPercent, ramMB, swapMB int) url.Values {
	cores := int(math.Ceil(float64(cpuPercent) / 100))
	if cores < 1 {
		cores = 1
	}
	return url.Values{
		"cores":    {strconv.Itoa(cores)},
		"cpulimit": {formatCPULimit(cpuPercent)},
		"cpuunits": {"1024"},
		"memory":   {strconv.Itoa(ramMB)},
		"swap":     {strconv.Itoa(swapMB)},
	}
}

// verifyLXCLimits reads the container config back and asserts the
// enforced caps do not exceed the reservation, fixing them once via
// config PUT when they do.
func (p *ProxmoxProvisioner) verifyLXCLimits(providerID string, w *Workload) error {
	want := EnforcedLimits{CPUPercent: w.CPUPercent, RAMMB: w.RAMMB, DiskMB: w.DiskMB, SwapMB: w.LXCSwapMB}
	actual, err := p.ReadLimits(providerID)
	if err != nil {
		return fmt.Errorf("proxmox limit read-back after create: %w", err)
	}
	if over, why := limitsExceed(*actual, want); over {
		if err := p.ApplyLimits(providerID, want); err != nil {
			return fmt.Errorf("proxmox limit read-back: node reports %s and the corrective config update failed: %w", why, err)
		}
		actual, err = p.ReadLimits(providerID)
		if err != nil {
			return fmt.Errorf("proxmox limit read-back after fix: %w", err)
		}
		if over, why := limitsExceed(*actual, want); over {
			return fmt.Errorf("proxmox limit read-back: node still reports %s after a corrective update; refusing to leave an over-limit container", why)
		}
	}
	return nil
}

// sanitizePVEName maps a workload name onto the [a-zA-Z0-9-] alphabet
// Proxmox accepts for host/VM names.
func sanitizePVEName(name string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' {
			return r
		}
		return '-'
	}, name)
}

// ---------- QEMU / KVM (Phase 4) ----------

// createQEMU creates a KVM virtual machine. The VM itself gets the
// size the user requested (cores = ceil(cpu%/100), RAM and disk as
// requested): the DECIDED 2x charge is a POOL reservation multiplier
// applied by the service (Workload.Cost), never a node-side size.
//
// Primary path — CLONE: when the workload carries a template VMID
// (from the VM template catalogue), the VM is cloned from the
// operator-prepared template on the node (full clone onto the
// configured storage), then resized/configured to the request:
// cores/memory/name and any cloud-init fields are set via the config
// endpoint, and the boot disk is grown via the resize endpoint when
// the request exceeds the template's own disk (clones cannot shrink).
//
// NODE-SIDE REQUIREMENT (operator): a template VM with the
// catalogue's VMID must exist on the node, built from the matching
// cloud image, marked as a template, with cloud-init installed. If no
// such template exists the clone call fails on the node and the error
// propagates (nothing is left behind — see cleanup below).
//
// Fallback path — DIRECT CREATE: with no template configured, a fresh
// VM is created with a new disk on the configured storage and, when
// VMISO is set, that install media attached. Cloud-init fields, when
// present, attach a cloud-init drive (ide2).
//
// Any failure after the VMID exists deletes the half-created VM
// before returning the error, mirroring the LXC create guarantee.
func (p *ProxmoxProvisioner) createQEMU(w *Workload) (string, error) {
	vmid, err := p.nextVMID()
	if err != nil {
		return "", err
	}
	cores := int(math.Ceil(float64(w.CPUPercent) / 100))
	if cores < 1 {
		cores = 1
	}
	diskGB := int(math.Ceil(float64(w.DiskMB) / 1024))
	if diskGB < 1 {
		diskGB = 1
	}
	name := sanitizePVEName(w.Name)
	base := fmt.Sprintf("/nodes/%s/qemu/%d", p.Node, vmid)

	if w.VMTemplateVMID > 0 {
		// --- clone path ---
		form := url.Values{
			"newid":   {strconv.Itoa(vmid)},
			"name":    {name},
			"full":    {"1"},
			"storage": {p.Storage},
		}
		data, err := p.do("POST", fmt.Sprintf("/nodes/%s/qemu/%d/clone", p.Node, w.VMTemplateVMID), form)
		if err != nil {
			return "", err
		}
		var upid string
		_ = json.Unmarshal(data, &upid)
		if err := p.waitTask(upid); err != nil {
			_, _ = p.do("DELETE", base, nil)
			return "", err
		}
		// Configure the clone to the requested size + identity.
		cfg := url.Values{
			"name":   {name},
			"cores":  {strconv.Itoa(cores)},
			"memory": {strconv.Itoa(w.RAMMB)},
		}
		p.applyCloudInit(cfg, w, true)
		if _, err := p.do("PUT", base+"/config", cfg); err != nil {
			_, _ = p.do("DELETE", base, nil)
			return "", err
		}
		// Grow the boot disk if the request exceeds the template's.
		if tplGB := int(math.Ceil(float64(w.VMTemplateDiskMB) / 1024)); w.VMTemplateDiskMB > 0 && diskGB > tplGB {
			form := url.Values{"disk": {"scsi0"}, "size": {fmt.Sprintf("%dG", diskGB)}}
			if _, err := p.do("POST", base+"/resize", form); err != nil {
				_, _ = p.do("DELETE", base, nil)
				return "", err
			}
		}
		return pveQEMUProviderID(p.Node, vmid), nil
	}

	// --- direct-create fallback (no template configured) ---
	form := url.Values{
		"vmid":   {strconv.Itoa(vmid)},
		"name":   {name},
		"cores":  {strconv.Itoa(cores)},
		"memory": {strconv.Itoa(w.RAMMB)},
		"ostype": {"l26"},
		"scsi0":  {fmt.Sprintf("%s:%d", p.Storage, diskGB)},
		"net0":   {fmt.Sprintf("virtio,bridge=%s", p.Bridge)},
	}
	if p.VMISO != "" {
		form.Set("ide0", p.VMISO+",media=cdrom")
	}
	if w.CIUser != "" || w.CIPassword != "" || w.SSHKeys != "" {
		// A cloud-init drive carries the identity into the guest.
		form.Set("ide2", p.Storage+":cloudinit")
		p.applyCloudInit(form, w, true)
	}
	data, err := p.do("POST", "/nodes/"+p.Node+"/qemu", form)
	if err != nil {
		return "", err
	}
	var upid string
	_ = json.Unmarshal(data, &upid)
	if err := p.waitTask(upid); err != nil {
		_, _ = p.do("DELETE", base, nil)
		return "", err
	}
	return pveQEMUProviderID(p.Node, vmid), nil
}

// applyCloudInit writes the cloud-init fields Proxmox accepts into a
// config form: ciuser / cipassword / sshkeys (URL-encoded by the API
// convention) and a DHCP ipconfig0 so the guest comes up on the
// network. The password is passed through only — never stored by the
// driver.
func (p *ProxmoxProvisioner) applyCloudInit(form url.Values, w *Workload, dhcp bool) {
	if w.CIUser != "" {
		form.Set("ciuser", w.CIUser)
	}
	if w.CIPassword != "" {
		form.Set("cipassword", w.CIPassword)
	}
	if w.SSHKeys != "" {
		form.Set("sshkeys", url.QueryEscape(w.SSHKeys))
	}
	if dhcp {
		form.Set("ipconfig0", "ip=dhcp")
	}
}

// VMConfig is the read-back of a virtual machine's live configuration.
type VMConfig struct {
	Name     string `json:"name"`
	Cores    int    `json:"cores"`
	MemoryMB int    `json:"memory_mb"`
	BootDisk string `json:"boot_disk"` // raw scsi0 value, e.g. "local-lvm:10"
	OSType   string `json:"os_type"`
	CIUser   string `json:"ci_user,omitempty"`
}

// VMConfig reads a QEMU workload's config back from the node.
func (p *ProxmoxProvisioner) VMConfig(providerID string) (*VMConfig, error) {
	_, seg, vmid, err := parsePVEKind(providerID)
	if err != nil {
		return nil, err
	}
	if seg != "qemu" {
		return nil, fmt.Errorf("proxmox: %s is not a QEMU workload", providerID)
	}
	data, err := p.do("GET", fmt.Sprintf("/nodes/%s/qemu/%d/config", p.Node, vmid), nil)
	if err != nil {
		return nil, err
	}
	var raw struct {
		Name   string `json:"name"`
		Cores  int    `json:"cores"`
		Memory int    `json:"memory"`
		SCSI0  string `json:"scsi0"`
		OSType string `json:"ostype"`
		CIUser string `json:"ciuser"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	return &VMConfig{Name: raw.Name, Cores: raw.Cores, MemoryMB: raw.Memory, BootDisk: raw.SCSI0, OSType: raw.OSType, CIUser: raw.CIUser}, nil
}

func (p *ProxmoxProvisioner) Start(providerID string) error {
	_, seg, vmid, err := parsePVEKind(providerID)
	if err != nil {
		return err
	}
	data, err := p.do("POST", fmt.Sprintf("/nodes/%s/%s/%d/status/start", p.Node, seg, vmid), url.Values{})
	if err != nil {
		return err
	}
	var upid string
	_ = json.Unmarshal(data, &upid)
	return p.waitTask(upid)
}

// Stop semantics (documented choice, both kinds): Proxmox
// status/stop — a hard stop, like pulling the plug. For QEMU the
// alternative, status/shutdown, asks the guest to power off over ACPI
// and hangs indefinitely on guests without a running guest agent /
// ACPI handler, which a freshly-cloned cloud image may not have. The
// platform's Stop is therefore the deterministic hard stop; graceful
// shutdown can be added per-workload later.
func (p *ProxmoxProvisioner) Stop(providerID string) error {
	_, seg, vmid, err := parsePVEKind(providerID)
	if err != nil {
		return err
	}
	data, err := p.do("POST", fmt.Sprintf("/nodes/%s/%s/%d/status/stop", p.Node, seg, vmid), url.Values{})
	if err != nil {
		return err
	}
	var upid string
	_ = json.Unmarshal(data, &upid)
	return p.waitTask(upid)
}

// Delete stops the guest first if it is running (Proxmox refuses to
// delete a running CT/VM), then deletes it and waits for the task.
func (p *ProxmoxProvisioner) Delete(providerID string) error {
	_, seg, vmid, err := parsePVEKind(providerID)
	if err != nil {
		return err
	}
	if st, err := p.Status(providerID); err == nil && st == "running" {
		if err := p.Stop(providerID); err != nil {
			return err
		}
	}
	data, err := p.do("DELETE", fmt.Sprintf("/nodes/%s/%s/%d", p.Node, seg, vmid), nil)
	if err != nil {
		return err
	}
	var upid string
	_ = json.Unmarshal(data, &upid)
	return p.waitTask(upid)
}

// Status maps the Proxmox guest status onto platform states.
func (p *ProxmoxProvisioner) Status(providerID string) (string, error) {
	_, seg, vmid, err := parsePVEKind(providerID)
	if err != nil {
		return "", err
	}
	data, err := p.do("GET", fmt.Sprintf("/nodes/%s/%s/%d/status/current", p.Node, seg, vmid), nil)
	if err != nil {
		return "", err
	}
	var st struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(data, &st); err != nil {
		return "", err
	}
	switch st.Status {
	case "running":
		return "running", nil
	default:
		return "stopped", nil
	}
}

// ---------- paid VPS snapshots (Phase 7; Plan v2 §4 add-on) ----------
// Native Proxmox snapshots, for both LXC and QEMU guests:
//   create:   POST   /nodes/{n}/{seg}/{id}/snapshot            (name, vmstate=0)
//   rollback: POST   /nodes/{n}/{seg}/{id}/snapshot/{name}/rollback
//   delete:   DELETE /nodes/{n}/{seg}/{id}/snapshot/{name}
//   list:     GET    /nodes/{n}/{seg}/{id}/snapshot
// Each returns a task UPID that is waited on like every other
// mutating call. The snapshot name the service hands in is already
// platform-generated ("scp-<hex>"); sanitizeSnapshotName keeps it
// inside the alphabet Proxmox accepts regardless.

// SnapshotInfo is one entry of a guest's snapshot list read-back.
type SnapshotInfo struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	CreatedAt   int64  `json:"snaptime,omitempty"` // unix seconds, 0 for the "current" pseudo-entry
}

func sanitizeSnapshotName(name string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			return r
		}
		return '-'
	}, name)
}

// CreateSnapshot takes a native snapshot of the guest and returns
// the snapshot name as the provider ref. vmstate=0: the snapshot
// holds the disk state only, not live RAM — the cheap, durable
// kind, and the only kind LXC supports uniformly.
func (p *ProxmoxProvisioner) CreateSnapshot(providerID, name string) (string, error) {
	_, seg, vmid, err := parsePVEKind(providerID)
	if err != nil {
		return "", err
	}
	snap := sanitizeSnapshotName(name)
	form := url.Values{"snapname": {snap}, "vmstate": {"0"},
		"description": {"single-cloud-platform paid snapshot"}}
	data, err := p.do("POST", fmt.Sprintf("/nodes/%s/%s/%d/snapshot", p.Node, seg, vmid), form)
	if err != nil {
		return "", err
	}
	var upid string
	_ = json.Unmarshal(data, &upid)
	if err := p.waitTask(upid); err != nil {
		// Partial failure: try to drop the half-made snapshot so the
		// node and the platform agree nothing was kept (and the
		// service refunds the charge on this error path).
		_, _ = p.do("DELETE", fmt.Sprintf("/nodes/%s/%s/%d/snapshot/%s", p.Node, seg, vmid, snap), nil)
		return "", err
	}
	return snap, nil
}

// RestoreSnapshot rolls the guest back to a snapshot. Proxmox
// refuses a rollback for a running guest; the service stops the
// workload before calling this (and leaves it stopped).
func (p *ProxmoxProvisioner) RestoreSnapshot(providerID, ref string) error {
	_, seg, vmid, err := parsePVEKind(providerID)
	if err != nil {
		return err
	}
	data, err := p.do("POST", fmt.Sprintf("/nodes/%s/%s/%d/snapshot/%s/rollback", p.Node, seg, vmid, url.PathEscape(ref)), url.Values{})
	if err != nil {
		return err
	}
	var upid string
	_ = json.Unmarshal(data, &upid)
	return p.waitTask(upid)
}

// DeleteSnapshot removes one snapshot from the node.
func (p *ProxmoxProvisioner) DeleteSnapshot(providerID, ref string) error {
	_, seg, vmid, err := parsePVEKind(providerID)
	if err != nil {
		return err
	}
	data, err := p.do("DELETE", fmt.Sprintf("/nodes/%s/%s/%d/snapshot/%s", p.Node, seg, vmid, url.PathEscape(ref)), nil)
	if err != nil {
		return err
	}
	var upid string
	_ = json.Unmarshal(data, &upid)
	return p.waitTask(upid)
}

// ListSnapshots reads the guest's snapshot list back from the node
// (the API's "current" pseudo-entry is filtered out).
func (p *ProxmoxProvisioner) ListSnapshots(providerID string) ([]SnapshotInfo, error) {
	_, seg, vmid, err := parsePVEKind(providerID)
	if err != nil {
		return nil, err
	}
	data, err := p.do("GET", fmt.Sprintf("/nodes/%s/%s/%d/snapshot", p.Node, seg, vmid), nil)
	if err != nil {
		return nil, err
	}
	var raw []struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		SnapTime    int64  `json:"snaptime"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	out := []SnapshotInfo{}
	for _, r := range raw {
		if r.Name == "current" {
			continue
		}
		out = append(out, SnapshotInfo{Name: r.Name, Description: r.Description, CreatedAt: r.SnapTime})
	}
	return out, nil
}

// LXConfig is the read-back of a container's live configuration.
type LXConfig struct {
	Hostname string `json:"hostname"`
	Cores    int    `json:"cores"`
	MemoryMB int    `json:"memory_mb"`
	RootFS   string `json:"rootfs"`
	// Altare Part B: the strict-limit fields. CPULimit is in
	// whole-core units (1 = one full core), as Proxmox reports it.
	CPULimit float64 `json:"cpulimit"`
	CPUUnits int     `json:"cpuunits"`
	SwapMB   int     `json:"swap_mb"`
}

// pveFlexFloat parses a Proxmox config value that may arrive as a
// JSON number or a quoted string.
func pveFlexFloat(raw json.RawMessage) float64 {
	if len(raw) == 0 {
		return 0
	}
	var f float64
	if err := json.Unmarshal(raw, &f); err == nil {
		return f
	}
	var str string
	if err := json.Unmarshal(raw, &str); err == nil {
		f, _ = strconv.ParseFloat(strings.TrimSpace(str), 64)
		return f
	}
	return 0
}

// Config reads the container's config back from the node (used by tests
// and by future drift detection).
func (p *ProxmoxProvisioner) Config(providerID string) (*LXConfig, error) {
	_, vmid, err := parsePVEProviderID(providerID)
	if err != nil {
		return nil, err
	}
	data, err := p.do("GET", fmt.Sprintf("/nodes/%s/lxc/%d/config", p.Node, vmid), nil)
	if err != nil {
		return nil, err
	}
	var raw struct {
		Hostname string          `json:"hostname"`
		RootFS   string          `json:"rootfs"`
		Cores    json.RawMessage `json:"cores"`
		Memory   json.RawMessage `json:"memory"`
		Swap     json.RawMessage `json:"swap"`
		CPULimit json.RawMessage `json:"cpulimit"`
		CPUUnits json.RawMessage `json:"cpuunits"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	return &LXConfig{
		Hostname: raw.Hostname, RootFS: raw.RootFS,
		Cores:    int(pveFlexFloat(raw.Cores)),
		MemoryMB: int(pveFlexFloat(raw.Memory)),
		SwapMB:   int(pveFlexFloat(raw.Swap)),
		CPULimit: pveFlexFloat(raw.CPULimit),
		CPUUnits: int(pveFlexFloat(raw.CPUUnits)),
	}, nil
}

// ReadLimits implements LimitsChecker for LXC containers: the
// enforced caps in panel units. CPU comes from cpulimit (the binding
// cap); when a node reports no cpulimit, cores*100 is the honest
// fallback (it can only over-report, which the fixer then pins).
func (p *ProxmoxProvisioner) ReadLimits(providerID string) (*EnforcedLimits, error) {
	if strings.HasPrefix(providerID, "pveq:") {
		return nil, fmt.Errorf("limit read-back is implemented for LXC containers, not KVM guests")
	}
	cfg, err := p.Config(providerID)
	if err != nil {
		return nil, err
	}
	cpu := int(math.Round(cfg.CPULimit * 100))
	if cfg.CPULimit == 0 {
		cpu = cfg.Cores * 100
	}
	diskMB := 0
	if i := strings.LastIndex(cfg.RootFS, ":"); i >= 0 {
		if gb, err := strconv.Atoi(strings.TrimSpace(cfg.RootFS[i+1:])); err == nil {
			diskMB = gb * 1024
		}
	}
	return &EnforcedLimits{CPUPercent: cpu, RAMMB: cfg.MemoryMB, DiskMB: diskMB, SwapMB: cfg.SwapMB}, nil
}

// ApplyLimits implements LimitsChecker for LXC containers: one
// config PUT pinning cores/cpulimit/cpuunits/memory/swap to the
// reservation, plus a rootfs grow when the reservation's disk is
// larger than the node's current volume (LXC disks never shrink).
func (p *ProxmoxProvisioner) ApplyLimits(providerID string, lim EnforcedLimits) error {
	_, vmid, err := parsePVEProviderID(providerID)
	if err != nil {
		return err
	}
	if strings.HasPrefix(providerID, "pveq:") {
		return fmt.Errorf("limit enforcement is implemented for LXC containers, not KVM guests")
	}
	swap := lim.SwapMB
	if swap < 0 {
		swap = 0
	}
	if _, err := p.do("PUT", fmt.Sprintf("/nodes/%s/lxc/%d/config", p.Node, vmid), lxcLimitForm(lim.CPUPercent, lim.RAMMB, swap)); err != nil {
		return err
	}
	if lim.DiskMB > 0 {
		cur, err := p.ReadLimits(providerID)
		if err == nil && cur.DiskMB > 0 && lim.DiskMB > cur.DiskMB {
			deltaGB := int(math.Ceil(float64(lim.DiskMB-cur.DiskMB) / 1024))
			form := url.Values{"disk": {"rootfs"}, "size": {"+" + strconv.Itoa(deltaGB) + "G"}}
			if _, err := p.do("PUT", fmt.Sprintf("/nodes/%s/lxc/%d/resize", p.Node, vmid), form); err != nil {
				return fmt.Errorf("proxmox rootfs grow: %w", err)
			}
		}
	}
	return nil
}

// Resize implements the Resizer capability for LXC containers: the
// same strict config update as ApplyLimits (a resize can never
// weaken the caps — the new reservation becomes the new cap).
// KVM guests keep the honest stop-first behaviour of the service.
func (p *ProxmoxProvisioner) Resize(providerID string, cpuPercent, ramMB, diskMB int) error {
	if strings.HasPrefix(providerID, "pveq:") {
		return fmt.Errorf("live resize is implemented for LXC containers, not KVM guests; stop the VM first")
	}
	cur, err := p.ReadLimits(providerID)
	if err != nil {
		return err
	}
	if diskMB < cur.DiskMB {
		return fmt.Errorf("LXC disks cannot shrink (current %d MB, requested %d MB); create a new container instead", cur.DiskMB, diskMB)
	}
	// Swap follows the strict default on resize (0 unless the
	// service's compliance pass re-applies a configured allowance —
	// ApplyLimits from the service always carries the config value).
	return p.ApplyLimits(providerID, EnforcedLimits{CPUPercent: cpuPercent, RAMMB: ramMB, DiskMB: diskMB, SwapMB: 0})
}
