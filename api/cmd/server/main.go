package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"time"

	"scp/api/internal/scp"
)

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	dbPath := env("SCP_DB", "./scp.db")
	addr := env("SCP_ADDR", ":8080")
	// Dev-only seeded admin. In production set SCP_ADMIN_PASSWORD and rotate.
	adminPassword := env("SCP_ADMIN_PASSWORD", "admin-dev-password")

	// SCP_DB_DRIVER: sqlite (default; SCP_DB is a file path) or postgres
	// (SCP_DB is a lib/pq DSN). Phase 2 added the Postgres driver.
	store, err := scp.NewStoreWithDriver(env("SCP_DB_DRIVER", "sqlite"), dbPath)
	if err != nil {
		log.Fatalf("store: %v", err)
	}
	defer store.Close()

	svc := scp.NewService(store, scp.NewMockProvisioner(), scp.RealClock{})
	// Phase 6: HMAC key for claim-link tokens and provider payloads
	// (Discord boost bot, fake payment provider). Dev default exists
	// so the panel runs locally; production MUST set a real secret —
	// claims verified under the dev key are test claims.
	if secret := os.Getenv("SCP_CLAIM_SECRET"); secret != "" {
		svc.ClaimSecret = secret
		svc.Payments = scp.FakePaymentProvider{Secret: secret}
	}

	// Background lifecycle worker: the Phase 2 suspension restorer is
	// one pass of it; Phase 5 adds Runtime settlement/grace, limbo
	// transitions and start-queue release (see worker.go). The lazy
	// restore-on-authenticate backstop from Phase 1 still exists.
	go scp.NewWorker(svc, 30*time.Second).Run(context.Background())

	// Seed admin if absent (documented in README; dev only).
	if _, err := svc.CreateAccount("admin", adminPassword, "admin"); err != nil && err != scp.ErrDuplicateUsername {
		log.Fatalf("seed admin: %v", err)
	}

	srv := scp.NewServer(svc)

	// Optionally serve the built frontend (web/dist) alongside the API.
	mux := http.NewServeMux()
	mux.Handle("/api/", srv)
	mux.Handle("/healthz", srv)
	if dir := os.Getenv("SCP_WEB_DIR"); dir != "" {
		mux.Handle("/", http.FileServer(http.Dir(dir)))
	} else {
		mux.Handle("/", srv)
	}

	log.Printf("single-cloud-platform api listening on %s (db driver=%s, default provisioner=mock, proxmox via node registry)", addr, store.Driver())
	log.Fatal(http.ListenAndServe(addr, mux))
}
