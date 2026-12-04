// Command agent is the Single Cloud Platform node agent (Phase 3). It
// runs on a game/app workload node: it serves the lifecycle API the
// panel pushes to (agentproto), executes it against the local Docker
// Engine API, and pushes heartbeats to the panel's node registry.
//
// Required env:
//
//	SCP_PANEL_URL    panel base URL, e.g. http://panel.internal:8080
//	SCP_NODE_ID      this node's registry id (from POST /api/admin/nodes)
//	SCP_AGENT_SECRET the per-node secret from registration (both ways)
//
// Optional env:
//
//	SCP_DOCKER_URL   Docker Engine API base (default http://127.0.0.1:2375)
//	SCP_AGENT_ADDR   listen address (default :9100)
//	SCP_HEARTBEAT_INTERVAL  e.g. 20s (default 20s)
package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"scp/api/internal/agent"
)

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	panelURL := env("SCP_PANEL_URL", "")
	nodeID := env("SCP_NODE_ID", "")
	secret := env("SCP_AGENT_SECRET", "")
	if panelURL == "" || nodeID == "" || secret == "" {
		log.Fatal("agent: SCP_PANEL_URL, SCP_NODE_ID and SCP_AGENT_SECRET are required")
	}
	interval, err := time.ParseDuration(env("SCP_HEARTBEAT_INTERVAL", "20s"))
	if err != nil {
		log.Fatalf("agent: bad SCP_HEARTBEAT_INTERVAL: %v", err)
	}

	docker := agent.NewDockerClient(env("SCP_DOCKER_URL", "http://127.0.0.1:2375"))
	srv := agent.NewServer(secret, docker)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	hb := &agent.HeartbeatSender{
		PanelURL: panelURL, NodeID: nodeID, Secret: secret,
		Interval: interval, Usage: srv.Usage,
	}
	go hb.Run(ctx, func(err error) { log.Printf("agent: heartbeat: %v", err) })

	addr := env("SCP_AGENT_ADDR", ":9100")
	httpSrv := &http.Server{Addr: addr, Handler: srv.Handler()}
	go func() {
		<-ctx.Done()
		_ = httpSrv.Close()
	}()
	log.Printf("scp node agent listening on %s (panel %s, node %s, docker %s)", addr, panelURL, nodeID, docker.BaseURL)
	log.Fatal(httpSrv.ListenAndServe())
}
