package scp

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"
)

// HTTP surface for Phase 2 node telemetry: registration is admin-only,
// the heartbeat secret is issued once, heartbeats need that secret (and
// no user session), and the admin list shows the usage read model.
func TestHTTPNodeRegistryAndHeartbeat(t *testing.T) {
	c, _, _ := newHTTPTest(t)

	userTok := c.register("nodeuser")
	_, loginOut := c.do("POST", "/api/auth/login", "", map[string]string{"username": "admin", "password": "admin-dev-password"})
	adminTok, _ := loginOut["token"].(string)
	if adminTok == "" {
		t.Fatalf("admin login failed: %v", loginOut)
	}

	// Non-admin cannot register or list nodes.
	if code, _ := c.do("POST", "/api/admin/nodes", userTok, map[string]any{"name": "n1", "driver": "mock"}); code != 403 {
		t.Fatalf("user register node = %d, want 403", code)
	}
	if code, _ := c.do("GET", "/api/admin/nodes", userTok, nil); code != 403 {
		t.Fatalf("user list nodes = %d, want 403", code)
	}
	// Admin registers a proxmox node; the secret comes back exactly here.
	code, resp := c.do("POST", "/api/admin/nodes", adminTok, map[string]any{
		"name": "pve-http-1", "driver": "proxmox", "endpoint": "https://pve.invalid:8006",
		"pve_node": "pve1", "api_token": "root@pam!scp=toksecret",
		"capacity_cpu_percent": 400, "capacity_ram_mb": 8192, "capacity_disk_mb": 102400,
	})
	if code != 201 {
		t.Fatalf("admin register node = %d (%v)", code, resp)
	}
	node, _ := resp["node"].(map[string]any)
	secret, _ := resp["heartbeat_secret"].(string)
	if secret == "" || node == nil || node["id"] == nil {
		t.Fatalf("register response missing node/secret: %v", resp)
	}
	nodeID := node["id"].(string)
	if node["status"] != "offline" {
		t.Fatalf("fresh node status = %v, want offline", node["status"])
	}
	// The API token must never be serialised back out.
	if _, leaked := node["api_token"]; leaked {
		t.Fatal("node response leaks the proxmox api_token field")
	}

	// Heartbeat: no secret -> 401; wrong secret -> 401; right -> 200 online.
	hb := map[string]any{"used_cpu_percent": 25, "used_ram_mb": 512, "used_disk_mb": 1024, "running_count": 2}
	if code := c.heartbeat(nodeID, "", hb); code != 401 {
		t.Fatalf("heartbeat without secret = %d, want 401", code)
	}
	if code := c.heartbeat(nodeID, "nope", hb); code != 401 {
		t.Fatalf("heartbeat wrong secret = %d, want 401", code)
	}
	if code := c.heartbeat(nodeID, secret, hb); code != 200 {
		t.Fatalf("heartbeat right secret = %d, want 200", code)
	}
	code, resp = c.do("GET", "/api/admin/nodes", adminTok, nil)
	if code != 200 {
		t.Fatalf("admin list nodes = %d", code)
	}
	nodes, _ := resp["nodes"].([]any)
	if len(nodes) != 1 {
		t.Fatalf("list nodes = %d entries, want 1", len(nodes))
	}
	n0, _ := nodes[0].(map[string]any)
	if n0["status"] != "online" || n0["used_ram_mb"].(float64) != 512 || n0["running_count"].(float64) != 2 {
		t.Fatalf("node read model after heartbeat = %v", n0)
	}
}

func (c *testClient) heartbeat(nodeID, secret string, body any) int {
	c.t.Helper()
	var buf bytes.Buffer
	_ = json.NewEncoder(&buf).Encode(body)
	req, err := http.NewRequest("POST", c.base+"/api/nodes/"+nodeID+"/heartbeat", &buf)
	if err != nil {
		c.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if secret != "" {
		req.Header.Set("X-Node-Secret", secret)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	return resp.StatusCode
}
