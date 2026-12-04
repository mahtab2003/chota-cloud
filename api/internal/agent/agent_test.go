package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"scp/api/internal/agentproto"
)

const testSecret = "agent-secret-0123456789abcdef"

// ---- Docker client vs fake Engine API ----

func TestDockerClientCreateMapsLimitsPortsEnv(t *testing.T) {
	f := newFakeDocker(t)
	c := NewDockerClient(f.URL())
	if err := c.PullImage("itzg/minecraft-server:latest"); err != nil {
		t.Fatalf("pull: %v", err)
	}
	id, err := c.CreateContainer(ContainerSpec{
		Name: "scp-w1", Image: "itzg/minecraft-server:latest",
		Env:        map[string]string{"EULA": "TRUE", "TYPE": "PAPER"},
		Ports:      []PortPair{{ContainerPort: 25565, HostPort: 20000}},
		CPUPercent: 50, RAMMB: 512,
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if id == "" || f.Count() != 1 {
		t.Fatalf("created id=%q count=%d", id, f.Count())
	}
	body := f.LastCreateBody()
	hc, _ := body["HostConfig"].(map[string]any)
	if hc["Memory"] != float64(512*1024*1024) {
		t.Fatalf("Memory = %v, want %d", hc["Memory"], 512*1024*1024)
	}
	if hc["NanoCpus"] != float64(500_000_000) {
		t.Fatalf("NanoCpus = %v, want 5e8 (50%%)", hc["NanoCpus"])
	}
	rp, _ := hc["RestartPolicy"].(map[string]any)
	if rp["Name"] != "unless-stopped" {
		t.Fatalf("RestartPolicy = %v", rp)
	}
	pb, _ := hc["PortBindings"].(map[string]any)
	bind, _ := pb["25565/tcp"].([]any)
	if len(bind) != 1 || bind[0].(map[string]any)["HostPort"] != "20000" {
		t.Fatalf("PortBindings = %v", pb)
	}
	envList, _ := body["Env"].([]any)
	joined := ""
	for _, e := range envList {
		joined += e.(string) + " "
	}
	if !strings.Contains(joined, "EULA=TRUE") || !strings.Contains(joined, "TYPE=PAPER") {
		t.Fatalf("Env = %v", body["Env"])
	}
	// Lifecycle + logs + list through the client.
	if err := c.StartContainer(id); err != nil {
		t.Fatalf("start: %v", err)
	}
	list, err := c.ListContainers()
	if err != nil || len(list) != 1 || list[0].State != "running" {
		t.Fatalf("list = %+v, %v", list, err)
	}
	logs, err := c.Logs(id, 10)
	if err != nil || !strings.Contains(logs, "boot ok") {
		t.Fatalf("logs = %q, %v", logs, err)
	}
	if err := c.StopContainer(id); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if err := c.RemoveContainer(id); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if f.Count() != 0 {
		t.Fatalf("count after remove = %d", f.Count())
	}
	// Unknown container errors surface Docker's message.
	if err := c.StartContainer("nope"); err == nil || !strings.Contains(err.Error(), "No such container") {
		t.Fatalf("start unknown err = %v", err)
	}
}

func TestDockerClientPullFailurePropagates(t *testing.T) {
	f := newFakeDocker(t)
	f.FailPull = true
	c := NewDockerClient(f.URL())
	err := c.PullImage("private/secret:latest")
	if err == nil || !strings.Contains(err.Error(), "pull access denied") {
		t.Fatalf("pull err = %v, want the daemon's message", err)
	}
	if got := f.Pulled(); len(got) != 0 {
		t.Fatalf("failed pull recorded as pulled: %v", got)
	}
}

func TestStripLogFrames(t *testing.T) {
	// One multiplexed frame: stream=1, len=5, "hello".
	framed := append([]byte{1, 0, 0, 0, 0, 0, 0, 5}, []byte("hello")...)
	if got := stripLogFrames(framed); got != "hello" {
		t.Fatalf("framed = %q, want hello", got)
	}
	if got := stripLogFrames([]byte("plain text")); got != "plain text" {
		t.Fatalf("plain = %q", got)
	}
}

// ---- Agent server: auth + lifecycle vs fake Docker ----

func newAgentServer(t *testing.T, f *fakeDocker) (*httptest.Server, *Server) {
	t.Helper()
	s := NewServer(testSecret, NewDockerClient(f.URL()))
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return ts, s
}

func agentCall(t *testing.T, method, url, secret string, body any) (int, map[string]any) {
	t.Helper()
	var rdr *strings.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = strings.NewReader(string(b))
	} else {
		rdr = strings.NewReader("")
	}
	req, err := http.NewRequest(method, url, rdr)
	if err != nil {
		t.Fatal(err)
	}
	if secret != "" {
		req.Header.Set(agentproto.SecretHeader, secret)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestAgentServerAuthRejectsBadSecret(t *testing.T) {
	f := newFakeDocker(t)
	ts, _ := newAgentServer(t, f)
	create := agentproto.CreateRequest{WorkloadID: "w1", Name: "mc", Image: "node:22-alpine", CPUPercent: 25, RAMMB: 256}
	for _, secret := range []string{"", "wrong-secret"} {
		code, out := agentCall(t, "POST", ts.URL+"/v1/workloads", secret, create)
		if code != 401 || out["error"] == nil {
			t.Fatalf("secret %q: code=%d out=%v, want 401", secret, code, out)
		}
		code, _ = agentCall(t, "DELETE", ts.URL+"/v1/workloads/abc", secret, nil)
		if code != 401 {
			t.Fatalf("delete secret %q: code=%d, want 401", secret, code)
		}
	}
	if f.Count() != 0 {
		t.Fatal("unauthenticated calls must not create containers")
	}
	// healthz is open.
	resp, err := http.Get(ts.URL + "/healthz")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("healthz = %v, %v", resp, err)
	}
}

func TestAgentServerLifecycleEndToEnd(t *testing.T) {
	f := newFakeDocker(t)
	ts, s := newAgentServer(t, f)
	code, out := agentCall(t, "POST", ts.URL+"/v1/workloads", testSecret, agentproto.CreateRequest{
		WorkloadID: "wl-1", Name: "mc-server", Image: "itzg/minecraft-server:latest",
		Env:        map[string]string{"EULA": "TRUE"},
		Ports:      []agentproto.PortBinding{{ContainerPort: 25565, HostPort: 20000}},
		CPUPercent: 50, RAMMB: 512,
	})
	if code != 201 {
		t.Fatalf("create code=%d out=%v", code, out)
	}
	pid, _ := out["provider_id"].(string)
	if !strings.HasPrefix(pid, "agent:") {
		t.Fatalf("provider_id = %q", pid)
	}
	cid := strings.TrimPrefix(pid, "agent:")
	if got := f.Pulled(); len(got) != 1 || got[0] != "itzg/minecraft-server:latest" {
		t.Fatalf("pulled = %v", got)
	}
	if s.TrackedCount() != 1 {
		t.Fatalf("tracked = %d", s.TrackedCount())
	}
	if code, _ := agentCall(t, "POST", ts.URL+"/v1/workloads/"+cid+"/start", testSecret, nil); code != 200 {
		t.Fatalf("start code=%d", code)
	}
	cpu, ram, running, err := s.Usage()
	if err != nil || running != 1 || cpu != 50 || ram != 512 {
		t.Fatalf("usage = cpu %d ram %d running %d, %v", cpu, ram, running, err)
	}
	// Logs route (raw GET for the text payload shape).
	req, _ := http.NewRequest("GET", ts.URL+"/v1/workloads/"+cid+"/logs?tail=5", nil)
	req.Header.Set(agentproto.SecretHeader, testSecret)
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("logs = %v, %v", resp, err)
	}
	var logsOut agentproto.LogsResponse
	_ = json.NewDecoder(resp.Body).Decode(&logsOut)
	resp.Body.Close()
	if !strings.Contains(logsOut.Logs, "boot ok") {
		t.Fatalf("logs = %q", logsOut.Logs)
	}
	if code, _ := agentCall(t, "POST", ts.URL+"/v1/workloads/"+cid+"/stop", testSecret, nil); code != 200 {
		t.Fatalf("stop code=%d", code)
	}
	if _, _, running, _ := s.Usage(); running != 0 {
		t.Fatalf("running after stop = %d", running)
	}
	if code, _ := agentCall(t, "DELETE", ts.URL+"/v1/workloads/"+cid, testSecret, nil); code != 200 {
		t.Fatalf("delete code=%d", code)
	}
	if f.Count() != 0 || s.TrackedCount() != 0 {
		t.Fatalf("after delete: docker %d tracked %d", f.Count(), s.TrackedCount())
	}
}

func TestAgentServerPullFailureCreatesNothing(t *testing.T) {
	f := newFakeDocker(t)
	f.FailPull = true
	ts, s := newAgentServer(t, f)
	code, out := agentCall(t, "POST", ts.URL+"/v1/workloads", testSecret, agentproto.CreateRequest{
		WorkloadID: "wl-x", Name: "x", Image: "private/nope:latest", CPUPercent: 25, RAMMB: 256,
	})
	if code == 201 || out["error"] == nil || !strings.Contains(out["error"].(string), "pull access denied") {
		t.Fatalf("code=%d out=%v, want the pull error propagated", code, out)
	}
	if f.Count() != 0 || s.TrackedCount() != 0 {
		t.Fatalf("pull failure left docker %d tracked %d", f.Count(), s.TrackedCount())
	}
}

// ---- Heartbeat sender ----

func TestHeartbeatSenderLoop(t *testing.T) {
	var mu sync.Mutex
	var beats []map[string]any
	var secrets []string
	panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/nodes/node-1/heartbeat" {
			http.NotFound(w, r)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		beats = append(beats, body)
		secrets = append(secrets, r.Header.Get(agentproto.SecretHeader))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"online"}`))
	}))
	defer panel.Close()

	hb := &HeartbeatSender{
		PanelURL: panel.URL, NodeID: "node-1", Secret: testSecret,
		Interval: 10 * time.Millisecond,
		Usage:    func() (int, int, int, error) { return 50, 512, 1, nil },
	}
	// Wrong secret is rejected by a real panel; here assert SendOnce
	// surfaces a non-2xx as an error using a rejecting server.
	bad := &HeartbeatSender{PanelURL: panel.URL, NodeID: "node-1", Secret: testSecret, Interval: time.Hour}
	_ = bad // payload assertions below cover the contract

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { hb.Run(ctx, func(error) {}); close(done) }()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(beats)
		mu.Unlock()
		if n >= 2 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-done
	mu.Lock()
	defer mu.Unlock()
	if len(beats) < 2 {
		t.Fatalf("sender loop produced %d beats, want >= 2", len(beats))
	}
	b := beats[0]
	if b["used_cpu_percent"] != float64(50) || b["used_ram_mb"] != float64(512) || b["running_count"] != float64(1) {
		t.Fatalf("beat payload = %v", b)
	}
	if secrets[0] != testSecret {
		t.Fatalf("beat secret header = %q", secrets[0])
	}
}

func TestHeartbeatSendOnceErrorSurfaces(t *testing.T) {
	panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
	}))
	defer panel.Close()
	hb := &HeartbeatSender{PanelURL: panel.URL, NodeID: "n1", Secret: "wrong"}
	if err := hb.SendOnce(context.Background()); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("SendOnce err = %v, want the 401 surfaced", err)
	}
}
