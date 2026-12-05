package scp

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
)

// ---------- hardening HTTP helpers ----------

func paged(r *http.Request) bool {
	q := r.URL.Query()
	return q.Get("page") != "" || q.Get("page_size") != ""
}

func pageOf[T any](r *http.Request, items []T) ([]T, int, PageParams) {
	pp := ParsePage(r.URL.Query().Get("page"), r.URL.Query().Get("page_size"))
	win, total := PageSlice(items, pp)
	return win, total, pp
}

// fingerprintOf hashes the client-supplied X-Fingerprint header
// (the panel sends a stable per-browser token). Only the hash is
// stored — an alt-account signal, never a tracking payload.
func fingerprintOf(r *http.Request) string {
	v := r.Header.Get("X-Fingerprint")
	if v == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(v))
	return hex.EncodeToString(sum[:])[:32]
}

// SPAHandler serves a built frontend with history-API fallback:
// real files are served as-is, any other path returns index.html so
// BrowserRouter deep links and refreshes work (hardening req. 8).
func SPAHandler(dir string) http.Handler {
	fs := http.FileServer(http.Dir(dir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/healthz" {
			http.NotFound(w, r)
			return
		}
		// If the path names a file that exists, FileServer serves it;
		// otherwise fall back to index.html.
		f, err := http.Dir(dir).Open(r.URL.Path)
		if err != nil {
			r2 := r.Clone(r.Context())
			r2.URL.Path = "/"
			fs.ServeHTTP(w, r2)
			return
		}
		f.Close()
		fs.ServeHTTP(w, r)
	})
}

// ---------- routes ----------

func (s *Server) hardenRoutes() {
	// Config entries (admin, config.manage).
	s.mux.HandleFunc("GET /api/admin/config", s.capAdmin(CapConfigManage, s.handleAdminConfigList))
	s.mux.HandleFunc("PUT /api/admin/config/{key}", s.capAdmin(CapConfigManage, s.handleAdminConfigSet))
	// Roles (admin, roles.manage) + capability catalogue.
	s.mux.HandleFunc("GET /api/admin/roles", s.capAdmin(CapRolesManage, s.handleAdminRolesList))
	s.mux.HandleFunc("POST /api/admin/roles", s.capAdmin(CapRolesManage, s.handleAdminRoleUpsert))
	s.mux.HandleFunc("PUT /api/admin/roles/{name}", s.capAdmin(CapRolesManage, s.handleAdminRoleUpsert))
	s.mux.HandleFunc("DELETE /api/admin/roles/{name}", s.capAdmin(CapRolesManage, s.handleAdminRoleDelete))
	s.mux.HandleFunc("GET /api/admin/capabilities", s.capAdmin(CapRolesManage, s.handleAdminCapabilities))
	// Link providers (admin, config.manage).
	s.mux.HandleFunc("GET /api/admin/providers", s.capAdmin(CapConfigManage, s.handleAdminProvidersList))
	s.mux.HandleFunc("POST /api/admin/providers", s.capAdmin(CapConfigManage, s.handleAdminProviderUpsert))
	s.mux.HandleFunc("PUT /api/admin/providers/{id}", s.capAdmin(CapConfigManage, s.handleAdminProviderUpsert))
	s.mux.HandleFunc("DELETE /api/admin/providers/{id}", s.capAdmin(CapConfigManage, s.handleAdminProviderDelete))
	// Store items (admin, config.manage).
	s.mux.HandleFunc("GET /api/admin/store-items", s.capAdmin(CapConfigManage, s.handleAdminStoreItemsList))
	s.mux.HandleFunc("POST /api/admin/store-items", s.capAdmin(CapConfigManage, s.handleAdminStoreItemUpsert))
	s.mux.HandleFunc("PUT /api/admin/store-items/{id}", s.capAdmin(CapConfigManage, s.handleAdminStoreItemUpsert))
	s.mux.HandleFunc("DELETE /api/admin/store-items/{id}", s.capAdmin(CapConfigManage, s.handleAdminStoreItemDelete))
	// Template catalogues (admin, config.manage).
	s.mux.HandleFunc("GET /api/admin/templates", s.capAdmin(CapConfigManage, s.handleAdminGameTemplatesList))
	s.mux.HandleFunc("POST /api/admin/templates", s.capAdmin(CapConfigManage, s.handleAdminGameTemplateUpsert))
	s.mux.HandleFunc("PUT /api/admin/templates/{id}", s.capAdmin(CapConfigManage, s.handleAdminGameTemplateUpsert))
	s.mux.HandleFunc("DELETE /api/admin/templates/{id}", s.capAdmin(CapConfigManage, s.handleAdminGameTemplateDelete))
	s.mux.HandleFunc("GET /api/admin/os-templates", s.capAdmin(CapConfigManage, s.handleAdminOSTemplatesList))
	s.mux.HandleFunc("POST /api/admin/os-templates", s.capAdmin(CapConfigManage, s.handleAdminOSTemplateUpsert))
	s.mux.HandleFunc("PUT /api/admin/os-templates/{id}", s.capAdmin(CapConfigManage, s.handleAdminOSTemplateUpsert))
	s.mux.HandleFunc("DELETE /api/admin/os-templates/{id}", s.capAdmin(CapConfigManage, s.handleAdminOSTemplateDelete))
	s.mux.HandleFunc("GET /api/admin/vm-templates", s.capAdmin(CapConfigManage, s.handleAdminVMTemplatesList))
	s.mux.HandleFunc("POST /api/admin/vm-templates", s.capAdmin(CapConfigManage, s.handleAdminVMTemplateUpsert))
	s.mux.HandleFunc("PUT /api/admin/vm-templates/{id}", s.capAdmin(CapConfigManage, s.handleAdminVMTemplateUpsert))
	s.mux.HandleFunc("DELETE /api/admin/vm-templates/{id}", s.capAdmin(CapConfigManage, s.handleAdminVMTemplateDelete))
	// Accounts (admin, accounts.manage).
	s.mux.HandleFunc("POST /api/admin/accounts", s.capAdmin(CapAccountsManage, s.handleAdminAccountCreate))
	s.mux.HandleFunc("PUT /api/admin/accounts/{id}/role", s.capAdmin(CapAccountsManage, s.handleAdminAccountRole))
	s.mux.HandleFunc("DELETE /api/admin/accounts/{id}", s.capAdmin(CapAccountsManage, s.handleAdminAccountDelete))
	// Nodes: complete CRUD (admin, nodes.manage).
	s.mux.HandleFunc("PUT /api/admin/nodes/{id}", s.capAdmin(CapNodesManage, s.handleAdminNodeUpdate))
	s.mux.HandleFunc("DELETE /api/admin/nodes/{id}", s.capAdmin(CapNodesManage, s.handleAdminNodeDelete))
	// Tickets: priority + delete (staff moderation capability).
	s.mux.HandleFunc("POST /api/tickets/{id}/priority", s.staffTickets(s.handleTicketPriority))
	s.mux.HandleFunc("DELETE /api/admin/tickets/{id}", s.staffTickets(s.handleAdminTicketDelete))
	// Fraud review (fraud.review).
	s.mux.HandleFunc("GET /api/admin/fraud", s.capAdmin(CapFraudReview, s.handleAdminFraud))
	// Workload resize — the missing UPDATE (owner, auth).
	s.mux.HandleFunc("PUT /api/workloads/{id}", s.auth(s.handleWorkloadResize))
	// Token -> Credit conversion (owner, auth, claim-rate-limited).
	s.mux.HandleFunc("POST /api/wallet/convert", s.auth(s.limitByAccount("claim", func() int { return s.ClaimRateLimit }, s.handleWalletConvert)))
	s.mux.HandleFunc("GET /api/wallet/convert", s.auth(s.handleWalletConvertInfo))
	// Sponsored links: offers + on-the-spot minting + completions.
	s.mux.HandleFunc("GET /api/claims/offers", s.auth(s.handleClaimOffers))
	s.mux.HandleFunc("POST /api/claims/link/mint", s.auth(s.limitByAccount("claim", func() int { return s.ClaimRateLimit }, s.handleLinkMint)))
	s.mux.HandleFunc("POST /api/claims/link/complete-minted", s.limitByIP("claim", func() int { return s.ClaimRateLimit }, s.handleLinkCompleteMinted))
	s.mux.HandleFunc("GET /api/claims/link/go/{token}", s.handleLinkGo)
	s.mux.HandleFunc("POST /api/providers/{id}/callback", s.handleProviderCallback)
	// Public catalogue reads now come from the DB entries.
	s.mux.HandleFunc("GET /api/store-items", s.auth(s.handleStoreItemsPublic))
}

// ---------- handlers: config ----------

func (s *Server) handleAdminConfigList(w http.ResponseWriter, r *http.Request, a *Account) {
	entries, err := s.svc.ListConfig()
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"config": entries})
}

func (s *Server) handleAdminConfigSet(w http.ResponseWriter, r *http.Request, a *Account) {
	var b struct {
		Value string `json:"value"`
	}
	if !decode(w, r, &b) {
		return
	}
	e, err := s.svc.SetConfig(a, r.PathValue("key"), b.Value)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, e)
}

// ---------- handlers: roles ----------

func (s *Server) handleAdminRolesList(w http.ResponseWriter, r *http.Request, a *Account) {
	roles, err := s.svc.ListRoles()
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"roles": roles, "capabilities": AllCapabilities})
}

func (s *Server) handleAdminCapabilities(w http.ResponseWriter, r *http.Request, a *Account) {
	writeJSON(w, 200, map[string]any{"capabilities": AllCapabilities})
}

func (s *Server) handleAdminRoleUpsert(w http.ResponseWriter, r *http.Request, a *Account) {
	var b Role
	if !decode(w, r, &b) {
		return
	}
	if name := r.PathValue("name"); name != "" {
		b.Name = name
	}
	role, err := s.svc.UpsertRole(a, b)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, role)
}

func (s *Server) handleAdminRoleDelete(w http.ResponseWriter, r *http.Request, a *Account) {
	if err := s.svc.DeleteRole(a, r.PathValue("name")); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"status": "deleted"})
}

// ---------- handlers: providers ----------

func (s *Server) handleAdminProvidersList(w http.ResponseWriter, r *http.Request, a *Account) {
	ps, err := s.svc.ListProviders()
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"providers": ps})
}

func (s *Server) handleAdminProviderUpsert(w http.ResponseWriter, r *http.Request, a *Account) {
	var b LinkProvider
	if !decode(w, r, &b) {
		return
	}
	if id := r.PathValue("id"); id != "" {
		b.ID = id
	}
	p, err := s.svc.UpsertProvider(a, b)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, p)
}

func (s *Server) handleAdminProviderDelete(w http.ResponseWriter, r *http.Request, a *Account) {
	if err := s.svc.DeleteProvider(a, r.PathValue("id")); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"status": "deleted"})
}

// ---------- handlers: store items ----------

func (s *Server) handleAdminStoreItemsList(w http.ResponseWriter, r *http.Request, a *Account) {
	items, err := s.svc.ListStoreItemsAdmin()
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"items": items})
}

func (s *Server) handleStoreItemsPublic(w http.ResponseWriter, r *http.Request, a *Account) {
	writeJSON(w, 200, map[string]any{"items": s.svc.listStoreItems()})
}

type storeItemBody struct {
	StoreItem
	Enabled *bool `json:"enabled"`
}

func (s *Server) handleAdminStoreItemUpsert(w http.ResponseWriter, r *http.Request, a *Account) {
	var b storeItemBody
	if !decode(w, r, &b) {
		return
	}
	if id := r.PathValue("id"); id != "" {
		b.ID = id
	}
	en := true
	if b.Enabled != nil {
		en = *b.Enabled
	}
	row, err := s.svc.UpsertStoreItem(a, b.StoreItem, en)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, row)
}

func (s *Server) handleAdminStoreItemDelete(w http.ResponseWriter, r *http.Request, a *Account) {
	if err := s.svc.DeleteStoreItem(a, r.PathValue("id")); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"status": "deleted"})
}

// ---------- handlers: templates ----------

func (s *Server) handleAdminGameTemplatesList(w http.ResponseWriter, r *http.Request, a *Account) {
	items, err := s.svc.listGameTemplateEntries()
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"templates": items})
}

type gameTemplateBody struct {
	Template
	Enabled *bool `json:"enabled"`
}

func (s *Server) handleAdminGameTemplateUpsert(w http.ResponseWriter, r *http.Request, a *Account) {
	var b gameTemplateBody
	if !decode(w, r, &b) {
		return
	}
	if id := r.PathValue("id"); id != "" {
		b.ID = id
	}
	en := true
	if b.Enabled != nil {
		en = *b.Enabled
	}
	if err := s.svc.UpsertGameTemplate(a, b.Template, en); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"status": "saved", "id": b.ID})
}

func (s *Server) handleAdminGameTemplateDelete(w http.ResponseWriter, r *http.Request, a *Account) {
	if err := s.svc.DeleteGameTemplate(a, r.PathValue("id")); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"status": "deleted"})
}

func (s *Server) handleAdminOSTemplatesList(w http.ResponseWriter, r *http.Request, a *Account) {
	items, err := s.svc.listOSTemplateEntries()
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"os_templates": items})
}

type osTemplateBody struct {
	OSTemplate
	Enabled *bool `json:"enabled"`
}

func (s *Server) handleAdminOSTemplateUpsert(w http.ResponseWriter, r *http.Request, a *Account) {
	var b osTemplateBody
	if !decode(w, r, &b) {
		return
	}
	if id := r.PathValue("id"); id != "" {
		b.ID = id
	}
	en := true
	if b.Enabled != nil {
		en = *b.Enabled
	}
	if err := s.svc.UpsertOSTemplate(a, b.OSTemplate, en); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"status": "saved", "id": b.ID})
}

func (s *Server) handleAdminOSTemplateDelete(w http.ResponseWriter, r *http.Request, a *Account) {
	if err := s.svc.DeleteOSTemplate(a, r.PathValue("id")); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"status": "deleted"})
}

func (s *Server) handleAdminVMTemplatesList(w http.ResponseWriter, r *http.Request, a *Account) {
	items, err := s.svc.listVMTemplateEntries()
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"vm_templates": items})
}

type vmTemplateBody struct {
	VMTemplate
	Enabled *bool `json:"enabled"`
}

func (s *Server) handleAdminVMTemplateUpsert(w http.ResponseWriter, r *http.Request, a *Account) {
	var b vmTemplateBody
	if !decode(w, r, &b) {
		return
	}
	if id := r.PathValue("id"); id != "" {
		b.ID = id
	}
	en := true
	if b.Enabled != nil {
		en = *b.Enabled
	}
	if err := s.svc.UpsertVMTemplate(a, b.VMTemplate, en); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"status": "saved", "id": b.ID})
}

func (s *Server) handleAdminVMTemplateDelete(w http.ResponseWriter, r *http.Request, a *Account) {
	if err := s.svc.DeleteVMTemplate(a, r.PathValue("id")); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"status": "deleted"})
}

// ---------- handlers: accounts / nodes / tickets / fraud ----------

func (s *Server) handleAdminAccountCreate(w http.ResponseWriter, r *http.Request, a *Account) {
	var b struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Role     string `json:"role"`
	}
	if !decode(w, r, &b) {
		return
	}
	acct, err := s.svc.AdminCreateAccount(a, b.Username, b.Password, b.Role)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 201, acct)
}

func (s *Server) handleAdminAccountRole(w http.ResponseWriter, r *http.Request, a *Account) {
	var b struct {
		Role string `json:"role"`
	}
	if !decode(w, r, &b) {
		return
	}
	acct, err := s.svc.AdminSetRole(a, r.PathValue("id"), b.Role)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, acct)
}

func (s *Server) handleAdminAccountDelete(w http.ResponseWriter, r *http.Request, a *Account) {
	if err := s.svc.AdminDeleteAccount(a, r.PathValue("id")); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"status": "deleted"})
}

func (s *Server) handleAdminNodeUpdate(w http.ResponseWriter, r *http.Request, a *Account) {
	var b struct {
		Name          string `json:"name"`
		Endpoint      string `json:"endpoint"`
		PVENode       string `json:"pve_node"`
		CapacityCPU   int    `json:"capacity_cpu_percent"`
		CapacityRAMMB int    `json:"capacity_ram_mb"`
		CapacityDisk  int    `json:"capacity_disk_mb"`
		Location      string `json:"location"`
	}
	if !decode(w, r, &b) {
		return
	}
	n, err := s.svc.UpdateNode(a, r.PathValue("id"), b.Name, b.Endpoint, b.PVENode, b.CapacityCPU, b.CapacityRAMMB, b.CapacityDisk, b.Location)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, n)
}

func (s *Server) handleAdminNodeDelete(w http.ResponseWriter, r *http.Request, a *Account) {
	if err := s.svc.DeleteNode(a, r.PathValue("id")); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"status": "deleted"})
}

func (s *Server) handleTicketPriority(w http.ResponseWriter, r *http.Request, a *Account) {
	var b struct {
		Priority string `json:"priority"`
	}
	if !decode(w, r, &b) {
		return
	}
	t, err := s.svc.SetTicketPriority(a, r.PathValue("id"), b.Priority)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, t)
}

func (s *Server) handleAdminTicketDelete(w http.ResponseWriter, r *http.Request, a *Account) {
	if err := s.svc.AdminDeleteTicket(a, r.PathValue("id")); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"status": "deleted"})
}

func (s *Server) handleAdminFraud(w http.ResponseWriter, r *http.Request, a *Account) {
	rows, err := s.svc.FraudReview()
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"fraud": rows})
}

// ---------- handlers: resize / conversion / links ----------

func (s *Server) handleWorkloadResize(w http.ResponseWriter, r *http.Request, a *Account) {
	var b ResizeRequest
	if !decode(w, r, &b) {
		return
	}
	wl, err := s.svc.ResizeWorkload(a, r.PathValue("id"), b)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, wl)
}

func (s *Server) handleWalletConvertInfo(w http.ResponseWriter, r *http.Request, a *Account) {
	ratio := s.svc.cfgI("conversion.tokens_per_credit", 10)
	bal, _ := s.svc.Balance(a.ID, "tokens")
	writeJSON(w, 200, map[string]any{"ratio": ratio, "tokens_balance": bal, "max_convertible_tokens": bal / ratio * ratio})
}

func (s *Server) handleWalletConvert(w http.ResponseWriter, r *http.Request, a *Account) {
	var b struct {
		Tokens         int64  `json:"tokens"`
		IdempotencyKey string `json:"idempotency_key"`
	}
	if !decode(w, r, &b) {
		return
	}
	res, err := s.svc.ConvertTokensToCredits(a, b.Tokens, b.IdempotencyKey)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, res)
}

func (s *Server) handleClaimOffers(w http.ResponseWriter, r *http.Request, a *Account) {
	offers, err := s.svc.ClaimOffers(a.ID)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"offers": offers})
}

func (s *Server) handleLinkMint(w http.ResponseWriter, r *http.Request, a *Account) {
	var b struct {
		ProviderID string `json:"provider_id"`
	}
	if !decode(w, r, &b) {
		return
	}
	m, err := s.svc.MintClaimLink(a, b.ProviderID)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 201, m)
}

func (s *Server) handleLinkCompleteMinted(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Token string `json:"token"`
	}
	if !decode(w, r, &b) {
		return
	}
	c, err := s.svc.CompleteMintedLink(b.Token)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, c)
}

// handleLinkGo is the sponsor-hop landing for the FAKE provider: in
// production the minted URL points at the real network, which later
// calls back. Here it renders a plain interstitial that posts the
// completion after the minimum trip time, exactly like a user
// returning from the sponsor page.
func (s *Server) handleLinkGo(w http.ResponseWriter, r *http.Request) {
	tok := r.PathValue("token")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(200)
	_, _ = w.Write([]byte(`<!doctype html><title>Sponsor link</title><body style="font-family:sans-serif;background:#0b0e14;color:#e6e9f0;display:grid;place-items:center;height:100vh;margin:0"><main style="text-align:center"><h1>Sponsored link (FAKE provider)</h1><p>This is the development stand-in for a real link network hop.</p><p>Your reward is credited when you return — the platform enforces a minimum trip time, so instant returns are flagged, not paid.</p><p><a style="color:#7aa2ff" href="#" onclick="fetch('/api/claims/link/complete-minted',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({token:'` + tok + `'})}).then(r=>r.json()).then(j=>{document.getElementById('s').textContent=j.amount?('Credited '+j.amount+' token(s). You can close this tab.'):('Not credited: '+(j.error||'error'))});return false">Return to the platform and claim</a></p><p id="s"></p></main></body>`))
}

// handleProviderCallback is the signed postback for "signed"
// providers: {token, signature} with signature =
// HMAC-SHA256(provider secret, token).
func (s *Server) handleProviderCallback(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Token     string `json:"token"`
		Signature string `json:"signature"`
	}
	if !decode(w, r, &b) {
		return
	}
	if _, err := s.svc.VerifyProviderCallback(r.PathValue("id"), b.Token, b.Signature); err != nil {
		writeErr(w, err)
		return
	}
	c, err := s.svc.CompleteMintedLink(b.Token)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, c)
}
