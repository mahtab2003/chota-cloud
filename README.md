# Single Cloud Platform

One brand, one account, one panel, one shared resource pool, one wallet —
game/app servers, LXC containers and KVM VMs in a single panel, modelled on
the Zaleris / plugged.host / switched.cloud study (Plan v2).

**Status: Phase 0 + Phase 1 built and tested.** See
[`docs/PHASE0-1-REPORT.md`](docs/PHASE0-1-REPORT.md) for exact test evidence,
what is real vs simulated, and honest limits.

## Owner decisions baked in (DECIDED, Plan v2)

- Starter pool per account: **1 core CPU (100%), 1 GB RAM (1024 MB), 10 GB disk (10240 MB)**
- Discord link: **+1 GB RAM** while linked
- Discord boost reward: **500 Tokens** (ledger size used by admin grants)
- **No surveys anywhere** — earning is sponsored links + ad banners + Discord (Phase 5; not in Phase 1)
- Limit-crossing / suspicious activity: **automatic 1-hour suspension** of all
  the account's workloads, with audit + standing entries and automatic restore

## Layout

```
api/   Go backend (module scp/api) — accounts, pool, workloads, ledgers,
       enforcement, audit. SQLite dev store behind a repository layer;
       PostgreSQL is the production target.
web/   React + TypeScript (Vite) panel — dark-first design system,
       responsive shell, live pool meters in the sidebar.
docs/  Phase reports and QA screenshots (docs/qa/).
docker-compose.yml  Production-shaped stack (db + api + web).
```

## Run it (dev)

Prereqs: Go 1.24+, Node 24+.

```bash
# API (terminal 1)
cd api
go run ./cmd/server            # listens on :8080, creates ./scp.db
# env: SCP_ADDR, SCP_DB, SCP_ADMIN_PASSWORD, SCP_WEB_DIR (serve web/dist)

# Web (terminal 2)
cd web
npm install
npm run dev                    # http://localhost:5173, proxies /api -> :8080
```

Seeded admin (DEV ONLY): username `admin`, password `admin-dev-password`
(override with `SCP_ADMIN_PASSWORD`). Change it before any real deployment.

## Auth model

Opaque session tokens: the raw token is returned once at register/login and
sent as `Authorization: Bearer <token>`; only its SHA-256 hash is stored.
Passwords are hashed with **argon2id**. Sessions expire after 7 days and are
revoked on logout.

## Provisioning

Workloads go through the `Provisioner` driver interface
(`api/internal/scp/provisioner.go`). Phase 1 ships a working in-memory
**mock driver** (real call recording, used by the tests). Real drivers —
Proxmox VE (LXC/KVM) and a Docker node agent (game/app) — are Phase 2+ and
implement the same interface. VMs reserve **2×** from the pool.

## Tests

```bash
cd api && go test ./...                 # Go unit + httptest integration + break-it
cd api && go test -race -run Concurrent ./internal/scp/
cd web && npm test                      # Vitest component tests
cd web && npm run build                 # production build (tsc + vite)
```

## Production shape (not boot-tested in the build VM)

```bash
docker compose up --build   # web on :8080, api internal, postgres volume
```
