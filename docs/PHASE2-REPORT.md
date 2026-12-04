# Phase 2 — Build & Test Report

Built 2026-12-04 in this VM, continuing from Phase 0+1 (69cd6ce). Every
result below is from a command actually run here. Nothing is claimed
without a run behind it; fake vs real is labelled throughout.

> **Numbering note:** this "Phase 2" is the Phase 0-1 report's *Next*
> list (Proxmox LXC driver, Postgres driver, background restorer, node
> telemetry). Plan v2 §15 numbers its phases differently (its Phase 2 is
> game/app workloads, its Phase 4 is containers/VMs) — the scope built
> here is the one the Phase 0-1 report promised next.

## What was built

### 1. Real Proxmox VE driver for LXC (against a fake node — see Limits)
`api/internal/scp/proxmox.go` — a real HTTP driver for the Proxmox API
(`/api2/json`), implementing the existing `Provisioner` interface:
- **Auth, both forms:** API token (`Authorization: PVEAPIToken=...`) and
  username/password ticket auth (ticket cookie + CSRFPreventionToken on
  writes, ticket cached ~1 h).
- **Create:** `GET /cluster/nextid` → `POST /nodes/{node}/lxc` with the
  workload reservation mapped to Proxmox units (CPU % → cores, ceil;
  RAM MB direct; disk MB → rootfs GB, ceil; unprivileged, dhcp net0) →
  waits for the create task. **If the task fails on the node, the driver
  deletes the half-created container before returning the error.**
- **Start/Stop** via `status/start|stop` with task waiting; node task
  failures propagate with the node's own exit status in the error.
- **Delete** stops a running container first (Proxmox refuses otherwise).
- **Config read-back** (`GET .../config`) and **status mapping**
  (`status/current` → running/stopped).
- Errors surface the node's HTTP status + message; nothing is swallowed.

### 2. Driver routing in the service
Containers route to Proxmox **automatically when an online Proxmox node
is registered** (most free RAM wins); otherwise they use the mock driver
(the Phase 1 default). The create API accepts `driver`: `""` auto,
`"mock"` forced, `"proxmox"` forced (containers only; an explicit
proxmox request with no online node is a 400, and proxmox for a VM is
rejected — KVM is a later phase). Workloads persist `driver` + `node_id`;
start/stop/delete route back to the owning driver. A failed Proxmox
create persists nothing, so the pool reservation is never taken
(rollback), verified by test.

### 3. Postgres driver for the Store layer
`NewStoreWithDriver("sqlite"|"postgres", dsn)` (env `SCP_DB_DRIVER` /
`SCP_DB` in the server). All service SQL now goes through store helpers
that rebind `?` → `$n` on Postgres; inserts use `RETURNING id` on
Postgres (lib/pq has no LastInsertId); DDL differs only in the
auto-increment spelling (`BIGSERIAL` vs `AUTOINCREMENT`); unique
violations are recognised in both dialects. SQLite behaviour is
unchanged and the whole Phase 1 suite still runs on it.

### 4. Background suspension restorer
`Restorer` (30 s tick in the server binary) calls
`RestoreExpiredSuspensions()`, which lifts every expired suspension
across all accounts — workloads → stopped, standing + audit entries —
with no user request involved. The Phase 1 lazy restore remains as a
backstop. `Tick()` is directly testable on the fake clock.

### 5. Node registry & telemetry
`nodes` table + admin API: `POST /api/admin/nodes` (driver mock/proxmox,
endpoint, Proxmox node name, API token, capacity) returns a per-node
**heartbeat secret exactly once** (only its SHA-256 hash is stored).
`POST /api/nodes/{id}/heartbeat` (header `X-Node-Secret`, no user
session) records used CPU/RAM/disk + running count. `GET
/api/admin/nodes` returns the read model with **status derived from
heartbeat age** (online ≤ 90 s). The Proxmox API token is never
serialised in API responses (asserted by test).

### 6. Panel
- Admin-only **Nodes** page: fleet cards with status/driver badges,
  capacity-vs-usage meters, last-heartbeat time; bottom nav gains the
  entry on mobile for admins.
- Workload create form: **Engine selector** for containers (Auto /
  Mock / Proxmox LXC); workload cards show an **engine badge**
  (Proxmox LXC / Mock driver) + provider id.
- Design system unchanged (Phase 0 tokens/components reused).

## Test evidence (exact commands, as run)

### Go — full suite
- `cd api && go test -count=1 ./...` → **34 PASS, 0 FAIL, 1 SKIP**
  (35 tests total). Phase 1's 17 are all still green.
- The 1 SKIP is `TestPostgresRealIntegration`, gated on
  `SCP_TEST_PG_DSN` — and it was **run for real** (below), making the
  effective result **35/35 PASS** when a Postgres server is provided.
- `go vet ./...` clean, `gofmt -l .` clean.
- `go test -race ./...` → **ok (26.4 s), no races** — includes the new
  concurrent-Proxmox-create race test (8 goroutines racing for the whole
  pool against the fake node: exactly 1 winner, exactly 1 CT on the node).

New tests (18 added: 17 pass + 1 env-gated):
- **Proxmox driver vs fake API (5):** full lifecycle with config
  read-back matching the reservation mapping (150% → 2 cores, 512 MB,
  10240 MB → rootfs `local-lvm:10`); ticket-auth flow incl. CSRF on
  writes; auth failure (401 surfaced; wrong ticket password rejected);
  node start-task error propagates with its exit status; create-task
  failure → driver deletes the half-created CT (fake holds 0 CTs).
- **Routing (4):** auto-route to Proxmox when a node is online (create/
  start/delete all land on the fake; provider id `pve:...`); explicit
  mock wins over an online node; explicit proxmox + VM rejected;
  explicit proxmox with no online node fails while auto falls back to
  mock; **create-failure rollback** (error, 0 workloads persisted, pool
  0/0/0 used, 0 CTs on the node).
- **Nodes/telemetry (2, service + HTTP):** registration validation +
  duplicate name; heartbeat wrong secret → 401/ErrUnauthorized and
  changes nothing; correct secret → online with usage read model;
  clock advanced past 90 s → offline (derived, not stored); HTTP:
  non-admin 403 on register/list, secret issued once, token never
  leaked in responses.
- **Restorer (2):** fake-clock Tick before expiry lifts 0; after +61 min
  lifts 1 with standing entry, second Tick is a no-op; the real `Run`
  loop (5 ms ticker + fake clock advanced 2 h) lifts without any user
  request.
- **Postgres (3 + 1 gated):** placeholder rebinding; `insertID` emits
  `... RETURNING id` (sqlmock); migration emits `BIGSERIAL` DDL
  (sqlmock). **Real integration (gated): PASS** — see below.

### Real Postgres run (how, exactly)
This VM has no system Postgres and `initdb` refuses to run as root, so:
the `embedded-postgres` Go library's real Postgres binaries were
downloaded (network works via the module proxy), and a small runner was
executed **as user `nobody`** (`runuser -u nobody`, HOME=/tmp/pghome)
serving on port 15433. Then:
- `SCP_TEST_PG_DSN='host=localhost port=15433 user=postgres password=postgres dbname=postgres sslmode=disable' go test -v -run TestPostgresRealIntegration ./internal/scp/` → **PASS (1.12 s)**:
  real migrations on Postgres, account + starter pool, ledger grant with
  `RETURNING id` + idempotent replay (balance stays 500), workload
  create/start, node register + heartbeat, and the Postgres-dialect
  unique-violation correctly mapped to "username taken".
- **Live server smoke on Postgres:** the real binary booted with
  `SCP_DB_DRIVER=postgres` against that server; curl verified
  healthz, register, pool = 100/1024/10240, and workload creation
  (response includes the new `driver` field).

### Live smoke (SQLite, real binary, curl)
Admin login → register Proxmox + mock nodes (201, secret returned once)
→ heartbeat with the secret → node shows `online` with the reported
usage → admin node list reflects both nodes. All as expected.

### Frontend — `cd web`
- `npm test` (Vitest) → **8/8 PASS** (Phase 1's 5 + 3 new: engineLabel
  ×2, NodesPage render with status/driver/usage from a mocked API).
- `npm run build` → **PASS** (tsc + vite; dist 242.2 kB / 74.7 kB gzip).

### Screenshot gate — `tools/screenshot/shoot.mjs` (Chrome for Testing)
Extended for Phase 2: after the Phase 1 dashboard/workloads captures it
logs in as admin and captures the **Nodes** page. Fresh server + seeded
nodes (one Proxmox offline, one mock heartbeated online) →
**9 screenshots** in `docs/qa/` (dashboard, workloads, nodes ×
1440/768/390), visually read back: nodes page shows both nodes with
status + driver badges and capacity meters at desktop; at 390 px cards
stack and the bottom nav includes Nodes; the workloads create form shows
the Engine selector. **Gate: PASS.**
- Two gate-script bugs were found and fixed during the run (not app
  bugs): after re-login the app restores the previous page, so waiting
  for the dashboard `.stat-grid` was wrong (now waits for the Nodes nav);
  and the gate needs a fresh DB per run (re-registering the same QA
  usernames on a reused DB fails registration — documented behaviour).

## Failures encountered and fixed
- sqlmock expectation for `insertID` didn't match the rebound SQL
  (spacing) — test fixed; the driver code was correct.
- `mustAccount` test helper collided with Phase 1's — Phase 2 tests now
  reuse the existing helpers.
- Embedded-Postgres `initdb` refuses root — solved by running the
  server as `nobody` (above), not by weakening the test.
- Screenshot gate failures — both in the gate script, fixed above.

## Honest limits — fake vs real
- **The Proxmox driver is real code, tested only against a fake
  Proxmox API server.** No real Proxmox node exists in this environment.
  Real-node differences (exact task semantics, template/storage names,
  permission quirks of a real API token) are **not** verified. A
  real-node test is an **owner-side gate** before this driver is trusted.
- **Postgres was really tested**, but against an embedded-postgres
  server run as an unprivileged user on a nonstandard port — a real
  server binary with real SQL, not a mock; still not a production
  deployment (no TLS, no connection pooling tuning, single connection
  semantics inherited from the SQLite-first design; the service-level
  write mutex remains the serialiser on both dialects).
- docker-compose is still **not boot-tested** (no Docker in this VM);
  it now also documents the Postgres env, unchanged in shape.
- Node Proxmox **API tokens are stored in the nodes table** (needed to
  build drivers); a secrets vault is future work. Heartbeat secrets are
  hashed at rest.
- The heartbeat is a push API only — no node agent binary ships yet;
  in tests the "agent" is curl/the test suite.
- Discord link remains simulated (Phase 1 note stands).

## What's next (Phase 3)
Per the Phase 0-1 trajectory: game/app workloads via a Docker node
agent behind the same `Provisioner` interface (the agent can also be
the first real heartbeat sender), then KVM VMs on the Proxmox driver,
the claim centre/economy (Plan v2 Phase 5-6 scope), and — as soon as
the owner can supply one — the **real Proxmox node test** that promotes
this driver from fake-tested to node-tested.
