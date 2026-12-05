package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"scp/api/internal/agentproto"
	"scp/api/internal/scp"
)

const stubAgentSecret = "seeddemo-test-agent-secret-0123456789"

// stubAgent is a minimal agentproto lifecycle server: just enough of
// the panel->agent contract (create/start/stop/delete/logs, secret
// auth) for the seeder's game workloads to land on driver=agent.
type stubAgent struct {
	mu   sync.Mutex
	seq  int
	live map[string]bool
}

func (a *stubAgent) handler() http.Handler {
	mux := http.NewServeMux()
	auth := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get(agentproto.SecretHeader) != stubAgentSecret {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(401)
				_ = json.NewEncoder(w).Encode(agentproto.ErrorResponse{Error: "unauthorized: bad node secret"})
				return
			}
			next(w, r)
		}
	}
	mux.HandleFunc("POST /v1/workloads", auth(func(w http.ResponseWriter, r *http.Request) {
		var req agentproto.CreateRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.WorkloadID == "" {
			w.WriteHeader(400)
			return
		}
		a.mu.Lock()
		a.seq++
		id := fmt.Sprintf("stubcontainer%04d", a.seq)
		if a.live == nil {
			a.live = map[string]bool{}
		}
		a.live[id] = true
		a.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(201)
		_ = json.NewEncoder(w).Encode(agentproto.CreateResponse{ProviderID: "agent:" + id})
	}))
	lifecycle := func(status string) http.HandlerFunc {
		return auth(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"status": status})
		})
	}
	mux.HandleFunc("POST /v1/workloads/{id}/start", lifecycle("started"))
	mux.HandleFunc("POST /v1/workloads/{id}/stop", lifecycle("stopped"))
	mux.HandleFunc("DELETE /v1/workloads/{id}", auth(func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		delete(a.live, r.PathValue("id"))
		a.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "deleted"})
	}))
	mux.HandleFunc("GET /v1/workloads/{id}/logs", auth(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(agentproto.LogsResponse{Logs: "stub agent logs"})
	}))
	// Backups: the seeder never creates game backups, but the agent
	// contract includes them; answer with a plain 404-shaped error.
	mux.HandleFunc("POST /v1/workloads/{id}/backups", auth(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(404)
		_ = json.NewEncoder(w).Encode(agentproto.ErrorResponse{Error: "stub agent: no backups"})
	}))
	return mux
}

func TestSeedDemoAgainstStubAgent(t *testing.T) {
	stub := &stubAgent{}
	ts := httptest.NewServer(stub.handler())
	defer ts.Close()

	t.Setenv("SCP_DB_DRIVER", "sqlite")
	t.Setenv("SCP_DEMO_AGENT_ENDPOINT", ts.URL)
	t.Setenv("SCP_DEMO_AGENT_SECRET", stubAgentSecret)
	t.Setenv("SCP_CLAIM_SECRET", "seeddemo-test-claim-secret")

	dbPath := filepath.Join(t.TempDir(), "seed.db")
	if err := run(dbPath); err != nil {
		t.Fatalf("run: %v", err)
	}

	// Reopen the seeded DB and verify through the service read paths.
	store, err := scp.NewStore(dbPath)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer store.Close()
	svc := scp.NewService(store, scp.NewMockProvisioner(), scp.RealClock{})

	_, rows, err := svc.AdminOverview()
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	byName := map[string]scp.AdminAccountRow{}
	for _, r := range rows {
		byName[r.Username] = r
	}
	for _, name := range []string{"admin", "demo-admin", "demo-user", "plus-user", "premium-user", "suspended-user", "pastdue-user", "newbie-user"} {
		if _, ok := byName[name]; !ok {
			t.Fatalf("account %q missing; have %v", name, keys(byName))
		}
	}
	if byName["demo-admin"].Role != "admin" || byName["admin"].Role != "admin" {
		t.Fatalf("admin roles wrong: demo-admin=%q admin=%q", byName["demo-admin"].Role, byName["admin"].Role)
	}
	if byName["demo-user"].Role != "user" {
		t.Fatalf("demo-user role = %q", byName["demo-user"].Role)
	}
	if byName["plus-user"].Tier != "plus" {
		t.Fatalf("plus-user tier = %q, want plus (active membership)", byName["plus-user"].Tier)
	}
	if byName["premium-user"].Tier != "premium" {
		t.Fatalf("premium-user tier = %q, want premium", byName["premium-user"].Tier)
	}
	demoID := byName["demo-user"].ID
	for cur, want := range map[string]int64{"tokens": 0, "credits": 0, "funds": 0} {
		_ = want
		bal, err := svc.Balance(demoID, cur)
		if err != nil || bal <= 0 {
			t.Fatalf("demo-user %s balance = %d (err %v), want > 0", cur, bal, err)
		}
	}

	// Workload states across the platform.
	stats, _, err := svc.AdminOverview()
	if err != nil {
		t.Fatal(err)
	}
	byState := stats.WorkloadsByState
	if byState["queued"] != 1 {
		t.Fatalf("queued workloads = %d, want 1 (by state: %v)", byState["queued"], byState)
	}
	if byState["parked"] != 1 {
		t.Fatalf("parked workloads = %d, want 1 (by state: %v)", byState["parked"], byState)
	}
	if byState["running"] < 2 {
		t.Fatalf("running workloads = %d, want >= 2 (by state: %v)", byState["running"], byState)
	}

	// At least one workload on the agent driver + the demo node, and
	// the paid workload past due.
	nodes, err := svc.ListNodes()
	if err != nil || len(nodes) != 1 {
		t.Fatalf("nodes = %v, %v; want exactly the demo node", nodes, err)
	}
	nodeID := nodes[0].ID
	agentWorkloads := 0
	for _, name := range []string{"demo-user", "plus-user", "premium-user", "suspended-user", "pastdue-user"} {
		ws, err := svc.ListWorkloads(byName[name].ID)
		if err != nil {
			t.Fatalf("workloads for %s: %v", name, err)
		}
		for _, w := range ws {
			if w.Driver == "agent" && w.NodeID == nodeID {
				agentWorkloads++
			}
			if name == "pastdue-user" {
				if !w.Paid || w.BillingState != "past_due" {
					t.Fatalf("pastdue workload = paid %v billing %q, want paid past_due", w.Paid, w.BillingState)
				}
			}
		}
	}
	if agentWorkloads == 0 {
		t.Fatal("no workload landed on the demo agent node")
	}

	// Tickets cover the statuses.
	adminAcct, err := svc.AccountByID(byName["demo-admin"].ID)
	if err != nil {
		t.Fatal(err)
	}
	tickets, err := svc.AdminListTickets(adminAcct, "")
	if err != nil {
		t.Fatal(err)
	}
	tkStatus := map[string]int{}
	appeals := 0
	for _, tk := range tickets {
		tkStatus[tk.Status]++
		if tk.Category == "suspension_appeal" && tk.StandingEntryID > 0 {
			appeals++
		}
	}
	for _, st := range []string{"open", "awaiting_staff", "awaiting_user", "resolved", "closed"} {
		if tkStatus[st] < 1 {
			t.Fatalf("no ticket with status %q (have %v)", st, tkStatus)
		}
	}
	if appeals != 1 {
		t.Fatalf("appeal tickets linked to a standing entry = %d, want 1", appeals)
	}

	// suspended-user is actively suspended at the end of the seed.
	sus, err := svc.ActiveSuspension(byName["suspended-user"].ID)
	if err != nil || sus == nil {
		t.Fatalf("suspended-user active suspension = %v (err %v), want an active suspension", sus, err)
	}
	standing, err := svc.StandingFor(byName["suspended-user"].ID, 50)
	if err != nil || len(standing) == 0 {
		t.Fatalf("suspended-user standing entries = %v (err %v)", standing, err)
	}

	// Providers: the seeded fake one plus the signed demo one.
	providers, err := svc.ListProviders()
	if err != nil {
		t.Fatal(err)
	}
	provIDs := map[string]bool{}
	for _, p := range providers {
		provIDs[p.ID] = true
	}
	if !provIDs["fake-link"] || !provIDs["linkdemo-signed"] {
		t.Fatalf("providers = %v, want fake-link and linkdemo-signed", provIDs)
	}

	// Fresh-DB guard: a second run must refuse.
	if err := run(dbPath); err == nil || !strings.Contains(err.Error(), "not fresh") {
		t.Fatalf("second run err = %v, want a fresh-db refusal", err)
	}
}

func keys(m map[string]scp.AdminAccountRow) []string {
	out := []string{}
	for k := range m {
		out = append(out, k)
	}
	return out
}
