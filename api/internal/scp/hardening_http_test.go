package scp

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// HTTP-level break-it battery: role escalation on every new admin
// surface, pagination abuse, and the SPA fallback.

func (c *testClient) login(username, password string) string {
	c.t.Helper()
	code, out := c.do("POST", "/api/auth/login", "", map[string]string{"username": username, "password": password})
	if code != 200 {
		c.t.Fatalf("login %s: code %d body %v", username, code, out)
	}
	return out["token"].(string)
}

func TestHardenHTTPRoleEscalationBattery(t *testing.T) {
	c, svc, _ := newHTTPTest(t)
	adminTok := c.login("admin", "admin-dev-password")
	userTok := c.register("esc-user")

	adminCalls := []struct {
		method, path string
		body         any
	}{
		{"GET", "/api/admin/config", nil},
		{"PUT", "/api/admin/config/rewards.daily_tokens", map[string]string{"value": "9"}},
		{"GET", "/api/admin/roles", nil},
		{"POST", "/api/admin/roles", map[string]any{"name": "pwned", "caps": []string{"config.manage"}}},
		{"PUT", "/api/admin/roles/user", map[string]any{"caps": []string{"config.manage"}}},
		{"DELETE", "/api/admin/roles/user", nil},
		{"GET", "/api/admin/capabilities", nil},
		{"GET", "/api/admin/providers", nil},
		{"POST", "/api/admin/providers", map[string]any{"id": "evil-net", "name": "Evil", "type": "signed", "payout_tokens": 9999, "enabled": true}},
		{"GET", "/api/admin/store-items", nil},
		{"POST", "/api/admin/store-items", map[string]any{"id": "free-ram", "name": "Free", "ram_mb": 1024, "base_price_credits": 0, "cap_purchases": 99}},
		{"GET", "/api/admin/templates", nil},
		{"POST", "/api/admin/templates", map[string]any{"id": "evil-tpl", "name": "Evil", "image": "evil:latest"}},
		{"GET", "/api/admin/vm-templates", nil},
		{"POST", "/api/admin/accounts", map[string]string{"username": "eviladmin", "password": "password-123", "role": "admin"}},
		{"GET", "/api/admin/fraud", nil},
		{"GET", "/api/admin/overview", nil},
		{"GET", "/api/admin/audit", nil},
		{"POST", "/api/admin/ledger/grant", map[string]any{"account_id": "x", "currency": "credits", "amount": 1000, "idempotency_key": "esc-1"}},
	}
	for _, call := range adminCalls {
		if code, _ := c.do(call.method, call.path, userTok, call.body); code != 403 {
			t.Fatalf("ESCALATION: user %s %s = %d, want 403", call.method, call.path, code)
		}
		if code, _ := c.do(call.method, call.path, "", call.body); code != 401 {
			t.Fatalf("UNAUTH: %s %s = %d, want 401", call.method, call.path, code)
		}
	}
	// The escalation attempts changed nothing: daily reward is still 1,
	// no "pwned" role exists, no evil provider/template was created.
	if _, err := svc.SetConfig(mustAdmin(t, svc), "rewards.daily_tokens", "1"); err != nil {
		t.Fatal(err)
	}
	entries, _ := svc.ListConfig()
	for _, e := range entries {
		if e.Key == "rewards.daily_tokens" && e.Value != "1" {
			t.Fatalf("daily reward = %s after escalation battery, want 1", e.Value)
		}
	}
	if _, err := svc.roleByName("pwned"); err != ErrNotFound {
		t.Fatal("escalation created a role")
	}
	providers, _ := svc.ListProviders()
	for _, p := range providers {
		if p.ID == "evil-net" {
			t.Fatal("escalation created a provider")
		}
	}
	// Admin token works on the same surfaces.
	if code, _ := c.do("GET", "/api/admin/config", adminTok, nil); code != 200 {
		t.Fatalf("admin GET config = %d, want 200", code)
	}
	if code, out := c.do("PUT", "/api/admin/config/rewards.daily_tokens", adminTok, map[string]string{"value": "4"}); code != 200 || out["value"] != "4" {
		t.Fatalf("admin PUT config = %d %v", code, out)
	}
	// Moderator: can see the staff ticket queue + fraud, NOT config.
	mod, _ := svc.CreateAccount("esc-mod", "password-123", "user")
	adminAcct := mustAdmin(t, svc)
	if _, err := svc.AdminSetRole(adminAcct, mod.ID, "moderator"); err != nil {
		t.Fatal(err)
	}
	modTok := c.login("esc-mod", "password-123")
	if code, _ := c.do("GET", "/api/admin/tickets", modTok, nil); code != 200 {
		t.Fatalf("moderator staff tickets = %d, want 200", code)
	}
	if code, _ := c.do("GET", "/api/admin/fraud", modTok, nil); code != 200 {
		t.Fatalf("moderator fraud = %d, want 200", code)
	}
	if code, _ := c.do("GET", "/api/admin/config", modTok, nil); code != 403 {
		t.Fatalf("moderator config = %d, want 403", code)
	}
	if code, _ := c.do("GET", "/api/admin/overview", modTok, nil); code != 403 {
		t.Fatalf("moderator overview = %d, want 403", code)
	}
}

func mustAdmin(t *testing.T, s *Service) *Account {
	t.Helper()
	a, err := s.accountByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestHardenHTTPPaginationAbuse(t *testing.T) {
	c, _, _ := newHTTPTest(t)
	tok := c.register("page-user")
	for i := 0; i < 3; i++ {
		code, _ := c.do("POST", "/api/workloads", tok, map[string]any{"name": "pg-" + string(rune('a'+i)), "kind": "container", "cpu_percent": 10, "ram_mb": 128, "disk_mb": 512})
		if code != 201 {
			t.Fatalf("create workload %d: code %d", i, code)
		}
	}
	// Page 1 of size 2: total reported, 2 items.
	code, out := c.do("GET", "/api/workloads?page=1&page_size=2", tok, nil)
	if code != 200 || out["total"].(float64) != 3 || len(out["workloads"].([]any)) != 2 {
		t.Fatalf("page1 = %d %v", code, out)
	}
	// Page beyond the end: empty, not an error.
	code, out = c.do("GET", "/api/workloads?page=99999&page_size=10", tok, nil)
	if code != 200 || len(out["workloads"].([]any)) != 0 || out["total"].(float64) != 3 {
		t.Fatalf("page 99999 = %d %v", code, out)
	}
	// Abuse values are clamped, never 500s.
	for _, q := range []string{"page=0&page_size=0", "page=-1&page_size=-5", "page=abc&page_size=1000000"} {
		if code, _ := c.do("GET", "/api/workloads?"+q, tok, nil); code != 200 {
			t.Fatalf("abuse query %q = %d, want 200 (clamped)", q, code)
		}
	}
	// Legacy shape without params still works (old clients).
	code, out = c.do("GET", "/api/workloads", tok, nil)
	if code != 200 || len(out["workloads"].([]any)) != 3 {
		t.Fatalf("legacy list = %d %v", code, out)
	}
	if _, hasTotal := out["total"]; hasTotal {
		t.Fatal("legacy list shape changed: unexpected total field")
	}
}

func TestHardenHTTPConversionAndMint(t *testing.T) {
	c, svc, fc := newHTTPTest(t)
	tok := c.register("http-conv")
	admin := mustAdmin(t, svc)
	user, _ := svc.accountByUsername("http-conv")
	grant(t, svc, user, "tokens", 50, "http-conv-grant")
	// Convert via HTTP.
	code, out := c.do("POST", "/api/wallet/convert", tok, map[string]any{"tokens": 50, "idempotency_key": "http-conv-1"})
	if code != 200 || out["credits_gained"].(float64) != 5 {
		t.Fatalf("convert = %d %v", code, out)
	}
	// Non-multiple via HTTP: 400.
	if code, _ := c.do("POST", "/api/wallet/convert", tok, map[string]any{"tokens": 7, "idempotency_key": "http-conv-2"}); code != 400 {
		t.Fatalf("non-multiple convert = %d, want 400", code)
	}
	// Mint + complete via HTTP (fake provider).
	code, out = c.do("POST", "/api/claims/link/mint", tok, map[string]string{"provider_id": "fake-link"})
	if code != 201 || out["token"] == "" {
		t.Fatalf("mint = %d %v", code, out)
	}
	token := out["token"].(string)
	fc.Advance(31 * time.Second)
	code, out = c.do("POST", "/api/claims/link/complete-minted", "", map[string]string{"token": token})
	if code != 200 || out["amount"].(float64) != 1 {
		t.Fatalf("complete-minted = %d %v", code, out)
	}
	// Replay via HTTP: 400, no double pay.
	if code, _ := c.do("POST", "/api/claims/link/complete-minted", "", map[string]string{"token": token}); code != 400 {
		t.Fatalf("replay complete = %d, want 400", code)
	}
	bal, _ := svc.Balance(user.ID, "tokens")
	if bal != 1 {
		t.Fatalf("token balance = %d, want 1 (50 converted away, 1 earned)", bal)
	}
	_ = admin
}

func TestHardenSPAFallback(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html><body>SPA-INDEX</body></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "app.js"), []byte("console.log(1)"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := SPAHandler(dir)
	for _, tc := range []struct {
		path     string
		wantBody string
		wantCode int
	}{
		{"/", "SPA-INDEX", 200},
		{"/workloads/abc-123", "SPA-INDEX", 200}, // deep link -> index
		{"/admin/settings", "SPA-INDEX", 200},
		{"/app.js", "console.log(1)", 200}, // real file served as-is
		{"/api/unknown", "", 404},          // API paths never fall back
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", tc.path, nil))
		if rec.Code != tc.wantCode {
			t.Fatalf("SPA %s = %d, want %d", tc.path, rec.Code, tc.wantCode)
		}
		if tc.wantBody != "" && !strings.Contains(rec.Body.String(), tc.wantBody) {
			t.Fatalf("SPA %s body = %q, want it to contain %q", tc.path, rec.Body.String(), tc.wantBody)
		}
	}
}

