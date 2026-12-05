package agent

import (
	"strings"
	"testing"

	"scp/api/internal/agentproto"
)

// Altare Part B: the Docker create payload must carry the strict
// HostConfig caps — Memory, MemorySwap == Memory (no swap beyond
// RAM), NanoCpus exact, proportional CpuShares, PidsLimit and
// no-new-privileges.
func TestStrictHostConfigPayload(t *testing.T) {
	f := newFakeDocker(t)
	c := NewDockerClient(f.URL())
	id, err := c.CreateContainer(ContainerSpec{
		Name: "scp-w1", Image: "itzg/minecraft-server:latest",
		CPUPercent: 150, RAMMB: 768, PidsLimit: 256,
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	hc, _ := f.LastCreateBody()["HostConfig"].(map[string]any)
	mem := int64(768) * 1024 * 1024
	if hc["Memory"] != float64(mem) {
		t.Fatalf("Memory = %v, want %d", hc["Memory"], mem)
	}
	if hc["MemorySwap"] != float64(mem) {
		t.Fatalf("MemorySwap = %v, want == Memory %d (no swap beyond RAM)", hc["MemorySwap"], mem)
	}
	if hc["NanoCpus"] != float64(1_500_000_000) {
		t.Fatalf("NanoCpus = %v, want 1.5e9 (150%%)", hc["NanoCpus"])
	}
	if hc["CpuShares"] != float64(1536) {
		t.Fatalf("CpuShares = %v, want 1536 (150%% of 1024)", hc["CpuShares"])
	}
	if hc["PidsLimit"] != float64(256) {
		t.Fatalf("PidsLimit = %v, want 256", hc["PidsLimit"])
	}
	opts, _ := hc["SecurityOpt"].([]any)
	joined := ""
	for _, o := range opts {
		joined += o.(string) + " "
	}
	if !strings.Contains(joined, "no-new-privileges") {
		t.Fatalf("SecurityOpt = %v, want no-new-privileges", hc["SecurityOpt"])
	}
	// Inspect reads the same caps back.
	lim, err := c.InspectLimits(id)
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	if lim.CPUPercent != 150 || lim.RAMMB != 768 || lim.MemorySwapMB != 768 || lim.PidsLimit != 256 {
		t.Fatalf("inspect = %+v, want 150%%/768MB/swap 768/pids 256", lim)
	}
	// UpdateLimits moves the caps and inspect follows.
	if err := c.UpdateLimits(id, 50, 256, 128); err != nil {
		t.Fatalf("update: %v", err)
	}
	lim, err = c.InspectLimits(id)
	if err != nil {
		t.Fatalf("inspect after update: %v", err)
	}
	if lim.CPUPercent != 50 || lim.RAMMB != 256 || lim.MemorySwapMB != 256 || lim.PidsLimit != 128 {
		t.Fatalf("inspect after update = %+v, want 50%%/256MB/swap 256/pids 128", lim)
	}
}

// Altare Part B: when Docker reports different caps than the spec
// after create (drift), the agent removes the container and fails
// the create — nothing over-limit is left behind.
func TestAgentCreateRemovesContainerOnLimitDrift(t *testing.T) {
	f := newFakeDocker(t)
	f.TamperMemoryOnInspect = true // inspect reports 2x Memory
	ts, _ := newAgentServer(t, f)
	code, out := agentCall(t, "POST", ts.URL+"/v1/workloads", testSecret, agentproto.CreateRequest{
		WorkloadID: "w-drift", Name: "mc", Image: "node:22-alpine",
		CPUPercent: 50, RAMMB: 512, PidsLimit: 512,
	})
	if code != 502 {
		t.Fatalf("create with drifted inspect = %d (%v), want 502", code, out)
	}
	if !strings.Contains(out["error"].(string), "limit drift") {
		t.Fatalf("error = %v, want a limit drift message", out)
	}
	if f.Count() != 0 {
		t.Fatalf("drifted container must be removed, count = %d", f.Count())
	}
}

// Altare Part B: the limits endpoints round-trip through the agent
// server (panel read-back + compliance correction path).
func TestAgentLimitsEndpoints(t *testing.T) {
	f := newFakeDocker(t)
	ts, _ := newAgentServer(t, f)
	code, out := agentCall(t, "POST", ts.URL+"/v1/workloads", testSecret, agentproto.CreateRequest{
		WorkloadID: "w-limits", Name: "app", Image: "node:22-alpine",
		CPUPercent: 100, RAMMB: 1024, PidsLimit: 512,
	})
	if code != 201 {
		t.Fatalf("create = %d (%v)", code, out)
	}
	pid, _ := out["provider_id"].(string)
	cid := strings.TrimPrefix(pid, "agent:")
	code, out = agentCall(t, "GET", ts.URL+"/v1/workloads/"+cid+"/limits", testSecret, nil)
	if code != 200 {
		t.Fatalf("get limits = %d (%v)", code, out)
	}
	if out["cpu_percent"] != float64(100) || out["ram_mb"] != float64(1024) ||
		out["memory_swap_mb"] != float64(1024) || out["pids_limit"] != float64(512) {
		t.Fatalf("limits = %v, want 100/1024/1024/512", out)
	}
	code, out = agentCall(t, "POST", ts.URL+"/v1/workloads/"+cid+"/limits", testSecret, agentproto.LimitsRequest{
		CPUPercent: 25, RAMMB: 256, PidsLimit: 64,
	})
	if code != 200 {
		t.Fatalf("set limits = %d (%v)", code, out)
	}
	code, out = agentCall(t, "GET", ts.URL+"/v1/workloads/"+cid+"/limits", testSecret, nil)
	if code != 200 || out["cpu_percent"] != float64(25) || out["ram_mb"] != float64(256) || out["pids_limit"] != float64(64) {
		t.Fatalf("limits after set = %d %v, want 25/256/64", code, out)
	}
	// The limits endpoints are secret-authenticated like the rest.
	if code, _ := agentCall(t, "GET", ts.URL+"/v1/workloads/"+cid+"/limits", "wrong-secret", nil); code != 401 {
		t.Fatalf("limits with bad secret = %d, want 401", code)
	}
}
