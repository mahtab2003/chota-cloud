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
	s.mux.HandleFunc("POST /api/workloads/{id}/start", s.auth(s.handleWorkloadStart))
	s.mux.HandleFunc("POST /api/workloads/{id}/stop", s.auth(s.handleWorkloadStop))
	s.mux.HandleFunc("DELETE /api/workloads/{id}", s.auth(s.handleWorkloadDelete))
	s.mux.HandleFunc("GET /api/wallet", s.auth(s.handleWallet))
	s.mux.HandleFunc("POST /api/wallet/spend", s.auth(s.handleSpend))
	s.mux.HandleFunc("GET /api/standing", s.auth(s.handleStanding))
	s.mux.HandleFunc("GET /api/audit", s.auth(s.handleAudit))
	s.mux.HandleFunc("POST /api/admin/ledger/grant", s.admin(s.handleAdminGrant))
	s.mux.HandleFunc("POST /api/admin/accounts/{id}/flag", s.admin(s.handleAdminFlag))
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
	case errors.Is(err, ErrOverAllocation), errors.Is(err, ErrInsufficientFunds), errors.Is(err, ErrDuplicateUsername):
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
	writeJSON(w, 200, map[string]any{"pool": p, "suspension": sus})
}

type workloadBody struct {
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	CPUPercent int    `json:"cpu_percent"`
	RAMMB      int    `json:"ram_mb"`
	DiskMB     int    `json:"disk_mb"`
}

func (s *Server) handleWorkloadCreate(w http.ResponseWriter, r *http.Request, a *Account) {
	var b workloadBody
	if !decode(w, r, &b) {
		return
	}
	wl, err := s.svc.CreateWorkload(a, b.Name, b.Kind, b.CPUPercent, b.RAMMB, b.DiskMB)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 201, wl)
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
