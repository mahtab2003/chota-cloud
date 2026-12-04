package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"scp/api/internal/agentproto"
)

// HeartbeatSender pushes usage reports to the panel's Phase 2 node
// registry endpoint (POST /api/nodes/{id}/heartbeat, X-Node-Secret).
// The panel derives online/offline from heartbeat age (90 s window),
// so the default interval is 20 s.
type HeartbeatSender struct {
	PanelURL string // panel base URL, e.g. http://panel:8080
	NodeID   string
	Secret   string
	Interval time.Duration
	Usage    func() (usedCPU, usedRAMMB, running int, err error)
	HTTP     *http.Client
}

func (h *HeartbeatSender) http() *http.Client {
	if h.HTTP != nil {
		return h.HTTP
	}
	return &http.Client{Timeout: 10 * time.Second}
}

// SendOnce computes usage and posts one heartbeat.
func (h *HeartbeatSender) SendOnce(ctx context.Context) error {
	usedCPU, usedRAM, running := 0, 0, 0
	if h.Usage != nil {
		var err error
		usedCPU, usedRAM, running, err = h.Usage()
		if err != nil {
			return fmt.Errorf("heartbeat usage: %w", err)
		}
	}
	body, _ := json.Marshal(map[string]int{
		"used_cpu_percent": usedCPU,
		"used_ram_mb":      usedRAM,
		"used_disk_mb":     0, // Docker's API gives no per-container disk usage cheaply; reported as 0 in Phase 3.
		"running_count":    running,
	})
	url := strings.TrimRight(h.PanelURL, "/") + "/api/nodes/" + h.NodeID + "/heartbeat"
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(agentproto.SecretHeader, h.Secret)
	resp, err := h.http().Do(req)
	if err != nil {
		return fmt.Errorf("heartbeat: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("heartbeat: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return nil
}

// Run sends a heartbeat immediately, then on the interval until ctx is
// cancelled. Send errors are returned to the optional OnError hook and
// the loop keeps going — a panel outage must not kill the agent.
func (h *HeartbeatSender) Run(ctx context.Context, onError func(error)) {
	interval := h.Interval
	if interval <= 0 {
		interval = 20 * time.Second
	}
	send := func() {
		if err := h.SendOnce(ctx); err != nil && onError != nil {
			onError(err)
		}
	}
	send()
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			send()
		}
	}
}
