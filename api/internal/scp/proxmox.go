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

// ProxmoxProvisioner is the REAL Proxmox VE driver for LXC containers
// (Phase 2). It talks to the Proxmox HTTP API at
// {BaseURL}/api2/json/... and implements the same Provisioner interface
// as the mock driver.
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

func parsePVEProviderID(id string) (node string, vmid int, err error) {
	parts := strings.Split(id, ":")
	if len(parts) != 3 || parts[0] != "pve" {
		return "", 0, fmt.Errorf("proxmox: bad provider id %q", id)
	}
	vmid, err = strconv.Atoi(parts[2])
	if err != nil {
		return "", 0, fmt.Errorf("proxmox: bad provider id %q", id)
	}
	return parts[1], vmid, nil
}

// Create allocates a VMID, creates the LXC with the workload's reserved
// CPU/RAM/disk, and waits for the create task. If the task fails on the
// node, the half-created container is deleted again before returning the
// error, so a failed create leaves nothing behind on either side.
func (p *ProxmoxProvisioner) Create(w *Workload) (string, error) {
	data, err := p.do("GET", "/cluster/nextid", nil)
	if err != nil {
		return "", err
	}
	var vmidRaw string
	if err := json.Unmarshal(data, &vmidRaw); err != nil {
		// Some versions return a bare number.
		var n int
		if err2 := json.Unmarshal(data, &n); err2 != nil {
			return "", fmt.Errorf("proxmox nextid: %w", err)
		} else {
			vmidRaw = strconv.Itoa(n)
		}
	}
	vmid, err := strconv.Atoi(strings.TrimSpace(vmidRaw))
	if err != nil {
		return "", fmt.Errorf("proxmox nextid %q: %w", vmidRaw, err)
	}
	cores := int(math.Ceil(float64(w.CPUPercent) / 100))
	if cores < 1 {
		cores = 1
	}
	diskGB := int(math.Ceil(float64(w.DiskMB) / 1024))
	if diskGB < 1 {
		diskGB = 1
	}
	hostname := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' {
			return r
		}
		return '-'
	}, w.Name)
	form := url.Values{
		"vmid":         {strconv.Itoa(vmid)},
		"hostname":     {hostname},
		"ostemplate":   {p.Template},
		"cores":        {strconv.Itoa(cores)},
		"memory":       {strconv.Itoa(w.RAMMB)},
		"swap":         {"0"},
		"rootfs":       {fmt.Sprintf("%s:%d", p.Storage, diskGB)},
		"net0":         {fmt.Sprintf("name=eth0,bridge=%s,ip=dhcp", p.Bridge)},
		"unprivileged": {"1"},
	}
	data, err = p.do("POST", "/nodes/"+p.Node+"/lxc", form)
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
	return pveProviderID(p.Node, vmid), nil
}

func (p *ProxmoxProvisioner) Start(providerID string) error {
	_, vmid, err := parsePVEProviderID(providerID)
	if err != nil {
		return err
	}
	data, err := p.do("POST", fmt.Sprintf("/nodes/%s/lxc/%d/status/start", p.Node, vmid), url.Values{})
	if err != nil {
		return err
	}
	var upid string
	_ = json.Unmarshal(data, &upid)
	return p.waitTask(upid)
}

func (p *ProxmoxProvisioner) Stop(providerID string) error {
	_, vmid, err := parsePVEProviderID(providerID)
	if err != nil {
		return err
	}
	data, err := p.do("POST", fmt.Sprintf("/nodes/%s/lxc/%d/status/stop", p.Node, vmid), url.Values{})
	if err != nil {
		return err
	}
	var upid string
	_ = json.Unmarshal(data, &upid)
	return p.waitTask(upid)
}

// Delete stops the container first if it is running (Proxmox refuses to
// delete a running CT), then deletes it and waits for the task.
func (p *ProxmoxProvisioner) Delete(providerID string) error {
	_, vmid, err := parsePVEProviderID(providerID)
	if err != nil {
		return err
	}
	if st, err := p.Status(providerID); err == nil && st == "running" {
		if err := p.Stop(providerID); err != nil {
			return err
		}
	}
	data, err := p.do("DELETE", fmt.Sprintf("/nodes/%s/lxc/%d", p.Node, vmid), nil)
	if err != nil {
		return err
	}
	var upid string
	_ = json.Unmarshal(data, &upid)
	return p.waitTask(upid)
}

// Status maps the Proxmox container status onto platform states.
func (p *ProxmoxProvisioner) Status(providerID string) (string, error) {
	_, vmid, err := parsePVEProviderID(providerID)
	if err != nil {
		return "", err
	}
	data, err := p.do("GET", fmt.Sprintf("/nodes/%s/lxc/%d/status/current", p.Node, vmid), nil)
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

// LXConfig is the read-back of a container's live configuration.
type LXConfig struct {
	Hostname string `json:"hostname"`
	Cores    int    `json:"cores"`
	MemoryMB int    `json:"memory_mb"`
	RootFS   string `json:"rootfs"`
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
		Hostname string `json:"hostname"`
		Cores    int    `json:"cores"`
		Memory   int    `json:"memory"`
		RootFS   string `json:"rootfs"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	return &LXConfig{Hostname: raw.Hostname, Cores: raw.Cores, MemoryMB: raw.Memory, RootFS: raw.RootFS}, nil
}
