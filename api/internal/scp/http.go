package scp

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type Server struct {
	svc *Service
	mux *http.ServeMux
	// Phase 8: in-memory rate limiting (see ratelimit.go). Fields are
	// read at request time so tests can tighten them after NewServer.
	rl             *rateLimiter
	AuthRateLimit  int // register+login attempts per minute per IP
	ClaimRateLimit int // claim calls per minute per account / IP
}

func NewServer(svc *Service) *Server {
	s := &Server{svc: svc, mux: http.NewServeMux(), rl: newRateLimiter(),
		AuthRateLimit: defaultAuthRateLimit, ClaimRateLimit: defaultClaimRateLimit}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.mux.ServeHTTP(w, r) }

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]string{"status": "ok"})
	})
	s.mux.HandleFunc("POST /api/auth/register", s.limitByIP("auth", func() int { return s.AuthRateLimit }, s.handleRegister))
	s.mux.HandleFunc("POST /api/auth/login", s.limitByIP("auth", func() int { return s.AuthRateLimit }, s.handleLogin))
	s.mux.HandleFunc("POST /api/auth/logout", s.auth(s.handleLogout))
	s.mux.HandleFunc("GET /api/accounts/me", s.auth(s.handleMe))
	s.mux.HandleFunc("POST /api/accounts/me/discord/link", s.auth(s.handleDiscordLink))
	s.mux.HandleFunc("POST /api/accounts/me/discord/unlink", s.auth(s.handleDiscordUnlink))
	s.mux.HandleFunc("GET /api/pool", s.auth(s.handlePool))
	s.mux.HandleFunc("GET /api/workloads", s.auth(s.handleWorkloadList))
	s.mux.HandleFunc("POST /api/workloads", s.auth(s.handleWorkloadCreate))
	s.mux.HandleFunc("GET /api/workloads/{id}", s.auth(s.handleWorkloadGet))
	s.mux.HandleFunc("GET /api/workloads/{id}/limits", s.auth(s.handleWorkloadLimits))
	s.mux.HandleFunc("GET /api/platform", s.auth(s.handlePlatform))
	s.mux.HandleFunc("GET /api/templates", s.auth(s.handleTemplates))
	s.mux.HandleFunc("GET /api/vm-templates", s.auth(s.handleVMTemplates))
	s.mux.HandleFunc("GET /api/os-templates", s.auth(s.handleOSTemplates))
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
	// Phase 6: memberships, Resource Store, claim centre, banners,
	// provider callbacks (signed, no session), enforcement ladder.
	s.mux.HandleFunc("GET /api/membership", s.auth(s.handleMembership))
	s.mux.HandleFunc("POST /api/membership/buy", s.auth(s.handleMembershipBuy))
	s.mux.HandleFunc("POST /api/membership/auto-renew", s.auth(s.handleMembershipAutoRenew))
	s.mux.HandleFunc("POST /api/membership/checkout", s.auth(s.handleMembershipCheckout))
	s.mux.HandleFunc("POST /api/providers/fake-pay/callback", s.handleFakePayCallback)
	s.mux.HandleFunc("GET /api/store", s.auth(s.handleStore))
	s.mux.HandleFunc("POST /api/store/buy", s.auth(s.handleStoreBuy))
	s.mux.HandleFunc("GET /api/claims", s.auth(s.handleClaims))
	s.mux.HandleFunc("POST /api/claims/daily", s.auth(s.limitByAccount("claim", func() int { return s.ClaimRateLimit }, s.handleClaimDaily)))
	s.mux.HandleFunc("POST /api/claims/link/start", s.auth(s.limitByAccount("claim", func() int { return s.ClaimRateLimit }, s.handleLinkStart)))
	s.mux.HandleFunc("POST /api/claims/link/complete", s.limitByIP("claim", func() int { return s.ClaimRateLimit }, s.handleLinkComplete))
	s.mux.HandleFunc("POST /api/claims/invite", s.auth(s.limitByAccount("claim", func() int { return s.ClaimRateLimit }, s.handleInviteCreate)))
	s.mux.HandleFunc("POST /api/providers/discord/boost", s.handleBoostRegister)
	s.mux.HandleFunc("POST /api/providers/discord/boost-ended", s.handleBoostEnded)
	s.mux.HandleFunc("GET /api/banners", s.auth(s.handleBanners))
	s.mux.HandleFunc("POST /api/admin/accounts/{id}/offence", s.admin(s.handleAdminOffence))
	s.mux.HandleFunc("POST /api/admin/accounts/{id}/review", s.admin(s.handleAdminReview))
	// Phase 7: money — Funds top-up (+ signed provider webhook),
	// paid dedicated workloads (paid flag on create, cancel route),
	// paid VPS snapshots, admin refunds.
	s.mux.HandleFunc("GET /api/money", s.auth(s.handleMoneyConfig))
	s.mux.HandleFunc("GET /api/payments", s.auth(s.handlePayments))
	s.mux.HandleFunc("POST /api/wallet/topup", s.auth(s.handleFundsTopup))
	s.mux.HandleFunc("POST /api/providers/fake-pay/webhook", s.handleFundsTopupWebhook)
	s.mux.HandleFunc("POST /api/admin/payments/{ref}/refund", s.admin(s.handleAdminRefund))
	s.mux.HandleFunc("POST /api/workloads/{id}/cancel", s.auth(s.handleWorkloadCancel))
	s.mux.HandleFunc("GET /api/workloads/{id}/snapshots", s.auth(s.handleSnapshotList))
	s.mux.HandleFunc("POST /api/workloads/{id}/snapshots", s.auth(s.handleSnapshotCreate))
	s.mux.HandleFunc("POST /api/workloads/{id}/snapshots/{snapID}/restore", s.auth(s.handleSnapshotRestore))
	s.mux.HandleFunc("DELETE /api/workloads/{id}/snapshots/{snapID}", s.auth(s.handleSnapshotDelete))
	// Phase 8: support tickets (incl. suspension appeals from the
	// Standing page), the admin console (overview, cross-account
	// audit viewer, suspension restore), and the public status page.
	s.mux.HandleFunc("GET /api/status", s.handleStatus)
	s.mux.HandleFunc("POST /api/tickets", s.auth(s.handleTicketCreate))
	s.mux.HandleFunc("GET /api/tickets", s.auth(s.handleTicketList))
	s.mux.HandleFunc("GET /api/tickets/unread", s.auth(s.handleTicketUnread))
	s.mux.HandleFunc("GET /api/tickets/{id}", s.auth(s.handleTicketGet))
	s.mux.HandleFunc("POST /api/tickets/{id}/reply", s.auth(s.handleTicketReply))
	s.mux.HandleFunc("POST /api/tickets/{id}/status", s.auth(s.handleTicketStatus))
	s.mux.HandleFunc("GET /api/admin/tickets", s.staffTickets(s.handleAdminTicketList))
	s.mux.HandleFunc("GET /api/admin/overview", s.admin(s.handleAdminOverview))
	s.mux.HandleFunc("GET /api/admin/audit", s.admin(s.handleAdminAudit))
	s.mux.HandleFunc("POST /api/admin/accounts/{id}/lift", s.admin(s.handleAdminLift))
	s.hardenRoutes()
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
	return s.capAdmin(CapAdminPanel, next)
}

// capAdmin gates a route on one capability of the account's role
// (hardening: roles are entries, capabilities are the enforcement).
func (s *Server) capAdmin(cap string, next handlerFunc) http.HandlerFunc {
	return s.auth(func(w http.ResponseWriter, r *http.Request, a *Account) {
		if !s.svc.HasCap(a, cap) {
			writeErr(w, ErrForbidden)
			return
		}
		next(w, r, a)
	})
}

// staffTickets gates the staff ticket queue on the moderation
// capability (admins and moderators), not the full admin panel.
func (s *Server) staffTickets(next handlerFunc) http.HandlerFunc {
	return s.auth(func(w http.ResponseWriter, r *http.Request, a *Account) {
		if !s.svc.HasCap(a, CapTicketsModerate) {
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
	case errors.Is(err, ErrOverAllocation), errors.Is(err, ErrInsufficientFunds), errors.Is(err, ErrDuplicateUsername), errors.Is(err, ErrRuntimeExhausted), errors.Is(err, ErrAlreadyClaimed), errors.Is(err, ErrClaimCap), errors.Is(err, ErrStoreCap), errors.Is(err, ErrRefundBlocked):
		code = 409
	case errors.Is(err, ErrClaimToken):
		code = 400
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
	s.svc.SetAccountSignal(a.ID, clientIP(r), fingerprintOf(r), true)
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
	s.svc.SetAccountSignal(a.ID, clientIP(r), fingerprintOf(r), false)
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
	// Phase 7: Paid creates a paid dedicated workload billed monthly
	// from Funds (Plan v2 §12 rail 3) instead of the free pool.
	Paid bool `json:"paid,omitempty"`
	// NodeID pins placement to one registered node (Altare wizard);
	// re-validated server-side in CreateWorkloadOpts. Any price-like
	// fields a client adds are ignored by the decoder: price, pool
	// impact and eligibility are ALWAYS recomputed server-side.
	NodeID string `json:"node_id,omitempty"`
}

func (s *Server) handleWorkloadCreate(w http.ResponseWriter, r *http.Request, a *Account) {
	var b workloadBody
	if !decode(w, r, &b) {
		return
	}
	// Altare Part B: per-account create rate limit (config-driven,
	// counted from the audit trail of successful creates). A trip
	// is audited once per hour by CreateRateOK itself.
	if !s.svc.CreateRateOK(a) {
		w.Header().Set("Retry-After", "3600")
		writeJSON(w, http.StatusTooManyRequests, map[string]string{
			"error": "create rate limit exceeded — this account has created too many workloads in the last hour; try again later",
		})
		return
	}
	wl, err := s.svc.CreateWorkloadOpts(a, CreateOpts{
		Name: b.Name, Kind: b.Kind, CPUPercent: b.CPUPercent, RAMMB: b.RAMMB, DiskMB: b.DiskMB,
		DriverPref: b.Driver, TemplateID: b.TemplateID, Env: b.Env,
		CIUser: b.CIUser, CIPassword: b.CIPassword, SSHKeys: b.SSHKeys,
		Paid: b.Paid, NodeID: b.NodeID,
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 201, wl)
}

// handleWorkloadLimits serves the reserved-vs-enforced limits view
// for the detail page (Altare Part B).
func (s *Server) handleWorkloadLimits(w http.ResponseWriter, r *http.Request, a *Account) {
	view, err := s.svc.WorkloadLimits(a, r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, view)
}

// handlePlatform serves the wizard/list platform info: public node
// registry (no secrets), strict caps, default region, quota.
func (s *Server) handlePlatform(w http.ResponseWriter, r *http.Request, a *Account) {
	info, err := s.svc.PlatformInfo()
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, info)
}

// handleTemplates serves the game/app template catalogue (Phase 3).
func (s *Server) handleTemplates(w http.ResponseWriter, r *http.Request, a *Account) {
	writeJSON(w, 200, map[string]any{"templates": s.svc.gameTemplates()})
}

// handleVMTemplates serves the VM (KVM) template catalogue (Phase 4).
func (s *Server) handleVMTemplates(w http.ResponseWriter, r *http.Request, a *Account) {
	writeJSON(w, 200, map[string]any{"vm_templates": s.svc.vmTemplates()})
}

// handleOSTemplates serves the sandbox OS catalogue (Design4):
// the operating systems a container can be created from.
func (s *Server) handleOSTemplates(w http.ResponseWriter, r *http.Request, a *Account) {
	writeJSON(w, 200, map[string]any{"os_templates": s.svc.osTemplates()})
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
	if paged(r) {
		win, total, pp := pageOf(r, list)
		writeJSON(w, 200, map[string]any{"workloads": win, "total": total, "page": pp.Page, "page_size": pp.PageSize})
		return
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
	limit := 50
	if paged(r) {
		limit = 10000
	}
	entries, err := s.svc.LedgerEntries(a.ID, limit)
	if err != nil {
		writeErr(w, err)
		return
	}
	if entries == nil {
		entries = []LedgerEntry{}
	}
	if paged(r) {
		win, total, pp := pageOf(r, entries)
		writeJSON(w, 200, map[string]any{"balances": bals, "entries": win, "total": total, "page": pp.Page, "page_size": pp.PageSize})
		return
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
	limit := 100
	if paged(r) {
		limit = 10000
	}
	entries, err := s.svc.AuditFor(a.ID, limit)
	if err != nil {
		writeErr(w, err)
		return
	}
	if entries == nil {
		entries = []AuditEntry{}
	}
	if paged(r) {
		win, total, pp := pageOf(r, entries)
		writeJSON(w, 200, map[string]any{"audit": win, "total": total, "page": pp.Page, "page_size": pp.PageSize})
		return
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
	if paged(r) {
		win, total, pp := pageOf(r, nodes)
		writeJSON(w, 200, map[string]any{"nodes": win, "total": total, "page": pp.Page, "page_size": pp.PageSize})
		return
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

// ---------- Phase 6 handlers: membership / store / claims / enforcement ----------

func (s *Server) handleMembership(w http.ResponseWriter, r *http.Request, a *Account) {
	st, err := s.svc.MembershipStatus(a.ID)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, st)
}

func (s *Server) handleMembershipBuy(w http.ResponseWriter, r *http.Request, a *Account) {
	var b struct {
		Tier           string `json:"tier"`
		AutoRenew      bool   `json:"auto_renew"`
		IdempotencyKey string `json:"idempotency_key"`
	}
	if !decode(w, r, &b) {
		return
	}
	st, replay, err := s.svc.BuyMembership(a, b.Tier, b.AutoRenew, b.IdempotencyKey)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"membership": st, "idempotent_replay": replay})
}

func (s *Server) handleMembershipAutoRenew(w http.ResponseWriter, r *http.Request, a *Account) {
	var b struct {
		Enabled bool `json:"enabled"`
	}
	if !decode(w, r, &b) {
		return
	}
	st, err := s.svc.SetMembershipAutoRenew(a, b.Enabled)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, st)
}

func (s *Server) handleMembershipCheckout(w http.ResponseWriter, r *http.Request, a *Account) {
	var b struct {
		Tier string `json:"tier"`
	}
	if !decode(w, r, &b) {
		return
	}
	ref, amount, err := s.svc.CheckoutMembershipCash(a, b.Tier)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 201, map[string]any{
		"checkout_ref": ref, "amount_eur_cents": amount,
		"provider": s.svc.Payments.Name(),
		"warning":  "FAKE provider — no real payment is taken; the real Stripe integration is a later phase (owner supplies the account).",
	})
}

// handleFakePayCallback is the FAKE payment provider's completion
// callback: HMAC-signed, idempotent, no session (providers have no
// user session). It grants the membership the checkout was for.
func (s *Server) handleFakePayCallback(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Ref       string `json:"ref"`
		Payload   string `json:"payload"`
		Signature string `json:"signature"`
	}
	if !decode(w, r, &b) {
		return
	}
	st, replay, err := s.svc.CompleteMembershipCash(b.Ref, []byte(b.Payload), b.Signature)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"membership": st, "idempotent_replay": replay})
}

func (s *Server) handleStore(w http.ResponseWriter, r *http.Request, a *Account) {
	items, history, err := s.svc.StoreState(a.ID)
	if err != nil {
		writeErr(w, err)
		return
	}
	pool, err := s.svc.PoolFor(a)
	if err != nil {
		writeErr(w, err)
		return
	}
	if paged(r) {
		win, total, pp := pageOf(r, history)
		writeJSON(w, 200, map[string]any{"items": items, "history": win, "pool": pool, "total": total, "page": pp.Page, "page_size": pp.PageSize})
		return
	}
	writeJSON(w, 200, map[string]any{"items": items, "history": history, "pool": pool})
}

func (s *Server) handleStoreBuy(w http.ResponseWriter, r *http.Request, a *Account) {
	var b struct {
		ItemID         string `json:"item_id"`
		IdempotencyKey string `json:"idempotency_key"`
	}
	if !decode(w, r, &b) {
		return
	}
	p, replay, err := s.svc.BuyStoreItem(a, b.ItemID, b.IdempotencyKey)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"purchase": p, "idempotent_replay": replay})
}

func (s *Server) handleClaims(w http.ResponseWriter, r *http.Request, a *Account) {
	st, err := s.svc.ClaimCentre(a.ID)
	if err != nil {
		writeErr(w, err)
		return
	}
	if paged(r) {
		win, total, pp := pageOf(r, st.Claims)
		writeJSON(w, 200, map[string]any{"state": st, "claims": win, "total": total, "page": pp.Page, "page_size": pp.PageSize})
		return
	}
	writeJSON(w, 200, st)
}

func (s *Server) handleClaimDaily(w http.ResponseWriter, r *http.Request, a *Account) {
	res, replay, err := s.svc.ClaimDaily(a)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"daily": res, "idempotent_replay": replay})
}

func (s *Server) handleLinkStart(w http.ResponseWriter, r *http.Request, a *Account) {
	start, err := s.svc.StartLinkClaim(a)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 201, start)
}

// handleLinkComplete is the sponsored-link provider callback: the
// single-use token is the credential (no session). The panel calls
// it with the token in the JSON body or the ?token= query param.
func (s *Server) handleLinkComplete(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	if r.Method == "POST" && r.Body != nil && token == "" {
		var b struct {
			Token string `json:"token"`
		}
		if decode(w, r, &b) {
			token = b.Token
		} else {
			return
		}
	}
	c, err := s.svc.CompleteLinkClaim(token)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"claim": c})
}

func (s *Server) handleInviteCreate(w http.ResponseWriter, r *http.Request, a *Account) {
	var b struct {
		Username string `json:"username"`
	}
	if !decode(w, r, &b) {
		return
	}
	inv, err := s.svc.CreateInvite(a, b.Username)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 201, inv)
}

// handleBoostRegister / handleBoostEnded are the future Discord
// bot's endpoints: HMAC-signed payloads, no user session.
func (s *Server) handleBoostRegister(w http.ResponseWriter, r *http.Request) {
	var b struct {
		BoostEvent
		Signature string `json:"signature"`
	}
	if !decode(w, r, &b) {
		return
	}
	c, replay, err := s.svc.RegisterBoost(b.BoostEvent, b.Signature)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"claim": c, "idempotent_replay": replay})
}

func (s *Server) handleBoostEnded(w http.ResponseWriter, r *http.Request) {
	var b struct {
		BoostEvent
		Signature string `json:"signature"`
	}
	if !decode(w, r, &b) {
		return
	}
	c, reversed, err := s.svc.EndBoost(b.BoostEvent, b.Signature)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"claim": c, "reversed": reversed})
}

func (s *Server) handleBanners(w http.ResponseWriter, r *http.Request, a *Account) {
	slots := s.svc.BannersFor(a)
	if slots == nil {
		slots = []BannerSlot{}
	}
	writeJSON(w, 200, map[string]any{"banners": slots})
}

func (s *Server) handleAdminOffence(w http.ResponseWriter, r *http.Request, a *Account) {
	var b struct {
		Class  string `json:"class"`
		Detail string `json:"detail"`
	}
	if !decode(w, r, &b) {
		return
	}
	if b.Class == "" {
		b.Class = "admin"
	}
	if b.Detail == "" {
		b.Detail = "offence recorded by admin"
	}
	target, err := s.svc.AccountByID(r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	sus, err := s.svc.RecordOffence(a.ID, target.ID, b.Class, b.Detail)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, sus)
}

func (s *Server) handleAdminReview(w http.ResponseWriter, r *http.Request, a *Account) {
	var b struct {
		Action string `json:"action"`
	}
	if !decode(w, r, &b) {
		return
	}
	target, err := s.svc.AccountByID(r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	if err := s.svc.ResolveReview(a.ID, target.ID, b.Action); err != nil {
		writeErr(w, err)
		return
	}
	fresh, err := s.svc.AccountByID(target.ID)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, fresh)
}

// ---------- Phase 7 handlers: money ----------

func (s *Server) handleMoneyConfig(w http.ResponseWriter, r *http.Request, a *Account) {
	writeJSON(w, 200, s.svc.MoneyConfig())
}

func (s *Server) handlePayments(w http.ResponseWriter, r *http.Request, a *Account) {
	payments, err := s.svc.PaymentsFor(a.ID)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"payments": payments})
}

func (s *Server) handleFundsTopup(w http.ResponseWriter, r *http.Request, a *Account) {
	var b struct {
		AmountCents int64 `json:"amount_cents"`
	}
	if !decode(w, r, &b) {
		return
	}
	p, err := s.svc.StartFundsTopup(a, b.AmountCents)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 201, map[string]any{
		"payment": p,
		"warning": "FAKE provider — no real payment is taken; Funds are credited only when the provider's signed webhook confirms. The real Stripe integration waits on the owner's account.",
	})
}

// handleFundsTopupWebhook is the FAKE payment provider's top-up
// webhook: HMAC-signed, idempotent, no session. The payload string
// is the exact bytes that were signed ({"payment_id":...,"status":...}).
func (s *Server) handleFundsTopupWebhook(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Ref       string `json:"ref"`
		Payload   string `json:"payload"`
		Signature string `json:"signature"`
	}
	if !decode(w, r, &b) {
		return
	}
	p, replay, err := s.svc.CompleteFundsTopup(b.Ref, []byte(b.Payload), b.Signature)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"payment": p, "idempotent_replay": replay})
}

// handleAdminRefund reverses a completed top-up (support action).
// A blocked refund (the Funds were already spent) is a 409 whose
// body carries the recorded block reason.
func (s *Server) handleAdminRefund(w http.ResponseWriter, r *http.Request, a *Account) {
	p, err := s.svc.RefundFundsTopup(a.ID, r.PathValue("ref"))
	if err != nil {
		if errors.Is(err, ErrRefundBlocked) && p != nil {
			writeJSON(w, 409, map[string]any{"error": err.Error(), "payment": p})
			return
		}
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"payment": p})
}

func (s *Server) handleWorkloadCancel(w http.ResponseWriter, r *http.Request, a *Account) {
	wl, err := s.svc.CancelPaidWorkload(a, r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, wl)
}

func (s *Server) handleSnapshotList(w http.ResponseWriter, r *http.Request, a *Account) {
	snaps, err := s.svc.ListSnapshots(a, r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"snapshots": snaps, "price_cents_per_month": s.svc.SnapshotPriceCents})
}

func (s *Server) handleSnapshotCreate(w http.ResponseWriter, r *http.Request, a *Account) {
	var b struct {
		Name           string `json:"name"`
		IdempotencyKey string `json:"idempotency_key"`
	}
	if !decode(w, r, &b) {
		return
	}
	sn, replay, err := s.svc.CreateSnapshot(a, r.PathValue("id"), b.Name, b.IdempotencyKey)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 201, map[string]any{"snapshot": sn, "idempotent_replay": replay})
}

func (s *Server) handleSnapshotRestore(w http.ResponseWriter, r *http.Request, a *Account) {
	sn, err := s.svc.RestoreSnapshot(a, r.PathValue("id"), r.PathValue("snapID"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, sn)
}

func (s *Server) handleSnapshotDelete(w http.ResponseWriter, r *http.Request, a *Account) {
	if err := s.svc.DeleteSnapshot(a, r.PathValue("id"), r.PathValue("snapID")); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"status": "deleted"})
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

// ---------- Phase 8 handlers: tickets, admin console, status ----------

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	st, err := s.svc.PublicStatus()
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, st)
}

func (s *Server) handleTicketCreate(w http.ResponseWriter, r *http.Request, a *Account) {
	var b struct {
		Subject         string `json:"subject"`
		Category        string `json:"category"`
		StandingEntryID int64  `json:"standing_entry_id"`
		Body            string `json:"body"`
	}
	if !decode(w, r, &b) {
		return
	}
	t, err := s.svc.CreateTicket(a, b.Subject, b.Category, b.StandingEntryID, b.Body)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 201, t)
}

func (s *Server) handleTicketList(w http.ResponseWriter, r *http.Request, a *Account) {
	tickets, err := s.svc.ListTicketsFor(a)
	if err != nil {
		writeErr(w, err)
		return
	}
	if tickets == nil {
		tickets = []Ticket{}
	}
	unread, _ := s.svc.UnreadTicketCount(a)
	if paged(r) {
		win, total, pp := pageOf(r, tickets)
		writeJSON(w, 200, map[string]any{"tickets": win, "unread_total": unread, "total": total, "page": pp.Page, "page_size": pp.PageSize})
		return
	}
	writeJSON(w, 200, map[string]any{"tickets": tickets, "unread_total": unread})
}

func (s *Server) handleTicketUnread(w http.ResponseWriter, r *http.Request, a *Account) {
	n, err := s.svc.UnreadTicketCount(a)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"unread": n})
}

func (s *Server) handleTicketGet(w http.ResponseWriter, r *http.Request, a *Account) {
	t, msgs, err := s.svc.GetTicket(a, r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	if msgs == nil {
		msgs = []TicketMessage{}
	}
	writeJSON(w, 200, map[string]any{"ticket": t, "messages": msgs})
}

func (s *Server) handleTicketReply(w http.ResponseWriter, r *http.Request, a *Account) {
	var b struct {
		Body string `json:"body"`
	}
	if !decode(w, r, &b) {
		return
	}
	t, msg, err := s.svc.ReplyTicket(a, r.PathValue("id"), b.Body)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ticket": t, "message": msg})
}

func (s *Server) handleTicketStatus(w http.ResponseWriter, r *http.Request, a *Account) {
	var b struct {
		Status string `json:"status"`
	}
	if !decode(w, r, &b) {
		return
	}
	t, err := s.svc.SetTicketStatus(a, r.PathValue("id"), b.Status)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, t)
}

func (s *Server) handleAdminTicketList(w http.ResponseWriter, r *http.Request, a *Account) {
	tickets, err := s.svc.AdminListTickets(a, r.URL.Query().Get("status"))
	if err != nil {
		writeErr(w, err)
		return
	}
	if tickets == nil {
		tickets = []Ticket{}
	}
	if paged(r) {
		win, total, pp := pageOf(r, tickets)
		writeJSON(w, 200, map[string]any{"tickets": win, "total": total, "page": pp.Page, "page_size": pp.PageSize})
		return
	}
	writeJSON(w, 200, map[string]any{"tickets": tickets})
}

func (s *Server) handleAdminOverview(w http.ResponseWriter, r *http.Request, a *Account) {
	stats, accounts, err := s.svc.AdminOverview()
	if err != nil {
		writeErr(w, err)
		return
	}
	if paged(r) {
		win, total, pp := pageOf(r, accounts)
		writeJSON(w, 200, map[string]any{"stats": stats, "accounts": win, "total": total, "page": pp.Page, "page_size": pp.PageSize})
		return
	}
	writeJSON(w, 200, map[string]any{"stats": stats, "accounts": accounts})
}

func (s *Server) handleAdminAudit(w http.ResponseWriter, r *http.Request, a *Account) {
	q := r.URL.Query()
	f := AuditFilter{Account: q.Get("account"), Action: q.Get("action")}
	if v := q.Get("from"); v != "" {
		if t, err := time.Parse("2006-01-02", v); err == nil {
			f.From = t
		} else if t, err := time.Parse(time.RFC3339, v); err == nil {
			f.From = t
		} else {
			writeErr(w, ErrValidation)
			return
		}
	}
	if v := q.Get("to"); v != "" {
		if t, err := time.Parse("2006-01-02", v); err == nil {
			f.To = t.Add(24*time.Hour - time.Second) // inclusive day
		} else if t, err := time.Parse(time.RFC3339, v); err == nil {
			f.To = t
		} else {
			writeErr(w, ErrValidation)
			return
		}
	}
	if v := q.Get("limit"); v != "" {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil {
			f.Limit = n
		}
	}
	if paged(r) && f.Limit == 0 {
		f.Limit = 10000
	}
	entries, err := s.svc.AdminAudit(f)
	if err != nil {
		writeErr(w, err)
		return
	}
	if entries == nil {
		entries = []AuditEntry{}
	}
	if paged(r) {
		win, total, pp := pageOf(r, entries)
		writeJSON(w, 200, map[string]any{"audit": win, "total": total, "page": pp.Page, "page_size": pp.PageSize})
		return
	}
	writeJSON(w, 200, map[string]any{"audit": entries})
}

func (s *Server) handleAdminLift(w http.ResponseWriter, r *http.Request, a *Account) {
	target, err := s.svc.AccountByID(r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	if err := s.svc.AdminLiftSuspension(a.ID, target.ID); err != nil {
		writeErr(w, err)
		return
	}
	fresh, err := s.svc.AccountByID(target.ID)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, fresh)
}
