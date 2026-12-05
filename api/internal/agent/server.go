package agent

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"

	"scp/api/internal/agentproto"
)

// Server is the agent's lifecycle API. It tracks the workloads it has
// created (provider id -> spec) so heartbeats can report the usage
// those workloads reserve; Docker remains the source of truth for
// which containers are actually running.
type Server struct {
	Secret string
	Docker *DockerClient
	// DataDir is the agent's local store: data/<container id>/ is a
	// workload's data directory (Phase 5 backups tar it up). Set via
	// SCP_AGENT_DATA_DIR in the binary; tests point it at a TempDir.
	DataDir string

	mu      sync.Mutex
	tracked map[string]*trackedWorkload // container id -> spec
}

type trackedWorkload struct {
	WorkloadID string
	Name       string
	CPUPercent int
	RAMMB      int
	PidsLimit  int64
}

func NewServer(secret string, docker *DockerClient) *Server {
	dataDir := os.Getenv("SCP_AGENT_DATA_DIR")
	if dataDir == "" {
		dataDir = "./scp-agent-data"
	}
	return &Server{Secret: secret, Docker: docker, DataDir: dataDir, tracked: map[string]*trackedWorkload{}}
}

// Handler returns the agent's HTTP handler (secret-authenticated
// except /healthz).
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("POST /v1/workloads", s.auth(s.handleCreate))
	mux.HandleFunc("POST /v1/workloads/{id}/start", s.auth(func(w http.ResponseWriter, r *http.Request) {
		s.lifecycle(w, r, s.Docker.StartContainer, "started")
	}))
	mux.HandleFunc("POST /v1/workloads/{id}/stop", s.auth(func(w http.ResponseWriter, r *http.Request) {
		s.lifecycle(w, r, s.Docker.StopContainer, "stopped")
	}))
	mux.HandleFunc("DELETE /v1/workloads/{id}", s.auth(s.handleDelete))
	mux.HandleFunc("GET /v1/workloads/{id}/logs", s.auth(s.handleLogs))
	// Altare Part B: strict-limit read-back + correction.
	mux.HandleFunc("GET /v1/workloads/{id}/limits", s.auth(s.handleGetLimits))
	mux.HandleFunc("POST /v1/workloads/{id}/limits", s.auth(s.handleSetLimits))
	// Phase 5: user backups of the workload's data directory.
	mux.HandleFunc("POST /v1/workloads/{id}/backups", s.auth(s.handleBackupCreate))
	mux.HandleFunc("POST /v1/workloads/{id}/backups/restore", s.auth(s.handleBackupRestore))
	mux.HandleFunc("DELETE /v1/workloads/{id}/backups/{ref}", s.auth(s.handleBackupDelete))
	return mux
}

func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		got := r.Header.Get(agentproto.SecretHeader)
		if s.Secret == "" || subtle.ConstantTimeCompare([]byte(got), []byte(s.Secret)) != 1 {
			writeJSON(w, 401, agentproto.ErrorResponse{Error: "unauthorized: bad node secret"})
			return
		}
		next(w, r)
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	writeJSON(w, 502, agentproto.ErrorResponse{Error: err.Error()})
}

// containerName is the Docker container name for a workload id
// (Docker names allow [a-zA-Z0-9_.-]; platform ids are hex).
func containerName(workloadID string) string {
	name := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' || r == '.' {
			return r
		}
		return '-'
	}, workloadID)
	return "scp-" + name
}

func (s *Server) handleCreate(w http.ResponseWriter, r *http.Request) {
	var req agentproto.CreateRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, 400, agentproto.ErrorResponse{Error: "bad request body"})
		return
	}
	if req.Image == "" || req.WorkloadID == "" {
		writeJSON(w, 400, agentproto.ErrorResponse{Error: "image and workload_id are required"})
		return
	}
	// Pull first: a pull failure must fail the create BEFORE any
	// container exists, and the error propagates to the panel.
	if err := s.Docker.PullImage(req.Image); err != nil {
		writeErr(w, err)
		return
	}
	spec := ContainerSpec{
		Name: containerName(req.WorkloadID), Image: req.Image, Env: req.Env,
		CPUPercent: req.CPUPercent, RAMMB: req.RAMMB, PidsLimit: req.PidsLimit,
	}
	for _, p := range req.Ports {
		spec.Ports = append(spec.Ports, PortPair{ContainerPort: p.ContainerPort, HostPort: p.HostPort})
	}
	id, err := s.Docker.CreateContainer(spec)
	if err != nil {
		writeErr(w, err)
		return
	}
	// Strict-limit read-back: inspect the fresh container and verify
	// Docker really applied the caps. On any drift the container is
	// removed and the create fails — an over-limit container is
	// never left behind.
	if err := verifyCaps(s.Docker, id, req.CPUPercent, req.RAMMB, req.PidsLimit); err != nil {
		_ = s.Docker.RemoveContainer(id)
		writeErr(w, err)
		return
	}
	s.mu.Lock()
	s.tracked[id] = &trackedWorkload{WorkloadID: req.WorkloadID, Name: req.Name, CPUPercent: req.CPUPercent, RAMMB: req.RAMMB, PidsLimit: req.PidsLimit}
	s.mu.Unlock()
	s.initDataDir(id, req)
	writeJSON(w, 201, agentproto.CreateResponse{ProviderID: "agent:" + id})
}

// verifyCaps compares a container's inspected caps with the spec it
// was created from. MemorySwap must equal Memory (no swap beyond
// RAM); an unset (-1) or larger MemorySwap is drift.
func verifyCaps(d *DockerClient, id string, cpuPercent, ramMB int, pidsLimit int64) error {
	lim, err := d.InspectLimits(id)
	if err != nil {
		return fmt.Errorf("limit read-back after create: %w", err)
	}
	switch {
	case lim.CPUPercent != cpuPercent:
		return fmt.Errorf("limit drift after create: NanoCpus reports %d%% CPU, spec was %d%%", lim.CPUPercent, cpuPercent)
	case lim.RAMMB != ramMB:
		return fmt.Errorf("limit drift after create: Memory reports %d MB, spec was %d MB", lim.RAMMB, ramMB)
	case lim.MemorySwapMB != int64(ramMB):
		return fmt.Errorf("limit drift after create: MemorySwap reports %d MB, must equal Memory %d MB (no swap beyond RAM)", lim.MemorySwapMB, ramMB)
	case pidsLimit > 0 && lim.PidsLimit != pidsLimit:
		return fmt.Errorf("limit drift after create: PidsLimit reports %d, spec was %d", lim.PidsLimit, pidsLimit)
	}
	return nil
}

func (s *Server) handleGetLimits(w http.ResponseWriter, r *http.Request) {
	lim, err := s.Docker.InspectLimits(r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, agentproto.LimitsResponse{
		CPUPercent: lim.CPUPercent, RAMMB: lim.RAMMB,
		MemorySwapMB: lim.MemorySwapMB, PidsLimit: lim.PidsLimit,
	})
}

func (s *Server) handleSetLimits(w http.ResponseWriter, r *http.Request) {
	var req agentproto.LimitsRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, 400, agentproto.ErrorResponse{Error: "bad request body"})
		return
	}
	id := r.PathValue("id")
	pids := req.PidsLimit
	if pids == 0 {
		// Keep the create-time PidsLimit when the caller does not
		// restate it (the panel's reservation carries it, but a plain
		// resize must not silently un-cap the container).
		s.mu.Lock()
		if t, ok := s.tracked[id]; ok {
			pids = t.PidsLimit
		}
		s.mu.Unlock()
	}
	if err := s.Docker.UpdateLimits(id, req.CPUPercent, req.RAMMB, pids); err != nil {
		writeErr(w, err)
		return
	}
	if err := verifyCaps(s.Docker, id, req.CPUPercent, req.RAMMB, pids); err != nil {
		writeErr(w, err)
		return
	}
	s.mu.Lock()
	if t, ok := s.tracked[id]; ok {
		t.CPUPercent, t.RAMMB, t.PidsLimit = req.CPUPercent, req.RAMMB, pids
	}
	s.mu.Unlock()
	writeJSON(w, 200, map[string]string{"status": "limits applied"})
}

func (s *Server) lifecycle(w http.ResponseWriter, r *http.Request, fn func(string) error, done string) {
	id := r.PathValue("id")
	if err := fn(id); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"status": done})
}

func (s *Server) handleDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.Docker.RemoveContainer(id); err != nil {
		writeErr(w, err)
		return
	}
	s.mu.Lock()
	delete(s.tracked, id)
	s.mu.Unlock()
	// The data directory goes with the container; backup archives
	// stay until the panel deletes them explicitly (it does, as part
	// of workload deletion).
	_ = os.RemoveAll(s.dataDir(id))
	writeJSON(w, 200, map[string]string{"status": "deleted"})
}

func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	tail := 100
	if v := r.URL.Query().Get("tail"); v != "" {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil && n > 0 {
			tail = n
		}
	}
	logs, err := s.Docker.Logs(r.PathValue("id"), tail)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, agentproto.LogsResponse{Logs: logs})
}

// Usage reports the node's usage for heartbeats: running containers
// (from Docker, filtered to containers this agent tracks) and the
// CPU/RAM those running workloads reserve.
func (s *Server) Usage() (usedCPU, usedRAMMB, running int, err error) {
	containers, err := s.Docker.ListContainers()
	if err != nil {
		return 0, 0, 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range containers {
		t, ok := s.tracked[c.ID]
		if !ok || c.State != "running" {
			continue
		}
		running++
		usedCPU += t.CPUPercent
		usedRAMMB += t.RAMMB
	}
	return usedCPU, usedRAMMB, running, nil
}

// TrackedCount is how many workloads the agent has created and not
// deleted (tests/diagnostics).
func (s *Server) TrackedCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.tracked)
}
