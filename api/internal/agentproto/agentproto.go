// Package agentproto defines the JSON contract between the panel and a
// node agent (Phase 3). It is deliberately tiny and versioned by the
// /v1/ path prefix.
//
// Transport design (documented choice): the PANEL pushes. The panel
// calls the agent's HTTP API directly; the agent never needs to reach
// workload state on the panel, and a dead agent fails a create fast
// and cleanly. The agent separately PUSHES heartbeats to the panel
// (the Phase 2 registry endpoint) on its own ticker.
//
// Auth: every panel->agent call carries the per-node secret in the
// X-Node-Secret header; the agent compares it in constant time. The
// same secret authenticates the agent's heartbeats to the panel.
package agentproto

// PortBinding pairs a container-side port with the host port the
// platform allocated for it.
type PortBinding struct {
	ContainerPort int `json:"container_port"`
	HostPort      int `json:"host_port"`
}

// CreateRequest is the full workload spec the panel sends on create.
type CreateRequest struct {
	WorkloadID string            `json:"workload_id"`
	Name       string            `json:"name"`
	Image      string            `json:"image"`
	Env        map[string]string `json:"env,omitempty"`
	Ports      []PortBinding     `json:"ports,omitempty"`
	CPUPercent int               `json:"cpu_percent"`
	RAMMB      int               `json:"ram_mb"`
	// PidsLimit is the strict cap on processes/threads inside the
	// container (Altare Part B); 0 = leave the engine default.
	PidsLimit int64 `json:"pids_limit,omitempty"`
}

// LimitsRequest asks the agent to force a container's caps to these
// values (compliance corrections + live resize).
type LimitsRequest struct {
	CPUPercent int   `json:"cpu_percent"`
	RAMMB      int   `json:"ram_mb"`
	PidsLimit  int64 `json:"pids_limit,omitempty"`
}

// LimitsResponse reports the caps Docker actually enforces for a
// container, read back from inspect: CPU percent (from NanoCpus),
// RAM MB (from Memory), the MemorySwap ceiling in MB (-1 when the
// engine reports it unset) and the PidsLimit (0 = unset/unlimited).
type LimitsResponse struct {
	CPUPercent   int   `json:"cpu_percent"`
	RAMMB        int   `json:"ram_mb"`
	MemorySwapMB int64 `json:"memory_swap_mb"`
	PidsLimit    int64 `json:"pids_limit"`
}

// CreateResponse returns the provider id ("agent:<container id>").
type CreateResponse struct {
	ProviderID string `json:"provider_id"`
}

// LogsResponse is a plain-text log tail.
type LogsResponse struct {
	Logs string `json:"logs"`
}

// BackupCreateRequest asks the agent to archive a workload's data
// directory (Phase 5). Name is the user-chosen backup name.
type BackupCreateRequest struct {
	Name string `json:"name"`
}

// BackupResponse returns the archive handle + size. ArchiveRef is a
// plain file name inside the agent's backup store for that workload.
type BackupResponse struct {
	ArchiveRef string `json:"archive_ref"`
	SizeBytes  int64  `json:"size_bytes"`
}

// BackupRestoreRequest rolls the workload's data directory back to
// the named archive.
type BackupRestoreRequest struct {
	ArchiveRef string `json:"archive_ref"`
}

// ErrorResponse is the agent's error shape; Message is surfaced to the
// panel caller so node-side failures (e.g. an image pull failure)
// propagate instead of being swallowed.
type ErrorResponse struct {
	Error string `json:"error"`
}

// SecretHeader is the header that carries the per-node secret.
const SecretHeader = "X-Node-Secret"
