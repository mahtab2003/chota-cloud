package scp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

type testClient struct {
	t    *testing.T
	base string
}

func newHTTPTest(t *testing.T) (*testClient, *Service, *FakeClock) {
	t.Helper()
	store, err := NewStore(filepath.Join(t.TempDir(), "http.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	fc := NewFakeClock(time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC))
	svc := NewService(store, NewMockProvisioner(), fc)
	if _, err := svc.CreateAccount("admin", "admin-dev-password", "admin"); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(NewServer(svc))
	t.Cleanup(ts.Close)
	return &testClient{t: t, base: ts.URL}, svc, fc
}

func (c *testClient) do(method, path, token string, body any) (int, map[string]any) {
	c.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req, err := http.NewRequest(method, c.base+path, &buf)
	if err != nil {
		c.t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func (c *testClient) register(username string) string {
	c.t.Helper()
	code, out := c.do("POST", "/api/auth/register", "", map[string]string{"username": username, "password": "password-123"})
	if code != 201 {
		c.t.Fatalf("register %s: code %d body %v", username, code, out)
	}
	return out["token"].(string)
}

func TestHTTPAuthFlow(t *testing.T) {
	c, _, _ := newHTTPTest(t)
	// Unauthenticated access rejected.
	if code, _ := c.do("GET", "/api/accounts/me", "", nil); code != 401 {
		t.Fatalf("me without token = %d, want 401", code)
	}
	tok := c.register("httpalice")
	if code, out := c.do("GET", "/api/accounts/me", tok, nil); code != 200 || out["username"] != "httpalice" {
		t.Fatalf("me = %d %v", code, out)
	}
	// Wrong password.
	if code, _ := c.do("POST", "/api/auth/login", "", map[string]string{"username": "httpalice", "password": "wrong-password"}); code != 401 {
		t.Fatalf("bad login = %d, want 401", code)
	}
	// Good login, then logout kills the token.
	code, out := c.do("POST", "/api/auth/login", "", map[string]string{"username": "httpalice", "password": "password-123"})
	if code != 200 {
		t.Fatalf("login = %d", code)
	}
	tok2 := out["token"].(string)
	if code, _ := c.do("POST", "/api/auth/logout", tok2, nil); code != 200 {
		t.Fatalf("logout = %d", code)
	}
	if code, _ := c.do("GET", "/api/accounts/me", tok2, nil); code != 401 {
		t.Fatalf("me after logout = %d, want 401", code)
	}
	// Garbage token.
	if code, _ := c.do("GET", "/api/accounts/me", "deadbeef", nil); code != 401 {
		t.Fatalf("me with garbage token = %d, want 401", code)
	}
}

func TestHTTPPoolAndWorkloadFlow(t *testing.T) {
	c, _, _ := newHTTPTest(t)
	tok := c.register("httpbob")
	code, out := c.do("GET", "/api/pool", tok, nil)
	if code != 200 {
		t.Fatalf("pool = %d", code)
	}
	pool := out["pool"].(map[string]any)
	if pool["total_cpu_percent"].(float64) != 100 || pool["total_ram_mb"].(float64) != 1024 || pool["total_disk_mb"].(float64) != 10240 {
		t.Fatalf("pool totals via HTTP = %v, want 100/1024/10240", pool)
	}
	// Create + lifecycle over HTTP.
	code, wl := c.do("POST", "/api/workloads", tok, map[string]any{"name": "web", "kind": "container", "cpu_percent": 25, "ram_mb": 256, "disk_mb": 1024})
	if code != 201 {
		t.Fatalf("create = %d %v", code, wl)
	}
	id := wl["id"].(string)
	if code, _ := c.do("POST", fmt.Sprintf("/api/workloads/%s/start", id), tok, nil); code != 200 {
		t.Fatalf("start = %d", code)
	}
	if code, _ := c.do("POST", fmt.Sprintf("/api/workloads/%s/stop", id), tok, nil); code != 200 {
		t.Fatalf("stop = %d", code)
	}
	if code, _ := c.do("DELETE", fmt.Sprintf("/api/workloads/%s", id), tok, nil); code != 200 {
		t.Fatalf("delete = %d", code)
	}
	// Over-allocation is a 409.
	if code, _ := c.do("POST", "/api/workloads", tok, map[string]any{"name": "big", "kind": "container", "cpu_percent": 101, "ram_mb": 1, "disk_mb": 1}); code != 409 {
		t.Fatalf("over-alloc = %d, want 409", code)
	}
	// Another user cannot see my workload.
	tok2 := c.register("httpmallory")
	if code, _ := c.do("GET", fmt.Sprintf("/api/workloads/%s", id), tok2, nil); code != 404 {
		t.Fatalf("cross-account get = %d, want 404", code)
	}
}

func TestHTTPAdminGrantAndSpend(t *testing.T) {
	c, _, _ := newHTTPTest(t)
	userTok := c.register("httpcarol")
	// Non-admin grant attempt -> 403.
	if code, _ := c.do("POST", "/api/admin/ledger/grant", userTok, map[string]any{"username": "httpcarol", "currency": "tokens", "amount": 500, "reason": "boost", "idempotency_key": "b1"}); code != 403 {
		t.Fatalf("user grant = %d, want 403", code)
	}
	// Admin login + grant 500 tokens (the DECIDED boost reward size).
	_, out := c.do("POST", "/api/auth/login", "", map[string]string{"username": "admin", "password": "admin-dev-password"})
	adminTok := out["token"].(string)
	if code, _ := c.do("POST", "/api/admin/ledger/grant", adminTok, map[string]any{"username": "httpcarol", "currency": "tokens", "amount": 500, "reason": "discord boost reward", "idempotency_key": "boost-1"}); code != 200 {
		t.Fatalf("admin grant = %d", code)
	}
	// Replay same key: still 200, balance unchanged.
	if code, _ := c.do("POST", "/api/admin/ledger/grant", adminTok, map[string]any{"username": "httpcarol", "currency": "tokens", "amount": 500, "reason": "discord boost reward", "idempotency_key": "boost-1"}); code != 200 {
		t.Fatalf("admin grant replay = %d", code)
	}
	_, wallet := c.do("GET", "/api/wallet", userTok, nil)
	bals := wallet["balances"].(map[string]any)
	if bals["tokens"].(float64) != 500 {
		t.Fatalf("tokens = %v, want 500 after grant+replay", bals["tokens"])
	}
	// Spend more than balance -> 409.
	if code, _ := c.do("POST", "/api/wallet/spend", userTok, map[string]any{"currency": "tokens", "amount": 501, "reason": "x", "idempotency_key": "sp1"}); code != 409 {
		t.Fatalf("overspend = %d, want 409", code)
	}
	// Spend 200 -> balance 300.
	if code, _ := c.do("POST", "/api/wallet/spend", userTok, map[string]any{"currency": "tokens", "amount": 200, "reason": "plus", "idempotency_key": "sp2"}); code != 200 {
		t.Fatalf("spend = %d", code)
	}
	_, wallet = c.do("GET", "/api/wallet", userTok, nil)
	if wallet["balances"].(map[string]any)["tokens"].(float64) != 300 {
		t.Fatalf("tokens after spend = %v, want 300", wallet["balances"])
	}
}

func TestHTTPSuspensionBlocksAndRestores(t *testing.T) {
	c, svc, fc := newHTTPTest(t)
	tok := c.register("httpdave")
	code, wl := c.do("POST", "/api/workloads", tok, map[string]any{"name": "srv", "kind": "container", "cpu_percent": 10, "ram_mb": 128, "disk_mb": 512})
	if code != 201 {
		t.Fatalf("create = %d", code)
	}
	id := wl["id"].(string)
	// Admin flags the account.
	_, out := c.do("POST", "/api/auth/login", "", map[string]string{"username": "admin", "password": "admin-dev-password"})
	adminTok := out["token"].(string)
	_ = svc
	// Get account id via /me.
	_, meOut := c.do("GET", "/api/accounts/me", tok, nil)
	acctID := meOut["id"].(string)
	if code, _ := c.do("POST", fmt.Sprintf("/api/admin/accounts/%s/flag", acctID), adminTok, map[string]string{"reason": "suspicious activity: port scanning"}); code != 200 {
		t.Fatalf("flag = %d", code)
	}
	// Bypass attempts while suspended: create, start, spend — all 403.
	if code, _ := c.do("POST", "/api/workloads", tok, map[string]any{"name": "x", "kind": "game", "cpu_percent": 1, "ram_mb": 1, "disk_mb": 1}); code != 403 {
		t.Fatalf("create while suspended = %d, want 403", code)
	}
	if code, _ := c.do("POST", fmt.Sprintf("/api/workloads/%s/start", id), tok, nil); code != 403 {
		t.Fatalf("start while suspended = %d, want 403", code)
	}
	if code, _ := c.do("POST", "/api/wallet/spend", tok, map[string]any{"currency": "tokens", "amount": 1, "reason": "x", "idempotency_key": "q1"}); code != 403 {
		t.Fatalf("spend while suspended = %d, want 403", code)
	}
	// Standing shows the suspension with reason.
	_, st := c.do("GET", "/api/standing", tok, nil)
	if st["active_suspension"] == nil {
		t.Fatal("standing must show active suspension")
	}
	// Advance past 1 hour; the next authenticated call auto-restores.
	fc.Advance(61 * time.Minute)
	if code, _ := c.do("POST", "/api/workloads", tok, map[string]any{"name": "after", "kind": "game", "cpu_percent": 1, "ram_mb": 16, "disk_mb": 16}); code != 201 {
		t.Fatalf("create after suspension expiry = %d, want 201", code)
	}
	_, st = c.do("GET", "/api/standing", tok, nil)
	if st["active_suspension"] != nil {
		t.Fatalf("suspension should be lifted, got %v", st["active_suspension"])
	}
}
