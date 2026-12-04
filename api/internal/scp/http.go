package scp

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

type Server struct {
	svc *Service
	mux *http.ServeMux
}

func NewServer(svc *Service) *Server {
	s := &Server{svc: svc, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.mux.ServeHTTP(w, r) }

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]string{"status": "ok"})
	})
	s.mux.HandleFunc("POST /api/auth/register", s.handleRegister)
	s.mux.HandleFunc("POST /api/auth/login", s.handleLogin)
	s.mux.HandleFunc("POST /api/auth/logout", s.auth(s.handleLogout))
	s.mux.HandleFunc("GET /api/accounts/me", s.auth(s.handleMe))
	s.mux.HandleFunc("POST /api/accounts/me/discord/link", s.auth(s.handleDiscordLink))
	s.mux.HandleFunc("POST /api/accounts/me/discord/unlink", s.auth(s.handleDiscordUnlink))
	s.mux.HandleFunc("GET /api/pool", s.auth(s.handlePool))
	s.mux.HandleFunc("GET /api/workloads", s.auth(s.handleWorkloadList))
	s.mux.HandleFunc("POST /api/workloads", s.auth(s.handleWorkloadCreate))
	s.mux.HandleFunc("GET /api/workloads/{id}", s.auth(s.handleWorkloadGet))
	s.mux.HandleFunc("GET /api/templates", s.auth(s.handleTemplates))
	s.mux.HandleFunc("GET /api/vm-templates", s.auth(s.handleVMTemplates))
	s.mux.HandleFunc("GET /api/workloads/{id}/logs", s.auth(s.handleWorkloadLogs))
	s.mux.HandleFunc("POST /api/workloads/{id}/start", s.auth(s.handleWorkloadStart))
	s.mux.HandleFunc("POST /api/workloads/{id}/stop", s.auth(s.handleWorkloadStop))
	s.mux.HandleFunc("DELETE /api/workloads/{id}", s.auth(s.handleWorkloadDelete))
	s.mux.HandleFunc("GET /api/wallet", s.auth(s.handleWallet))
	s.mux.HandleFunc("POST /api/wallet/spend", s.auth(s.handleSpend))
	s.mux.HandleFunc("GET /api/standing", s.auth(s.handleStanding))
	s.mux.HandleFunc("GET /api/audit", s.auth(s.handleAudit))
	s.mux.HandleFunc("POST /api/admin/ledger/grant", s.admin(s.handleAdminGrant))
	s.mux.HandleFunc("POST /api/admin/accounts/{id}/flag", s.admin(s.handleAdminFlag))
	// Phase 2: node registry & telemetry.
	s.mux.HandleFunc("POST /api/admin/nodes", s.admin(s.handleAdminRegisterNode))
	s.mux.HandleFunc("GET /api/admin/nodes", s.admin(s.handleAdminListNodes))
	s.mux.HandleFunc("POST /api/nodes/{id}/heartbeat", s.handleNodeHeartbeat)
	// Phase 5: queue, limbo activity, backups, Runtime clock.
	s.mux.HandleFunc("GET /api/queue", s.auth(s.handleQueue))
	s.mux.HandleFunc("POST /api/workloads/{id}/activity", s.auth(s.handleWorkloadActivity))
	s.mux.HandleFunc("GET /api/workloads/{id}/backups", s.auth(s.handleBackupList))
	s.mux.HandleFunc("POST /api/workloads/{id}/backups", s.auth(s.handleBackupCreate))
	s.mux.HandleFunc("POST /api/workloads/{id}/backups/{backupID}/restore", s.auth(s.handleBackupRestore))
	s.mux.HandleFunc("DELETE /api/workloads/{id}/backups/{backupID}", s.auth(s.handleBackupDelete))
	s.mux.HandleFunc("GET /api/runtime", s.auth(s.handleRuntime))
	s.mux.HandleFunc("POST /api/runtime/topup", s.auth(s.handleRuntimeTopup))
	s.mux.HandleFunc("POST /api/admin/accounts/{id}/tier", s.admin(s.handleAdminSetTier))
}

type handlerFunc func(w http.ResponseWriter, r *http.Request, a *Account)

func (s *Server) auth(next handlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		a, err := s.svc.Authenticate(tok)
		if err != nil {
			writeErr(w, ErrUnauthorized)
			return
		}
		next(w, r, a)
	}
}

func (s *Server) admin(next handlerFunc) http.HandlerFunc {
	return s.auth(func(w http.ResponseWriter, r *http.Request, a *Account) {
		if a.Role != "admin" {
			writeErr(w, ErrForbidden)
			return
		}
		next(w, r, a)
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	code := 500
	switch {
	case errors.Is(err, ErrValidation):
		code = 400
	case errors.Is(err, ErrUnauthorized), errors.Is(err, ErrInvalidCredentials):
		code = 401
	case errors.Is(err, ErrForbidden), errors.Is(err, ErrSuspended):
		code = 403
	case errors.Is(err, ErrNotFound):
		code = 404
	case errors.Is(err, ErrOverAllocation), errors.Is(err, ErrInsufficientFunds), errors.Is(err, ErrDuplicateUsername), errors.Is(err, ErrRuntimeExhausted):
		code = 409
	}
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if err := dec.Decode(v); err != nil {
		writeErr(w, ErrValidation)
		return false
	}
	return true
}

type authBody struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	var b authBody
	if !decode(w, r, &b) {
		return
	}
	a, err := s.svc.CreateAccount(b.Username, b.Password, "user")
	if err != nil {
		writeErr(w, err)
		return
	}
	tok, _, err := s.svc.Login(b.Username, b.Password)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 201, map[string]any{"token": tok, "account": a})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var b authBody
	if !decode(w, r, &b) {
		return
	}
	tok, a, err := s.svc.Login(b.Username, b.Password)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"token": tok, "account": a})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request, a *Account) {
	tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	s.svc.Logout(tok)
	writeJSON(w, 200, map[string]string{"status": "logged out"})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request, a *Account) {
	writeJSON(w, 200, a)
}

func (s *Server) handleDiscordLink(w http.ResponseWriter, r *http.Request, a *Account) {
	var b struct {
		DiscordUsername string `json:"discord_username"`
	}
	if !decode(w, r, &b) {
		return
	}
	acc, err := s.svc.LinkDiscord(a.ID, b.DiscordUsername)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, acc)
}

func (s *Server) handleDiscordUnlink(w http.ResponseWriter, r *http.Request, a *Account) {
	acc, err := s.svc.UnlinkDiscord(a.ID)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, acc)
}

func (s *Server) handlePool(w http.ResponseWriter, r *http.Request, a *Account) {
	p, err := s.svc.PoolFor(a)
	if err != nil {
		writeErr(w, err)
		return
	}
	sus, _ := s.svc.ActiveSuspension(a.ID)
	// Phase 5: the Runtime clock rides along so the sidebar meter
	// costs no extra request.
	rt, _ := s.svc.RuntimeStatus(a.ID)
	writeJSON(w, 200, map[string]any{"pool": p, "suspension": sus, "runtime": rt})
}

type workloadBody struct {
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	CPUPercent int    `json:"cpu_percent"`
	RAMMB      int    `json:"ram_mb"`
	DiskMB     int    `json:"disk_mb"`
	// Driver is optional: "" = auto, "mock", "proxmox" (containers
	// and VMs; requires an online Proxmox node), or "agent" (game/app
	// only; requires an online Docker agent node). Phase 2/3/4.
	Driver string `json:"driver,omitempty"`
	// TemplateID: game/app template for kind "game" (Phase 3), VM
	// template for kind "vm" (Phase 4). Sizes left at 0 take the
	// template defaults.
	TemplateID string            `json:"template_id,omitempty"`
	Env        map[string]string `json:"env,omitempty"`
	// Phase 4: cloud-init identity for VMs. CIPassword is write-only.
	CIUser     string `json:"ci_user,omitempty"`
	CIPassword string `json:"ci_password,omitempty"`
	SSHKeys    string `json:"ssh_keys,omitempty"`
}

func (s *Server) handleWorkloadCreate(w http.ResponseWriter, r *http.Request, a *Account) {
	var b workloadBody
	if !decode(w, r, &b) {
		return
	}
	wl, err := s.svc.CreateWorkloadOpts(a, CreateOpts{
		Name: b.Name, Kind: b.Kind, CPUPercent: b.CPUPercent, RAMMB: b.RAMMB, DiskMB: b.DiskMB,
		DriverPref: b.Driver, TemplateID: b.TemplateID, Env: b.Env,
		CIUser: b.CIUser, CIPassword: b.CIPassword, SSHKeys: b.SSHKeys,
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 201, wl)
}

// handleTemplates serves the game/app template catalogue (Phase 3).
func (s *Server) handleTemplates(w http.ResponseWriter, r *http.Request, a *Account) {
	writeJSON(w, 200, map[string]any{"templates": Templates()})
}

// handleVMTemplates serves the VM (KVM) template catalogue (Phase 4).
func (s *Server) handleVMTemplates(w http.ResponseWriter, r *http.Request, a *Account) {
	writeJSON(w, 200, map[string]any{"vm_templates": VMTemplates()})
}

// handleWorkloadLogs returns a plain-text log tail for agent/mock
// workloads (?tail=N, default 100).
func (s *Server) handleWorkloadLogs(w http.ResponseWriter, r *http.Request, a *Account) {
	tail := 100
	if v := r.URL.Query().Get("tail"); v != "" {
		if n, err := parsePositiveInt(v); err == nil {
			tail = n
		}
	}
	logs, err := s.svc.WorkloadLogs(a, r.PathValue("id"), tail)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"logs": logs})
}

func parsePositiveInt(v string) (int, error) {
	n := 0
	for _, ch := range v {
		if ch < '0' || ch > '9' {
			return 0, ErrValidation
		}
		n = n*10 + int(ch-'0')
		if n > 100000 {
			return 0, ErrValidation
		}
	}
	if n <= 0 {
		return 0, ErrValidation
	}
	return n, nil
}

func (s *Server) handleWorkloadList(w http.ResponseWriter, r *http.Request, a *Account) {
	list, err := s.svc.ListWorkloads(a.ID)
	if err != nil {
		writeErr(w, err)
		return
	}
	if list == nil {
		list = []Workload{}
	}
	writeJSON(w, 200, map[string]any{"workloads": list})
}

func (s *Server) handleWorkloadGet(w http.ResponseWriter, r *http.Request, a *Account) {
	wl, err := s.svc.GetWorkload(a.ID, r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, wl)
}

func (s *Server) handleWorkloadStart(w http.ResponseWriter, r *http.Request, a *Account) {
	wl, err := s.svc.StartWorkload(a, r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, wl)
}

func (s *Server) handleWorkloadStop(w http.ResponseWriter, r *http.Request, a *Account) {
	wl, err := s.svc.StopWorkload(a, r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, wl)
}

func (s *Server) handleWorkloadDelete(w http.ResponseWriter, r *http.Request, a *Account) {
	if err := s.svc.DeleteWorkload(a, r.PathValue("id")); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"status": "deleted"})
}

func (s *Server) handleWallet(w http.ResponseWriter, r *http.Request, a *Account) {
	bals, err := s.svc.Balances(a.ID)
	if err != nil {
		writeErr(w, err)
		return
	}
	entries, err := s.svc.LedgerEntries(a.ID, 50)
	if err != nil {
		writeErr(w, err)
		return
	}
	if entries == nil {
		entries = []LedgerEntry{}
	}
	writeJSON(w, 200, map[string]any{"balances": bals, "entries": entries})
}

func (s *Server) handleSpend(w http.ResponseWriter, r *http.Request, a *Account) {
	var b struct {
		Currency       string `json:"currency"`
		Amount         int64  `json:"amount"` // positive amount to spend
		Reason         string `json:"reason"`
		IdempotencyKey string `json:"idempotency_key"`
	}
	if !decode(w, r, &b) {
		return
	}
	if b.Amount <= 0 {
		writeErr(w, ErrValidation)
		return
	}
	if err := s.svc.requireNotSuspended(a.ID); err != nil {
		writeErr(w, err)
		return
	}
	e, replay, err := s.svc.LedgerPost(a.ID, a.ID, b.Currency, -b.Amount, b.Reason, b.IdempotencyKey)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"entry": e, "idempotent_replay": replay})
}

func (s *Server) handleStanding(w http.ResponseWriter, r *http.Request, a *Account) {
	entries, err := s.svc.StandingFor(a.ID, 50)
	if err != nil {
		writeErr(w, err)
		return
	}
	if entries == nil {
		entries = []StandingEntry{}
	}
	sus, _ := s.svc.ActiveSuspension(a.ID)
	writeJSON(w, 200, map[string]any{"standing": entries, "active_suspension": sus})
}

func (s *Server) handleAudit(w http.ResponseWriter, r *http.Request, a *Account) {
	entries, err := s.svc.AuditFor(a.ID, 100)
	if err != nil {
		writeErr(w, err)
		return
	}
	if entries == nil {
		entries = []AuditEntry{}
	}
	writeJSON(w, 200, map[string]any{"audit": entries})
}

func (s *Server) handleAdminGrant(w http.ResponseWriter, r *http.Request, a *Account) {
	var b struct {
		Username       string `json:"username"`
		Currency       string `json:"currency"`
		Amount         int64  `json:"amount"`
		Reason         string `json:"reason"`
		IdempotencyKey string `json:"idempotency_key"`
	}
	if !decode(w, r, &b) {
		return
	}
	target, err := s.svc.accountByUsername(b.Username)
	if err != nil {
		writeErr(w, err)
		return
	}
	e, replay, err := s.svc.LedgerPost(target.ID, a.ID, b.Currency, b.Amount, b.Reason, b.IdempotencyKey)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"entry": e, "idempotent_replay": replay})
}

func (s *Server) handleAdminRegisterNode(w http.ResponseWriter, r *http.Request, a *Account) {
	var b struct {
		Name         string `json:"name"`
		Driver       string `json:"driver"`
		Endpoint     string `json:"endpoint"`
		PVENode      string `json:"pve_node"`
		APIToken     string `json:"api_token"`
		CapacityCPU  int    `json:"capacity_cpu_percent"`
		CapacityRAM  int    `json:"capacity_ram_mb"`
		CapacityDisk int    `json:"capacity_disk_mb"`
	}
	if !decode(w, r, &b) {
		return
	}
	n, secret, err := s.svc.RegisterNode(a.ID, b.Name, b.Driver, b.Endpoint, b.PVENode, b.APIToken, b.CapacityCPU, b.CapacityRAM, b.CapacityDisk)
	if err != nil {
		writeErr(w, err)
		return
	}
	// The heartbeat secret is returned exactly once, here.
	writeJSON(w, 201, map[string]any{"node": n, "heartbeat_secret": secret})
}

func (s *Server) handleAdminListNodes(w http.ResponseWriter, r *http.Request, a *Account) {
	nodes, err := s.svc.ListNodes()
	if err != nil {
		writeErr(w, err)
		return
	}
	if nodes == nil {
		nodes = []Node{}
	}
	writeJSON(w, 200, map[string]any{"nodes": nodes})
}

// handleNodeHeartbeat is authenticated by the per-node heartbeat secret
// (X-Node-Secret header), not by a user session: node agents have no
// user account.
func (s *Server) handleNodeHeartbeat(w http.ResponseWriter, r *http.Request) {
	var b struct {
		UsedCPU     int `json:"used_cpu_percent"`
		UsedRAMMB   int `json:"used_ram_mb"`
		UsedDiskMB  int `json:"used_disk_mb"`
		RunningWork int `json:"running_count"`
	}
	if !decode(w, r, &b) {
		return
	}
	n, err := s.svc.NodeHeartbeat(r.PathValue("id"), r.Header.Get("X-Node-Secret"), b.UsedCPU, b.UsedRAMMB, b.UsedDiskMB, b.RunningWork)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, n)
}

// ---------- Phase 5 handlers: queue / activity / backups / runtime ----------

func (s *Server) handleQueue(w http.ResponseWriter, r *http.Request, a *Account) {
	q, err := s.svc.QueueFor(a.ID)
	if err != nil {
		writeErr(w, err)
		return
	}
	if q == nil {
		q = []Workload{}
	}
	writeJSON(w, 200, map[string]any{"queue": q})
}

func (s *Server) handleWorkloadActivity(w http.ResponseWriter, r *http.Request, a *Account) {
	wl, err := s.svc.TouchActivity(a, r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, wl)
}

func (s *Server) handleBackupList(w http.ResponseWriter, r *http.Request, a *Account) {
	bks, slots, err := s.svc.ListBackups(a, r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"backups": bks, "slots": slots})
}

func (s *Server) handleBackupCreate(w http.ResponseWriter, r *http.Request, a *Account) {
	var b struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &b) {
		return
	}
	bk, err := s.svc.CreateBackup(a, r.PathValue("id"), b.Name)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 201, bk)
}

func (s *Server) handleBackupRestore(w http.ResponseWriter, r *http.Request, a *Account) {
	bk, err := s.svc.RestoreBackup(a, r.PathValue("id"), r.PathValue("backupID"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, bk)
}

func (s *Server) handleBackupDelete(w http.ResponseWriter, r *http.Request, a *Account) {
	if err := s.svc.DeleteBackup(a, r.PathValue("id"), r.PathValue("backupID")); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"status": "deleted"})
}

func (s *Server) handleRuntime(w http.ResponseWriter, r *http.Request, a *Account) {
	st, err := s.svc.RuntimeStatus(a.ID)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, st)
}

func (s *Server) handleRuntimeTopup(w http.ResponseWriter, r *http.Request, a *Account) {
	var b struct {
		Tokens         int64  `json:"tokens"`
		IdempotencyKey string `json:"idempotency_key"`
	}
	if !decode(w, r, &b) {
		return
	}
	if err := s.svc.requireNotSuspended(a.ID); err != nil {
		writeErr(w, err)
		return
	}
	st, replay, err := s.svc.TopUpRuntime(a, b.Tokens, b.IdempotencyKey)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"runtime": st, "idempotent_replay": replay})
}

func (s *Server) handleAdminSetTier(w http.ResponseWriter, r *http.Request, a *Account) {
	var b struct {
		Tier string `json:"tier"`
	}
	if !decode(w, r, &b) {
		return
	}
	target, err := s.svc.SetAccountTier(a.ID, r.PathValue("id"), b.Tier)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, target)
}

func (s *Server) handleAdminFlag(w http.ResponseWriter, r *http.Request, a *Account) {
	var b struct {
		Reason string `json:"reason"`
	}
	if !decode(w, r, &b) {
		return
	}
	if b.Reason == "" {
		b.Reason = "suspicious activity (admin flag)"
	}
	target, err := s.svc.AccountByID(r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	sus, err := s.svc.FlagSuspicious(a.ID, target.ID, b.Reason)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, sus)
}
