package scp

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

// NodeOnlineWindow: a node is "online" if it heartbeated within this window.
const NodeOnlineWindow = 90 * time.Second

// ---------- node registry & telemetry (Phase 2) ----------
// Nodes are registered by an admin. Registration returns a per-node
// heartbeat secret exactly once; only its SHA-256 hash is stored. A node
// agent (or, in dev, a script) posts heartbeats with that secret to
// report live usage; status is derived from heartbeat age, never stored,
// so a dead node goes "offline" on its own.

// RegisterNode creates a node record and returns it plus the plaintext
// heartbeat secret (shown once, never stored or returned again).
func (s *Service) RegisterNode(actorID, name, driver, endpoint, pveNode, apiToken string, capCPU, capRAMMB, capDiskMB int) (*Node, string, error) {
	if len(name) < 2 || len(name) > 64 {
		return nil, "", fmt.Errorf("%w: node name must be 2-64 chars", ErrValidation)
	}
	if driver == "" {
		driver = "mock"
	}
	if driver != "mock" && driver != "proxmox" && driver != "agent" {
		return nil, "", fmt.Errorf("%w: node driver must be mock|proxmox|agent", ErrValidation)
	}
	if driver == "proxmox" {
		if strings.TrimSpace(endpoint) == "" || strings.TrimSpace(pveNode) == "" {
			return nil, "", fmt.Errorf("%w: proxmox nodes require endpoint and pve_node", ErrValidation)
		}
	}
	if driver == "agent" {
		// Phase 3: an agent node is reached by the panel at its endpoint
		// and authenticated with the agent secret, supplied by the admin
		// in apiToken. The same secret authenticates the agent's
		// heartbeats, so its hash doubles as the heartbeat secret hash
		// (the plaintext is stored in api_token, exactly like Proxmox
		// API tokens in Phase 2 — a secrets vault is future work).
		if strings.TrimSpace(endpoint) == "" {
			return nil, "", fmt.Errorf("%w: agent nodes require endpoint", ErrValidation)
		}
		if len(apiToken) < 16 {
			return nil, "", fmt.Errorf("%w: agent nodes require an agent secret (api_token) of at least 16 chars", ErrValidation)
		}
	}
	if capCPU < 0 || capRAMMB < 0 || capDiskMB < 0 {
		return nil, "", fmt.Errorf("%w: capacity must be >= 0", ErrValidation)
	}
	secret := newID() + newID()
	if driver == "agent" {
		// One secret both ways (see above): the agent presents it on
		// heartbeats and the panel presents it on lifecycle calls.
		secret = apiToken
	}
	sum := sha256.Sum256([]byte(secret))
	n := &Node{
		ID: newID(), Name: name, Driver: driver, Endpoint: endpoint, PVENode: pveNode,
		CapacityCPU: capCPU, CapacityRAMMB: capRAMMB, CapacityDiskMB: capDiskMB,
		Status: "offline", CreatedAt: s.clock.Now(), apiToken: apiToken,
	}
	_, err := s.store.exec(
		`INSERT INTO nodes(id, name, driver, endpoint, pve_node, api_token, secret_hash,
			capacity_cpu, capacity_ram_mb, capacity_disk_mb, created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		n.ID, n.Name, n.Driver, n.Endpoint, n.PVENode, apiToken, hex.EncodeToString(sum[:]),
		n.CapacityCPU, n.CapacityRAMMB, n.CapacityDiskMB, fmtT(n.CreatedAt))
	if err != nil {
		if isUniqueViolation(err) {
			return nil, "", fmt.Errorf("%w: node name taken", ErrValidation)
		}
		return nil, "", err
	}
	s.audit("system", actorID, "node.register", fmt.Sprintf("%s driver=%s endpoint=%s", name, driver, endpoint))
	return n, secret, nil
}

func scanNode(r scanner) (*Node, error) {
	var n Node
	var ca, hb string
	if err := r.Scan(&n.ID, &n.Name, &n.Driver, &n.Endpoint, &n.PVENode, &n.apiToken, &n.secretHash,
		&n.CapacityCPU, &n.CapacityRAMMB, &n.CapacityDiskMB,
		&n.UsedCPU, &n.UsedRAMMB, &n.UsedDiskMB, &n.RunningCount, &n.Location, &hb, &ca); err != nil {
		return nil, err
	}
	n.CreatedAt = parseT(ca)
	if hb != "" {
		t := parseT(hb)
		n.LastHeartbeatAt = &t
	}
	return &n, nil
}

const nodeCols = `id, name, driver, endpoint, pve_node, api_token, secret_hash,
	capacity_cpu, capacity_ram_mb, capacity_disk_mb,
	used_cpu, used_ram_mb, used_disk_mb, running_count, location, last_heartbeat_at, created_at`

func (s *Service) nodeByID(id string) (*Node, error) {
	n, err := scanNode(s.store.queryRow(`SELECT `+nodeCols+` FROM nodes WHERE id=?`, id))
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	s.deriveNodeStatus(n)
	return n, nil
}

func (s *Service) deriveNodeStatus(n *Node) {
	n.Status = "offline"
	if n.LastHeartbeatAt != nil && s.clock.Now().Sub(*n.LastHeartbeatAt) <= NodeOnlineWindow {
		n.Status = "online"
	}
}

// ListNodes returns every registered node with derived status and the
// heartbeat-reported usage read model.
func (s *Service) ListNodes() ([]Node, error) {
	rows, err := s.store.query(`SELECT ` + nodeCols + ` FROM nodes ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Node
	for rows.Next() {
		n, err := scanNode(rows)
		if err != nil {
			return nil, err
		}
		s.deriveNodeStatus(n)
		out = append(out, *n)
	}
	return out, rows.Err()
}

// NodeHeartbeat records a usage report from a node agent. The caller must
// present the node's heartbeat secret; a wrong secret is ErrUnauthorized
// and changes nothing.
func (s *Service) NodeHeartbeat(nodeID, secret string, usedCPU, usedRAMMB, usedDiskMB, running int) (*Node, error) {
	n, err := s.nodeByID(nodeID)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256([]byte(secret))
	if secret == "" || hex.EncodeToString(sum[:]) != n.secretHash {
		return nil, ErrUnauthorized
	}
	if usedCPU < 0 || usedRAMMB < 0 || usedDiskMB < 0 || running < 0 {
		return nil, fmt.Errorf("%w: usage values must be >= 0", ErrValidation)
	}
	now := s.clock.Now()
	if _, err := s.store.exec(
		`UPDATE nodes SET used_cpu=?, used_ram_mb=?, used_disk_mb=?, running_count=?, last_heartbeat_at=? WHERE id=?`,
		usedCPU, usedRAMMB, usedDiskMB, running, fmtT(now), nodeID); err != nil {
		return nil, err
	}
	return s.nodeByID(nodeID)
}

// pickProxmoxNode chooses the online Proxmox node with the most free RAM
// (capacity minus heartbeat-reported usage). Returns nil when no Proxmox
// node is online.
func (s *Service) pickProxmoxNode() *Node { return s.pickNodeByDriver("proxmox") }

// pickAgentNode is pickProxmoxNode for Docker agent nodes (Phase 3).
func (s *Service) pickAgentNode() *Node { return s.pickNodeByDriver("agent") }

func (s *Service) pickNodeByDriver(driver string) *Node {
	nodes, err := s.ListNodes()
	if err != nil {
		return nil
	}
	var best *Node
	bestFree := -1
	for i := range nodes {
		n := &nodes[i]
		if n.Driver != driver || n.Status != "online" {
			continue
		}
		free := n.CapacityRAMMB - n.UsedRAMMB
		if free > bestFree {
			best, bestFree = n, free
		}
	}
	return best
}
