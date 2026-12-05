// Package agent is the node agent for game/app workloads (Phase 3).
// It runs on a workload node, serves the agentproto lifecycle API to
// the panel, executes it against the Docker Engine API, and pushes
// heartbeats to the panel's Phase 2 node registry.
//
// HONEST STATUS: the Docker client speaks the real Docker Engine API
// shape (images/create, containers/create, start/stop, DELETE, logs,
// containers/json) over HTTP. In this build environment there is NO
// Docker daemon, so it is tested end-to-end against an in-repo FAKE
// Docker API server. A real-Docker test is a later, owner-side gate.
package agent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DockerClient is a minimal Docker Engine API client (HTTP transport;
// point it at a tcp:// daemon or a proxy — unix sockets are a later
// refinement).
type DockerClient struct {
	BaseURL string // e.g. http://127.0.0.1:2375
	HTTP    *http.Client
}

func NewDockerClient(baseURL string) *DockerClient {
	return &DockerClient{
		BaseURL: strings.TrimRight(baseURL, "/"),
		HTTP:    &http.Client{Timeout: 60 * time.Second},
	}
}

func (c *DockerClient) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 60 * time.Second}
}

func (c *DockerClient) do(method, path string, body any) (json.RawMessage, error) {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.BaseURL+path, rdr)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http().Do(req)
	if err != nil {
		return nil, fmt.Errorf("docker %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(raw))
		var er struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(raw, &er) == nil && er.Message != "" {
			msg = er.Message
		}
		return nil, fmt.Errorf("docker %s %s: HTTP %d: %s", method, path, resp.StatusCode, msg)
	}
	return json.RawMessage(raw), nil
}

// splitImageRef splits "name:tag" (tag defaults to "latest"); a colon
// in a registry port is not a tag separator.
func splitImageRef(ref string) (name, tag string) {
	if i := strings.LastIndex(ref, ":"); i > strings.LastIndex(ref, "/") && i >= 0 {
		return ref[:i], ref[i+1:]
	}
	return ref, "latest"
}

// PullImage pulls (or verifies) an image: POST /images/create.
func (c *DockerClient) PullImage(ref string) error {
	name, tag := splitImageRef(ref)
	q := url.Values{"fromImage": {name}, "tag": {tag}}
	_, err := c.do("POST", "/images/create?"+q.Encode(), nil)
	return err
}

// ContainerSpec is what the agent asks Docker to create.
type ContainerSpec struct {
	Name       string
	Image      string
	Env        map[string]string
	Ports      []PortPair
	CPUPercent int
	RAMMB      int
	// PidsLimit caps processes/threads in the container (strict
	// limits); 0 = leave unset.
	PidsLimit int64
}

// cpuShares maps a CPU percent onto Docker's relative weight:
// 100% (one full core of entitlement) = the conventional 1024.
func cpuShares(cpuPercent int) int64 {
	if cpuPercent <= 0 {
		return 1024
	}
	return int64(cpuPercent) * 1024 / 100
}

// hostConfig builds the strict HostConfig for a spec: hard caps
// equal to the reservation. MemorySwap == Memory means the
// container may not swap beyond its RAM (Docker semantics: total
// memory+swap ceiling equals RAM, i.e. no swap headroom).
// NoNewPrivileges is set (it does not break game servers — they
// never legitimately gain privileges via setuid binaries);
// ReadonlyRootfs is deliberately NOT set: game servers write world
// data outside their data volume (configs, logs, caches in the
// image's working directory), so a read-only rootfs would break
// them — the trade-off is documented in docs/ALTARE-REPORT.md.
func hostConfig(spec ContainerSpec, bindings map[string][]map[string]string) map[string]any {
	mem := int64(spec.RAMMB) * 1024 * 1024
	hc := map[string]any{
		"PortBindings":  bindings,
		"Memory":        mem,
		"MemorySwap":    mem,
		"NanoCpus":      int64(spec.CPUPercent) * 10_000_000, // 100% == 1 CPU == 1e9
		"CpuShares":     cpuShares(spec.CPUPercent),
		"SecurityOpt":   []string{"no-new-privileges"},
		"RestartPolicy": map[string]string{"Name": "unless-stopped"},
	}
	if spec.PidsLimit > 0 {
		hc["PidsLimit"] = spec.PidsLimit
	}
	return hc
}

// PortPair is one container->host port binding.
type PortPair struct {
	ContainerPort int
	HostPort      int
}

// CreateContainer creates (but does not start) a container with the
// spec's env, port bindings, CPU/RAM limits and an unless-stopped
// restart policy. Returns the Docker container id.
func (c *DockerClient) CreateContainer(spec ContainerSpec) (string, error) {
	envList := make([]string, 0, len(spec.Env))
	for k, v := range spec.Env {
		envList = append(envList, k+"="+v)
	}
	exposed := map[string]struct{}{}
	bindings := map[string][]map[string]string{}
	for _, p := range spec.Ports {
		key := strconv.Itoa(p.ContainerPort) + "/tcp"
		exposed[key] = struct{}{}
		bindings[key] = []map[string]string{{"HostPort": strconv.Itoa(p.HostPort)}}
	}
	body := map[string]any{
		"Image":        spec.Image,
		"Env":          envList,
		"ExposedPorts": exposed,
		"HostConfig":   hostConfig(spec, bindings),
	}
	raw, err := c.do("POST", "/containers/create?name="+url.QueryEscape(spec.Name), body)
	if err != nil {
		return "", err
	}
	var resp struct {
		ID string `json:"Id"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil || resp.ID == "" {
		return "", fmt.Errorf("docker create: bad response")
	}
	return resp.ID, nil
}

// ContainerLimits is a container's enforced caps in panel units,
// read back from Docker inspect.
type ContainerLimits struct {
	CPUPercent   int
	RAMMB        int
	MemorySwapMB int64 // -1 = engine reports unset
	PidsLimit    int64
}

// InspectLimits reads a container's enforced caps back from Docker
// (GET /containers/{id}/json) — the read-back half of strict limits.
func (c *DockerClient) InspectLimits(id string) (*ContainerLimits, error) {
	raw, err := c.do("GET", "/containers/"+id+"/json", nil)
	if err != nil {
		return nil, err
	}
	var insp struct {
		HostConfig struct {
			Memory     int64 `json:"Memory"`
			MemorySwap int64 `json:"MemorySwap"`
			NanoCpus   int64 `json:"NanoCpus"`
			PidsLimit  int64 `json:"PidsLimit"`
		} `json:"HostConfig"`
	}
	if err := json.Unmarshal(raw, &insp); err != nil {
		return nil, fmt.Errorf("docker inspect: %w", err)
	}
	out := &ContainerLimits{
		CPUPercent: int(insp.HostConfig.NanoCpus / 10_000_000),
		RAMMB:      int(insp.HostConfig.Memory / (1024 * 1024)),
		PidsLimit:  insp.HostConfig.PidsLimit,
	}
	if insp.HostConfig.MemorySwap > 0 {
		out.MemorySwapMB = insp.HostConfig.MemorySwap / (1024 * 1024)
	} else {
		out.MemorySwapMB = -1 // engine reports unset
	}
	return out, nil
}

// UpdateLimits forces a container's caps via POST
// /containers/{id}/update (Docker applies CPU/memory limits to
// running containers live).
func (c *DockerClient) UpdateLimits(id string, cpuPercent, ramMB int, pidsLimit int64) error {
	mem := int64(ramMB) * 1024 * 1024
	body := map[string]any{
		"Memory":     mem,
		"MemorySwap": mem,
		"NanoCpus":   int64(cpuPercent) * 10_000_000,
		"CpuShares":  cpuShares(cpuPercent),
	}
	if pidsLimit > 0 {
		body["PidsLimit"] = pidsLimit
	}
	_, err := c.do("POST", "/containers/"+id+"/update", body)
	return err
}

func (c *DockerClient) StartContainer(id string) error {
	_, err := c.do("POST", "/containers/"+id+"/start", nil)
	return err
}

func (c *DockerClient) StopContainer(id string) error {
	_, err := c.do("POST", "/containers/"+id+"/stop", nil)
	return err
}

// RemoveContainer force-removes a container (running or not).
func (c *DockerClient) RemoveContainer(id string) error {
	_, err := c.do("DELETE", "/containers/"+id+"?force=true", nil)
	return err
}

// Logs returns the container's combined stdout+stderr tail. Docker
// frames log output with an 8-byte multiplex header per chunk when the
// container has no TTY; strip those headers so callers get plain text.
func (c *DockerClient) Logs(id string, tail int) (string, error) {
	if tail <= 0 {
		tail = 100
	}
	raw, err := c.do("GET", fmt.Sprintf("/containers/%s/logs?stdout=true&stderr=true&tail=%d", id, tail), nil)
	if err != nil {
		return "", err
	}
	return stripLogFrames(raw), nil
}

func stripLogFrames(raw []byte) string {
	// Heuristic: a frame header is [stream,0,0,0,len32be] and the
	// declared length must fit the remaining bytes. If the payload
	// doesn't parse as frames, return it as-is (TTY containers and
	// the fake both produce plain text).
	var out []byte
	b := raw
	for len(b) > 0 {
		if len(b) >= 8 && b[1] == 0 && b[2] == 0 && b[3] == 0 {
			n := int(b[4])<<24 | int(b[5])<<16 | int(b[6])<<8 | int(b[7])
			if n >= 0 && 8+n <= len(b) {
				out = append(out, b[8:8+n]...)
				b = b[8+n:]
				continue
			}
		}
		return string(raw)
	}
	return string(out)
}

// ContainerInfo is the subset of GET /containers/json we use.
type ContainerInfo struct {
	ID     string   `json:"Id"`
	Names  []string `json:"Names"`
	Image  string   `json:"Image"`
	State  string   `json:"State"` // running | exited | created | ...
	Status string   `json:"Status"`
}

// ListContainers lists all containers (running and stopped).
func (c *DockerClient) ListContainers() ([]ContainerInfo, error) {
	raw, err := c.do("GET", "/containers/json?all=true", nil)
	if err != nil {
		return nil, err
	}
	var out []ContainerInfo
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("docker list: %w", err)
	}
	return out, nil
}
