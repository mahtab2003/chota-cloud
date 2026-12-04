package main

import (
	"log"
	"net/http"
	"os"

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

	store, err := scp.NewStore(dbPath)
	if err != nil {
		log.Fatalf("store: %v", err)
	}
	defer store.Close()

	svc := scp.NewService(store, scp.NewMockProvisioner(), scp.RealClock{})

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

	log.Printf("single-cloud-platform api listening on %s (db=%s, provisioner=mock)", addr, dbPath)
	log.Fatal(http.ListenAndServe(addr, mux))
}
