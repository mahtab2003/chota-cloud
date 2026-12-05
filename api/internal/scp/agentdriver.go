package scp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"scp/api/internal/agentproto"
)

// AgentProvisioner is the panel-side driver for Docker node agents
// (Phase 3). It implements the same Provisioner interface as the mock
// and Proxmox drivers and speaks the agentproto contract: the panel
// pushes lifecycle calls to the agent over HTTP, authenticated with
// the per-node secret (X-Node-Secret). A short client timeout makes an
// offline agent fail fast; the service then persists nothing, so the
// pool reservation rolls back (asserted by tests).
type AgentProvisioner struct {
	BaseURL string // agent base URL, e.g. http://node1:9100
	Secret  string
	Client  *http.Client
}

func NewAgentProvisioner(baseURL, secret string) *AgentProvisioner {
	return &AgentProvisioner{
		BaseURL: strings.TrimRight(baseURL, "/"),
		Secret:  secret,
		Client:  &http.Client{Timeout: 15 * time.Second},
	}
}

// NewAgentFromNode builds the driver from a registered agent node. The
// node's api_token column carries the agent secret (see RegisterNode).
func NewAgentFromNode(n *Node) (*AgentProvisioner, error) {
	if n.Driver != "agent" {
		return nil, fmt.Errorf("node %s is not an agent node", n.Name)
	}
	return NewAgentProvisioner(n.Endpoint, n.apiToken), nil
}

func (d *AgentProvisioner) client() *http.Client {
	if d.Client != nil {
		return d.Client
	}
	return &http.Client{Timeout: 15 * time.Second}
}

func (d *AgentProvisioner) do(method, path string, body any) (json.RawMessage, error) {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, d.BaseURL+path, rdr)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set(agentproto.SecretHeader, d.Secret)
	resp, err := d.client().Do(req)
	if err != nil {
		return nil, fmt.Errorf("agent %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(raw))
		var er agentproto.ErrorResponse
		if json.Unmarshal(raw, &er) == nil && er.Error != "" {
			msg = er.Error
		}
		return nil, fmt.Errorf("agent %s %s: HTTP %d: %s", method, path, resp.StatusCode, msg)
	}
	return json.RawMessage(raw), nil
}

// Create sends the full workload spec (image, env, allocated ports,
// resource limits from the reservation) to the agent.
func (d *AgentProvisioner) Create(w *Workload) (string, error) {
	req := agentproto.CreateRequest{
		WorkloadID: w.ID, Name: w.Name, Image: w.Image,
		Env: w.Env, CPUPercent: w.CPUPercent, RAMMB: w.RAMMB,
		PidsLimit: w.DockerPidsLimit,
	}
	if t, ok := TemplateByID(w.TemplateID); ok {
		for i, cp := range t.ContainerPorts {
			if i < len(w.Ports) {
				req.Ports = append(req.Ports, agentproto.PortBinding{ContainerPort: cp, HostPort: w.Ports[i]})
			}
		}
	}
	raw, err := d.do("POST", "/v1/workloads", req)
	if err != nil {
		return "", err
	}
	var resp agentproto.CreateResponse
	if err := json.Unmarshal(raw, &resp); err != nil || resp.ProviderID == "" {
		return "", fmt.Errorf("agent create: bad response")
	}
	return resp.ProviderID, nil
}

func containerID(providerID string) (string, error) {
	id, ok := strings.CutPrefix(providerID, "agent:")
	if !ok || id == "" {
		return "", fmt.Errorf("agent: bad provider id %q", providerID)
	}
	return id, nil
}

func (d *AgentProvisioner) Start(providerID string) error {
	id, err := containerID(providerID)
	if err != nil {
		return err
	}
	_, err = d.do("POST", "/v1/workloads/"+id+"/start", nil)
	return err
}

func (d *AgentProvisioner) Stop(providerID string) error {
	id, err := containerID(providerID)
	if err != nil {
		return err
	}
	_, err = d.do("POST", "/v1/workloads/"+id+"/stop", nil)
	return err
}

func (d *AgentProvisioner) Delete(providerID string) error {
	id, err := containerID(providerID)
	if err != nil {
		return err
	}
	_, err = d.do("DELETE", "/v1/workloads/"+id, nil)
	return err
}

// --- Phase 5: user backups (BackupDriver) ---
// The agent archives the workload's data directory into a tar.gz in
// its backup store; the panel keeps only the record + handle.

func (d *AgentProvisioner) CreateBackup(providerID, name string) (string, int64, error) {
	id, err := containerID(providerID)
	if err != nil {
		return "", 0, err
	}
	raw, err := d.do("POST", "/v1/workloads/"+id+"/backups", agentproto.BackupCreateRequest{Name: name})
	if err != nil {
		return "", 0, err
	}
	var resp agentproto.BackupResponse
	if err := json.Unmarshal(raw, &resp); err != nil || resp.ArchiveRef == "" {
		return "", 0, fmt.Errorf("agent backup: bad response")
	}
	return resp.ArchiveRef, resp.SizeBytes, nil
}

func (d *AgentProvisioner) RestoreBackup(providerID, archiveRef string) error {
	id, err := containerID(providerID)
	if err != nil {
		return err
	}
	_, err = d.do("POST", "/v1/workloads/"+id+"/backups/restore", agentproto.BackupRestoreRequest{ArchiveRef: archiveRef})
	return err
}

func (d *AgentProvisioner) DeleteBackup(providerID, archiveRef string) error {
	id, err := containerID(providerID)
	if err != nil {
		return err
	}
	_, err = d.do("DELETE", "/v1/workloads/"+id+"/backups/"+archiveRef, nil)
	return err
}

// --- Altare Part B: strict limits over the agent API ---

// ReadLimits implements LimitsChecker: the agent inspects the
// container and reports the caps Docker enforces. DiskMB is 0:
// Docker has no per-container disk cap in this platform's model
// (the disk reservation is panel-side accounting), so disk is never
// drift-compared for Docker workloads.
func (d *AgentProvisioner) ReadLimits(providerID string) (*EnforcedLimits, error) {
	id, err := containerID(providerID)
	if err != nil {
		return nil, err
	}
	raw, err := d.do("GET", "/v1/workloads/"+id+"/limits", nil)
	if err != nil {
		return nil, err
	}
	var resp agentproto.LimitsResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("agent limits: bad response")
	}
	// Swap is reported as HEADROOM above RAM (MemorySwap - Memory):
	// the reservation allows 0 headroom. An unset MemorySwap (-1)
	// means Docker's own default (2x RAM) applies, so it is reported
	// as full-RAM headroom — drift either way.
	headroom := int64(0)
	switch {
	case resp.MemorySwapMB < 0:
		headroom = int64(resp.RAMMB)
	case resp.MemorySwapMB > int64(resp.RAMMB):
		headroom = resp.MemorySwapMB - int64(resp.RAMMB)
	}
	return &EnforcedLimits{
		CPUPercent: resp.CPUPercent, RAMMB: resp.RAMMB,
		SwapMB: int(headroom), PidsLimit: resp.PidsLimit,
	}, nil
}

// ApplyLimits implements LimitsChecker: the agent updates the
// container's caps (Docker applies them live) and re-verifies by
// inspect before reporting success.
func (d *AgentProvisioner) ApplyLimits(providerID string, lim EnforcedLimits) error {
	id, err := containerID(providerID)
	if err != nil {
		return err
	}
	_, err = d.do("POST", "/v1/workloads/"+id+"/limits", agentproto.LimitsRequest{
		CPUPercent: lim.CPUPercent, RAMMB: lim.RAMMB, PidsLimit: lim.PidsLimit,
	})
	return err
}

// Resize implements the Resizer capability for agent workloads: a
// live limits update (the new reservation becomes the new cap). The
// PidsLimit is restated by the agent from its tracked spec when the
// request omits it.
func (d *AgentProvisioner) Resize(providerID string, cpuPercent, ramMB, diskMB int) error {
	return d.ApplyLimits(providerID, EnforcedLimits{CPUPercent: cpuPercent, RAMMB: ramMB, DiskMB: diskMB, SwapMB: -1})
}

// Logs returns the container's log tail (implements LogTailer).
func (d *AgentProvisioner) Logs(providerID string, tail int) (string, error) {
	id, err := containerID(providerID)
	if err != nil {
		return "", err
	}
	if tail <= 0 {
		tail = 100
	}
	raw, err := d.do("GET", fmt.Sprintf("/v1/workloads/%s/logs?tail=%d", id, tail), nil)
	if err != nil {
		return "", err
	}
	var resp agentproto.LogsResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return "", fmt.Errorf("agent logs: bad response")
	}
	return resp.Logs, nil
}
