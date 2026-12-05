package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"scp/api/internal/agent"
)

// TestFakeDockerAgentClientLifecycle drives the fake with the REAL
// agent DockerClient (the exact client the node agent ships) through
// the full lifecycle: pull, create, start, list shows running, logs,
// stop, delete — plus Docker-shaped errors for unknown containers.
func TestFakeDockerAgentClientLifecycle(t *testing.T) {
	f := newServer()
	ts := httptest.NewServer(f.handler())
	defer ts.Close()

	c := agent.NewDockerClient(ts.URL)

	if err := c.PullImage("itzg/minecraft-server:latest"); err != nil {
		t.Fatalf("pull: %v", err)
	}
	if got := f.Pulled(); len(got) != 1 || got[0] != "itzg/minecraft-server:latest" {
		t.Fatalf("pulled = %v", got)
	}

	id, err := c.CreateContainer(agent.ContainerSpec{
		Name: "scp-w1", Image: "itzg/minecraft-server:latest",
		Env:        map[string]string{"EULA": "TRUE"},
		Ports:      []agent.PortPair{{ContainerPort: 25565, HostPort: 20000}},
		CPUPercent: 50, RAMMB: 512,
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if id == "" || f.Count() != 1 {
		t.Fatalf("created id=%q count=%d", id, f.Count())
	}
	if st := f.States()[id]; st != "created" {
		t.Fatalf("state after create = %q, want created", st)
	}

	if err := c.StartContainer(id); err != nil {
		t.Fatalf("start: %v", err)
	}
	list, err := c.ListContainers()
	if err != nil || len(list) != 1 || list[0].State != "running" || list[0].Image != "itzg/minecraft-server:latest" {
		t.Fatalf("list after start = %+v, %v; want one running container", list, err)
	}

	logs, err := c.Logs(id, 10)
	if err != nil || !strings.Contains(logs, "boot ok") || !strings.Contains(logs, "itzg/minecraft-server") {
		t.Fatalf("logs = %q, %v", logs, err)
	}

	if err := c.StopContainer(id); err != nil {
		t.Fatalf("stop: %v", err)
	}
	list, err = c.ListContainers()
	if err != nil || len(list) != 1 || list[0].State != "exited" {
		t.Fatalf("list after stop = %+v, %v; want one exited container", list, err)
	}

	if err := c.RemoveContainer(id); err != nil {
		t.Fatalf("remove: %v", err)
	}
	list, err = c.ListContainers()
	if err != nil || len(list) != 0 || f.Count() != 0 {
		t.Fatalf("list after remove = %+v (count %d), want empty", list, f.Count())
	}

	// Unknown container: Docker's {"message": ...} error surfaces
	// through the client with the daemon's text.
	if err := c.StartContainer("nope"); err == nil || !strings.Contains(err.Error(), "No such container") {
		t.Fatalf("start unknown err = %v, want 'No such container'", err)
	}
	// Unknown route: also a Docker-shaped 404.
	resp, err := http.Get(ts.URL + "/nope")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 404 {
		t.Fatalf("unknown route status = %d, want 404", resp.StatusCode)
	}
}
