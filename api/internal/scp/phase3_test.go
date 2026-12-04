package scp

import (
	"strings"
	"sync"
	"testing"

	"net/http/httptest"

	"scp/api/internal/agent"
)

const agentTestSecret = "agent-secret-0123456789abcdef"

// agentStack wires the full Phase 3 chain against fakes at the edges:
// fake Docker API <- real agent server (httptest) <- panel driver.
type agentStack struct {
	docker *fakeDockerAPI
	agent  *agent.Server
	srv    *httptest.Server
	secret string
}

func newAgentStack(t *testing.T) *agentStack {
	t.Helper()
	f := newFakeDockerAPI(t)
	as := agent.NewServer(agentTestSecret, agent.NewDockerClient(f.URL()))
	srv := httptest.NewServer(as.Handler())
	t.Cleanup(srv.Close)
	return &agentStack{docker: f, agent: as, srv: srv, secret: agentTestSecret}
}

func (st *agentStack) URL() string { return st.srv.URL }

// onlineAgentNode registers an agent node pointing at the stack and
// heartbeats it online (with the shared secret, as the real agent
// would). secretOverride registers a different panel-side secret, to
// prove auth failures surface.
func onlineAgentNode(t *testing.T, s *Service, admin *Account, st *agentStack, secretOverride string) *Node {
	t.Helper()
	secret := st.secret
	if secretOverride != "" {
		secret = secretOverride
	}
	n, returned, err := s.RegisterNode(admin.ID, "agent-fake-1", "agent", st.URL(), "", secret, 400, 8192, 102400)
	if err != nil {
		t.Fatalf("register agent node: %v", err)
	}
	if returned != secret {
		t.Fatalf("agent registration returned secret %q, want the shared secret", returned)
	}
	// Heartbeats authenticate against the registered secret (the
	// panel-side value); in the bad-secret test that differs from the
	// secret the agent itself accepts, which is the point.
	if _, err := s.NodeHeartbeat(n.ID, secret, 0, 0, 0, 0); err != nil {
		t.Fatalf("agent heartbeat: %v", err)
	}
	return n
}

// ---- templates ----

func TestTemplateCatalogueAndValidation(t *testing.T) {
	if len(Templates()) < 3 {
		t.Fatalf("catalogue has %d templates, want >= 3", len(Templates()))
	}
	for _, id := range []string{"minecraft-paper", "node-app", "python-app"} {
		if _, ok := TemplateByID(id); !ok {
			t.Fatalf("catalogue missing %q", id)
		}
	}
	s, _ := newSvc(t)
	user := mustAccount(t, s, "tmpluser")
	// Unknown template.
	if _, err := s.CreateWorkloadOpts(user, CreateOpts{Name: "x", Kind: "game", TemplateID: "nope"}); err == nil {
		t.Fatal("unknown template should be rejected")
	}
	// Template on a non-game kind.
	if _, err := s.CreateWorkloadOpts(user, CreateOpts{Name: "x", Kind: "container", TemplateID: "node-app", CPUPercent: 25, RAMMB: 256, DiskMB: 1024}); err == nil {
		t.Fatal("template on a container should be rejected")
	}
	// Below the template minimum (node-app needs >= 256 MB RAM).
	if _, err := s.CreateWorkloadOpts(user, CreateOpts{Name: "x", Kind: "game", TemplateID: "node-app", CPUPercent: 25, RAMMB: 128, DiskMB: 1024}); err == nil {
		t.Fatal("below-minimum sizes should be rejected")
	}
	// Zero sizes take the template defaults (mock fallback: no agent node).
	w, err := s.CreateWorkloadOpts(user, CreateOpts{Name: "my-node-app", Kind: "game", TemplateID: "node-app"})
	if err != nil {
		t.Fatalf("template create: %v", err)
	}
	if w.CPUPercent != 25 || w.RAMMB != 256 || w.DiskMB != 1024 {
		t.Fatalf("defaults = %d/%d/%d, want the template's 25/256/1024", w.CPUPercent, w.RAMMB, w.DiskMB)
	}
	if w.Image != "node:22-alpine" || w.TemplateID != "node-app" || w.Env["NODE_ENV"] != "production" {
		t.Fatalf("workload template fields = %+v", w)
	}
	if len(w.Ports) != 1 || w.Ports[0] != HostPortRangeStart {
		t.Fatalf("allocated ports = %v, want [%d]", w.Ports, HostPortRangeStart)
	}
	// A second template workload gets the NEXT port, never a collision.
	w2, err := s.CreateWorkloadOpts(user, CreateOpts{Name: "mc", Kind: "game", TemplateID: "minecraft-paper"})
	if err != nil {
		t.Fatalf("second template create: %v", err)
	}
	if len(w2.Ports) != 1 || w2.Ports[0] != HostPortRangeStart+1 {
		t.Fatalf("second ports = %v, want [%d]", w2.Ports, HostPortRangeStart+1)
	}
	// Env overrides merge over the template env.
	w3, err := s.CreateWorkloadOpts(user, CreateOpts{Name: "py", Kind: "game", TemplateID: "python-app", Env: map[string]string{"APP_MODE": "debug"}})
	if err != nil {
		t.Fatalf("env override create: %v", err)
	}
	if w3.Env["APP_MODE"] != "debug" || w3.Env["PYTHONUNBUFFERED"] != "1" {
		t.Fatalf("merged env = %v", w3.Env)
	}
	// Deleting frees the port block for reuse.
	if err := s.DeleteWorkload(user, w.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	w4, err := s.CreateWorkloadOpts(user, CreateOpts{Name: "node2", Kind: "game", TemplateID: "node-app"})
	if err != nil {
		t.Fatalf("create after delete: %v", err)
	}
	if w4.Ports[0] != HostPortRangeStart {
		t.Fatalf("port after delete = %v, want the freed %d", w4.Ports, HostPortRangeStart)
	}
}

// ---- agent routing: full lifecycle through the real agent ----

func TestGameWorkloadRoutesToAgentEndToEnd(t *testing.T) {
	s, _ := newSvc(t)
	admin := mustAccount(t, s, "agentadmin")
	st := newAgentStack(t)
	node := onlineAgentNode(t, s, admin, st, "")

	user := mustAccount(t, s, "agentuser")
	w, err := s.CreateWorkloadOpts(user, CreateOpts{Name: "mc", Kind: "game", TemplateID: "minecraft-paper"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if w.Driver != "agent" || w.NodeID != node.ID || !strings.HasPrefix(w.ProviderID, "agent:") {
		t.Fatalf("workload = driver %q node %q provider %q, want agent on the registered node", w.Driver, w.NodeID, w.ProviderID)
	}
	if st.docker.Count() != 1 {
		t.Fatalf("fake docker holds %d containers, want 1", st.docker.Count())
	}
	// The agent must have created the container with the template's
	// image, env, allocated port binding and the reservation's limits.
	body := st.docker.LastCreateBody()
	if body["Image"] != "itzg/minecraft-server:latest" {
		t.Fatalf("container image = %v", body["Image"])
	}
	hc, _ := body["HostConfig"].(map[string]any)
	if hc["Memory"] != float64(512*1024*1024) || hc["NanoCpus"] != float64(500_000_000) {
		t.Fatalf("limits = memory %v nanocpus %v", hc["Memory"], hc["NanoCpus"])
	}
	pb, _ := hc["PortBindings"].(map[string]any)
	bind, _ := pb["25565/tcp"].([]any)
	if len(bind) != 1 || bind[0].(map[string]any)["HostPort"] != "20000" {
		t.Fatalf("port bindings = %v, want 25565 -> host 20000", pb)
	}
	// Lifecycle routes back to the same agent.
	if _, err := s.StartWorkload(user, w.ID); err != nil {
		t.Fatalf("start via agent: %v", err)
	}
	logs, err := s.WorkloadLogs(user, w.ID, 10)
	if err != nil || !strings.Contains(logs, "boot ok") {
		t.Fatalf("logs = %q, %v", logs, err)
	}
	if _, err := s.StopWorkload(user, w.ID); err != nil {
		t.Fatalf("stop via agent: %v", err)
	}
	if err := s.DeleteWorkload(user, w.ID); err != nil {
		t.Fatalf("delete via agent: %v", err)
	}
	if st.docker.Count() != 0 {
		t.Fatalf("fake docker holds %d containers after delete", st.docker.Count())
	}
}

// Explicit agent preference: honoured when a node is online, a clean
// validation error when none is; agent for a container is rejected.
func TestAgentDriverPreference(t *testing.T) {
	s, _ := newSvc(t)
	user := mustAccount(t, s, "prefagentuser")
	if _, err := s.CreateWorkloadOpts(user, CreateOpts{Name: "g", Kind: "game", TemplateID: "node-app", DriverPref: "agent"}); err == nil {
		t.Fatal("explicit agent with no online node should fail")
	}
	// Auto with no agent node falls back to mock (Phase 1 default).
	w, err := s.CreateWorkloadOpts(user, CreateOpts{Name: "g", Kind: "game", TemplateID: "node-app"})
	if err != nil {
		t.Fatalf("auto create: %v", err)
	}
	if w.Driver != "mock" {
		t.Fatalf("auto with no agent node gave driver %q, want mock", w.Driver)
	}
	if _, err := s.CreateWorkloadOpts(user, CreateOpts{Name: "c", Kind: "container", CPUPercent: 10, RAMMB: 128, DiskMB: 512, DriverPref: "agent"}); err == nil {
		t.Fatal("agent preference for a container should be rejected")
	}
}

// Pull failure on the node: the error propagates, nothing persists,
// the pool is untouched (rollback), no container exists.
func TestAgentPullFailureRollsBack(t *testing.T) {
	s, _ := newSvc(t)
	admin := mustAccount(t, s, "pulladmin")
	st := newAgentStack(t)
	st.docker.FailPull = true
	onlineAgentNode(t, s, admin, st, "")

	user := mustAccount(t, s, "pulluser")
	_, err := s.CreateWorkloadOpts(user, CreateOpts{Name: "mc", Kind: "game", TemplateID: "minecraft-paper"})
	if err == nil || !strings.Contains(err.Error(), "pull access denied") {
		t.Fatalf("create err = %v, want the pull failure propagated", err)
	}
	list, _ := s.ListWorkloads(user.ID)
	if len(list) != 0 {
		t.Fatalf("failed create persisted %d workloads", len(list))
	}
	pool, _ := s.PoolFor(user)
	if pool.UsedCPU != 0 || pool.UsedRAMMB != 0 || pool.UsedDiskMB != 0 {
		t.Fatalf("pool after rollback = %d/%d/%d, want 0/0/0", pool.UsedCPU, pool.UsedRAMMB, pool.UsedDiskMB)
	}
	if st.docker.Count() != 0 {
		t.Fatalf("docker holds %d containers after failed pull", st.docker.Count())
	}
}

// Agent offline: the node heartbeated earlier (so it still reads
// online) but its endpoint is dead — create must fail cleanly with
// the same rollback guarantees.
func TestAgentOfflineCreateFailsCleanly(t *testing.T) {
	s, _ := newSvc(t)
	admin := mustAccount(t, s, "offadmin")
	st := newAgentStack(t)
	node := onlineAgentNode(t, s, admin, st, "")
	// Kill the agent: the endpoint now refuses connections.
	st.srv.Close()
	// The registry still considers the node online (fresh heartbeat).
	nodes, _ := s.ListNodes()
	found := false
	for _, n := range nodes {
		if n.ID == node.ID && n.Status == "online" {
			found = true
		}
	}
	if !found {
		t.Fatal("test setup: node should still read online from its fresh heartbeat")
	}
	user := mustAccount(t, s, "offuser")
	if _, err := s.CreateWorkloadOpts(user, CreateOpts{Name: "mc", Kind: "game", TemplateID: "minecraft-paper"}); err == nil {
		t.Fatal("create against a dead agent should fail")
	}
	list, _ := s.ListWorkloads(user.ID)
	pool, _ := s.PoolFor(user)
	if len(list) != 0 || pool.UsedCPU != 0 || pool.UsedRAMMB != 0 || pool.UsedDiskMB != 0 {
		t.Fatalf("offline-agent create left %d workloads, pool %d/%d/%d", len(list), pool.UsedCPU, pool.UsedRAMMB, pool.UsedDiskMB)
	}
}

// Wrong panel->agent secret: the agent's 401 must surface as a create
// failure with rollback (the node was registered with a secret the
// agent doesn't share).
func TestAgentBadSecretCreateFails(t *testing.T) {
	s, _ := newSvc(t)
	admin := mustAccount(t, s, "secadmin")
	st := newAgentStack(t)
	onlineAgentNode(t, s, admin, st, "panel-secret-that-agent-rejects")

	user := mustAccount(t, s, "secuser")
	_, err := s.CreateWorkloadOpts(user, CreateOpts{Name: "mc", Kind: "game", TemplateID: "minecraft-paper"})
	if err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("create err = %v, want the agent's 401 surfaced", err)
	}
	if st.docker.Count() != 0 {
		t.Fatal("unauthenticated create must not create containers")
	}
	list, _ := s.ListWorkloads(user.ID)
	if len(list) != 0 {
		t.Fatalf("bad-secret create persisted %d workloads", len(list))
	}
}

// Break-it: concurrent template creates racing for the whole pool
// through the agent — exactly one wins, exactly one container exists.
func TestConcurrentAgentCreatesRacePool(t *testing.T) {
	s, _ := newSvc(t)
	admin := mustAccount(t, s, "raceagentadmin")
	st := newAgentStack(t)
	onlineAgentNode(t, s, admin, st, "")
	user := mustAccount(t, s, "raceagentuser")

	const racers = 8
	var wg sync.WaitGroup
	var mu sync.Mutex
	wins := 0
	for i := 0; i < racers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// Full-pool sizes (100/1024/10240), above the template minimums.
			if _, err := s.CreateWorkloadOpts(user, CreateOpts{
				Name: "racer", Kind: "game", TemplateID: "minecraft-paper",
				CPUPercent: 100, RAMMB: 1024, DiskMB: 10240,
			}); err == nil {
				mu.Lock()
				wins++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if wins != 1 {
		t.Fatalf("concurrent full-pool agent creates: %d winners, want exactly 1", wins)
	}
	if st.docker.Count() != 1 {
		t.Fatalf("docker holds %d containers, want exactly 1 (the winner)", st.docker.Count())
	}
}

// Agent node registration validation.
func TestAgentNodeRegistrationValidation(t *testing.T) {
	s, _ := newSvc(t)
	admin := mustAccount(t, s, "valadmin")
	if _, _, err := s.RegisterNode(admin.ID, "agent-bad", "agent", "", "", agentTestSecret, 0, 0, 0); err == nil {
		t.Fatal("agent node without endpoint should fail")
	}
	if _, _, err := s.RegisterNode(admin.ID, "agent-bad2", "agent", "http://n:9100", "", "short", 0, 0, 0); err == nil {
		t.Fatal("agent node with a short secret should fail")
	}
	// Heartbeat with the shared secret works (same secret both ways).
	n, _, err := s.RegisterNode(admin.ID, "agent-ok", "agent", "http://n:9100", "", agentTestSecret, 100, 1024, 10240)
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if _, err := s.NodeHeartbeat(n.ID, agentTestSecret, 1, 2, 3, 4); err != nil {
		t.Fatalf("heartbeat with the agent secret: %v", err)
	}
	if _, err := s.NodeHeartbeat(n.ID, "not-the-secret", 0, 0, 0, 0); err != ErrUnauthorized {
		t.Fatalf("wrong heartbeat secret err = %v", err)
	}
}

// HTTP: the template catalogue is served to authenticated users and a
// template create works over HTTP.
func TestTemplatesHTTP(t *testing.T) {
	c, _, _ := newHTTPTest(t)
	// Unauthenticated catalogue request is 401.
	if code, _ := c.do("GET", "/api/templates", "", nil); code != 401 {
		t.Fatalf("unauthenticated templates = %d, want 401", code)
	}
	tok := c.register("httpagentuser")
	code, body := c.do("GET", "/api/templates", tok, nil)
	if code != 200 {
		t.Fatalf("catalogue code = %d", code)
	}
	tmpls, _ := body["templates"].([]any)
	ids := map[string]bool{}
	for _, tm := range tmpls {
		m, _ := tm.(map[string]any)
		ids[m["id"].(string)] = true
	}
	if !ids["minecraft-paper"] || !ids["node-app"] || !ids["python-app"] {
		t.Fatalf("catalogue ids = %v", ids)
	}
	code, wl := c.do("POST", "/api/workloads", tok, map[string]any{
		"name": "web", "kind": "game", "template_id": "node-app",
	})
	if code != 201 {
		t.Fatalf("template create over HTTP = %d (%v)", code, wl)
	}
	if wl["driver"] != "mock" || wl["image"] != "node:22-alpine" || wl["template_id"] != "node-app" {
		t.Fatalf("created workload = %v", wl)
	}
	ports, _ := wl["ports"].([]any)
	if len(ports) != 1 || ports[0] != float64(HostPortRangeStart) {
		t.Fatalf("created ports = %v", wl["ports"])
	}
	// Logs endpoint works for the mock driver.
	code, logs := c.do("GET", "/api/workloads/"+wl["id"].(string)+"/logs", tok, nil)
	if code != 200 || logs["logs"] == nil {
		t.Fatalf("logs = %d %v", code, logs)
	}
}
