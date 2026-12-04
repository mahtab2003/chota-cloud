# Phase 5 Report — Capacity & Lifecycle Automation

**Scope:** start queue, limbo/idle policy, game/app backups, Runtime
clock. **Phase numbering:** this build phase ("Phase 5" in the repo's
phase sequence) implements Plan v2 §15 **Phase 3** (queue / limbo /
backups — failover and the public status page from that plan phase are
NOT in scope here) plus Plan v2 §15 **Phase 4**'s **Runtime clock**.
Plan references below are to Plan v2
(`~/workspace/your_files/single-cloud-platform-plan-v2/`).

All drivers remain **fake-tested only** (fake Proxmox API, fake Docker
daemon, in-process mock). Nothing in this phase ran against a real
Proxmox node, a real Docker daemon, or a real Discord/payment/earn
provider. The three hardware gates from earlier phases (real-node LXC,
real-node KVM, real Docker daemon) remain open and owner-side.

## What was built

### 1. Start queue (`api/internal/scp/queue.go`, `config.go`, `worker.go`)
- A create or start that finds its target at capacity is **queued**
  (state `queued`) instead of failing. Capacity for node-backed
  workloads = node capacity vs the greater of the panel's reservation
  sum and the node's heartbeat-reported usage; for the mock driver an
  operator/test platform capacity (`MockCapacity*`, zero = unlimited).
  The account pool reservation is taken at create as before, in every
  non-deleted state — queueing never double-charges or leaks pool.
- Release order: **tier priority first** (`TierPriority`: premium/ultra
  2, plus 1, free 0 — the membership hook; the ladder itself is the
  economy phase), then **round-robin across accounts**, FIFO within an
  account. Round-robin counts are **seeded from historical release
  counts** (audit action `workload.queue_released`), so fairness holds
  across worker passes, not just within one drain: an account that
  already received the last releases waits until others catch up.
- The background worker skips suspended accounts and VPS-kind
  workloads whose account Runtime is empty; a queued workload that
  still doesn't fit doesn't block smaller ones behind it forever.
- API/panel: `GET /api/queue`, `queue_position` on every workload
  read, queued badge + position + "Leave queue" (Stop) on the card.
- The capacity check + driver start pair holds a dedicated `startMu`
  mutex: concurrent starts cannot both squeeze into the last slot
  (proven by `TestQueueConcurrentStartsRaceForLastSlot`: exactly 1
  running / 3 queued out of 4 racing starts for one slot).

### 2. Limbo / idle policy (`api/internal/scp/limbo.go`)
- Game workloads only (Plan v2 §4). Last-activity is stamped on
  create, start, stop and log access, plus an explicit ping
  (`POST /api/workloads/{id}/activity`, `TouchActivity`).
- Config thresholds with the plan's defaults: idle **48h → parked**
  (driver-stopped, reservation kept, `limbo_since` set), parked
  **+72h → hibernated** (the plan leaves this dwell open; 72h is the
  labelled implementation choice), hibernated **+7 days → deleted**
  (driver delete + row removal + backup cleanup, pool freed).
- One transition per workload per worker pass; every transition is
  audit-logged (`limbo.parked` / `limbo.hibernated` / `limbo.deleted`).
  The panel shows idle age and the next deadline (`hibernates_at` /
  `deletes_at`) on the card; starting from parked/hibernated clears
  limbo and resumes normally.
- Tests use the fake clock at the **exact** thresholds (47h59m no-op,
  48h00m parks, etc.) — no real waiting anywhere.

### 3. Backups for game/app workloads (`api/internal/scp/backups.go`)
- New driver-layer capability `BackupDriver`
  (CreateBackup/RestoreBackup/DeleteBackup), implemented by the mock
  (recorded fake archives, honestly labelled) and by the Docker agent
  driver. Proxmox LXC/KVM do **not** implement it.
- **Agent side** (`api/internal/agent/backups.go`): the agent keeps a
  per-container data directory (`SCP_AGENT_DATA_DIR`, default
  `./scp-agent-data`) representing the workload's data volume. New
  authenticated endpoints tar.gz it (`POST /v1/workloads/{id}/backups`),
  restore by full directory replacement with a zip-slip guard
  (`POST .../backups/restore`), and delete archives
  (`DELETE .../backups/{ref}`). Archive refs are validated against
  traversal. Create/delete of a container manages its data directory.
- Panel side: create/list/restore/delete under
  `/api/workloads/{id}/backups`, **5 slots per workload** (Plan v2 §4
  COPIED limit), enforced under the write lock. Restore stops a
  running workload, restores, and restarts it as-left. Workload
  deletion removes its backup records and driver archives. All
  operations are owner-checked (cross-account access = not found).
- Containers/VMs: create and list answer with the plain message
  *"backups are not included for containers/VMs on the free tier —
  snapshots are a paid add-on (Plan v2 §4)"*, and the panel prints
  the same sentence on container/VM cards (Plan v2: VPS backups are a
  paid add-on later).

### 4. Runtime clock (`api/internal/scp/runtime.go`)
- One account-wide Runtime balance (seconds), materialised on the
  account row and settled lazily + by the worker: **each container/VM
  workload burns 3600 s per hour it exists** (running or stopped —
  Plan v2 §9: per hour the workload *exists*); game workloads never
  burn (they use limbo instead). New accounts start with **3 days**
  (Plan v2 §9 COPIED). Settlement computes the exact zero-crossing
  instant when a lapse occurs mid-interval.
- **Top-up** (`POST /api/runtime/topup`): spends Tokens through the
  existing tokens ledger and credits Runtime in one write-locked
  operation — **1 token = 1 day; 2 days at Plus tier and above**
  (Plan v2 §9 COPIED). The ledger's idempotency key makes a replayed
  top-up a no-op: no double spend, no double credit (both asserted).
  Overspend is rejected with the runtime untouched.
- **At zero**: running VPS workloads are driver-stopped and every VPS
  workload is put on Runtime hold (`runtime_hold`, with `was_running`
  recorded), a standing note + audit entry (`runtime.lapsed`) are
  written, and starts/creates of VPS kinds are refused with
  `ErrRuntimeExhausted` (HTTP 409). Game workloads are unaffected.
- **Grace**: 3 days (Plan v2 §9 COPIED). A top-up inside grace clears
  the lapse and restores held workloads **as-left** (previously
  running run again; previously stopped stay stopped). After grace,
  the worker deletes the account's VPS workloads
  (`runtime.grace_deleted`, pool freed).
- API/panel: `GET /api/runtime`, runtime embedded in `/api/pool`; a
  **Runtime meter sits next to the pool meters** in the sidebar
  (balance, burn rate, held/grace warning), and the Wallet page has a
  Runtime card with the top-up control. `SetAccountTier`
  (admin, free|plus|premium) is the tier hook the priority and
  top-up-rate rules read.

### 5. Worker (`api/internal/scp/worker.go`)
- The server binary now runs one background `Worker` (30 s) whose tick
  runs: expired-suspension restore (the Phase 2 restorer, kept as a
  pass and as a type for compatibility) → Runtime settlement/grace →
  limbo transitions → queue release.

## Tests — exact commands and counts

Toolchain: `~/workspace/tools/go/bin` (not on the default PATH).

- `go vet ./...` → clean. `gofmt -l internal/` → clean.
- `go test -count=1 ./...` → **PASS: 82 tests** (counted `--- PASS`
  lines across `internal/scp` + `internal/agent`), 1 skipped
  (env-gated Postgres integration, see limits). Baseline before this
  phase was 64 (63 + 1 PG): **+18 new tests**:
  - Queue: create-at-capacity queues; start-at-capacity queues (and
    Stop dequeues); FIFO with round-robin fairness (a1, b1, a2 —
    positions and release order); premium tier jumps the queue;
    concurrent starts race for the last slot; **ListWorkloads with a
    queued workload does not deadlock** (regression, below).
  - Limbo: transitions at the exact fake-clock thresholds incl.
    pool freed + audit trail; activity ping and log access each reset
    the clock; start-from-parked clears limbo; VPS kinds never limbo.
  - Backups: mock lifecycle + 5-slot limit + cross-account isolation +
    archives removed on workload deletion; VPS-kind rejection message;
    end-to-end through the real service → AgentProvisioner → agent →
    fake Docker stack (write file, back up, mutate, restore, bytes
    match, delete, restore-after-delete 404); agent-level tar
    round-trip incl. post-backup files removed by restore, traversal
    ref rejected (400), bad secret 401, ghost container 404.
  - Runtime: 3-day initial grant; burn 0 with game only, 3600 s/h for
    one container (even stopped), 7200 s/h for two; top-up atomic +
    idempotent replay + overspend rejected; Plus rate 2 days/token;
    zero-stop + hold + create/start refusal at zero; grace top-up
    restores as-left; grace expiry deletes and frees the pool.
  - Worker tick runs all passes; Phase 5 HTTP surface (runtime in
    `/api/pool`, top-up + replay, activity ping, backups CRUD,
    container paid-add-on 400, queue endpoint).
- `go test -race -count=1 ./...` → **PASS** (scp 57.2 s, agent 1.1 s).
- Postgres: the sqlmock DDL test was extended with the Phase 5
  statements (backups table + 10 ALTERs) and passes. The env-gated
  real-Postgres integration test **was not re-run**: the embedded
  Postgres from Phase 2 is still running on port 15433, but its
  password was never recorded (redacted in the Phase 2 report), so
  `SCP_TEST_PG_DSN` cannot be completed. It remains skipped by
  default, exactly as in Phases 3–4. The Phase 5 schema runs on the
  SQLite store in every other test.
- Frontend: `npm test` (Vitest) → **24/24 PASS** (16 before + 8 new:
  formatRuntime, Runtime meter incl. grace warning, queue position +
  Leave queue, parked/hibernated countdowns, paid-add-on note,
  backups section slot usage, Runtime hold note). `npm run build` →
  PASS (dist 252.7 kB / 77.3 kB gzip).

### Screenshot gate — PASS (21 captures in `docs/qa/`)
- `tools/screenshot/shoot.mjs` extended: after the VM capture it
  creates a game workload + backup through the real API and captures
  `workloads-p5-*` (backups section) and `wallet-*` (Runtime card);
  the pre-existing dashboard/workloads/workloads-vm/nodes captures are
  unchanged — 18 captures.
- `tools/screenshot/shoot5-states.mjs` (new): a dedicated seeded DB
  (user + workloads created through the real API, then three rows'
  lifecycle state adjusted directly in SQLite — **visual seeding
  only**; the transitions themselves are proven by the fake-clock Go
  tests) captures `workloads-states-*` — parked card with hibernate
  countdown, queued card at position 1 with Leave queue, Runtime-held
  card, and the sidebar Runtime meter in its empty/grace state.
- All at 1440/768/390, visually read back: at 1440 the states page
  shows all three cards side by side with correct badges and the
  Runtime meter reading "Empty — 1 VPS workload(s) held"; the wallet
  capture shows the Runtime card with rate, grace explanation and the
  top-up control (correctly disabled at 0 tokens); at 390 px the
  cards stack, the bottom nav is present, and all Phase 5 lines stay
  legible. **Gate: PASS.**

## Failures encountered and fixed
- **Workload INSERT column count** (21 values for 22 columns) after
  the schema grew Phase 5 columns — fixed; the Postgres sqlmock
  migrate test was extended with the new statements in the repo's
  established per-phase pattern.
- **Fairness was per-pass only**: the first queue implementation
  restarted round-robin counts on every worker pass, so a flooding
  account still won successive releases across passes (caught by
  `TestQueueFIFOWithRoundRobinFairness`). Fixed by seeding the
  counts from historical `workload.queue_released` audit events.
- **REAL BUG — request deadlock (found by the screenshot gate, not
  by unit tests):** `ListWorkloads` decorated workloads inside its
  rows loop; decorating a *queued* workload runs a nested query for
  its position, and the SQLite store allows one open connection —
  the request hung forever the moment any account had a queued
  workload and listed workloads. (GetWorkload was unaffected: its row
  is closed before decorating.) Fixed by draining rows before
  decorating, with a timeout-guarded regression test. This is
  exactly the class of bug the gate exists to catch: every Go test
  passed while the real panel hung.
- **Screenshot gate seeding:** with the agent node heartbeated
  "online", an auto-routed game create correctly targets the agent —
  whose seeded endpoint has no process behind it — so the gate's
  backup demo now creates with explicit `driver: "mock"` (a choice
  the panel itself offers). Not an app bug; correct routing.
- Two test-authoring mistakes of mine, fixed in the tests: the
  worker test initially expected 1 limbo park where both workloads
  were genuinely 49h idle (2 is correct), and one HTTP test used a
  non-existent client helper.

## Honest limits — fake vs real
- **Everything is still fake-tested.** Queue capacity for real nodes
  reads heartbeat usage + panel reservations, but no real Proxmox or
  Docker node has ever reported in. Limbo's driver stop/delete and
  the Runtime lapse stop are exercised against the mock and the fake
  agent/Proxmox stacks only.
- **Agent backups archive the agent-local data directory**, which
  stands in for the container's data volume/bind mount. Wiring real
  Docker volumes into that directory on a real node is untested (no
  Docker daemon exists in this VM) — the tar/restore logic itself is
  real filesystem code, tested end-to-end through the fake stack.
- **Runtime settlement is lazy + worker-driven** (30 s cadence in the
  server binary): balances are exact at every read (reads settle),
  but a lapse's driver stops happen at settle time, i.e. on the
  account's next read or the next worker tick — not at the precise
  zero second on an idle platform with no traffic.
- **Tier is an admin-set field** (`free|plus|premium`); there is no
  membership purchase/grant flow yet — that is the economy phase, as
  are the claim centre, sponsored-link/ad earning, and enforcement
  wiring of the suspension ladder into those flows.
- The Postgres store driver carries the Phase 5 schema (sqlmock-
  verified DDL), but the real-Postgres integration run is still
  pending a recorded DSN (see Tests above).
- docker-compose remains untested (no Docker in the VM), as before.

## Next
- **Phase 6** (per Plan v2 §15 Phases 5–6): limits & enforcement
  wiring (abuse signals → the suspension ladder) and the economy —
  claim centre, sponsored links + ad banners (owner decision: no
  surveys/CPX anywhere), Discord boost → 500 tokens, Resource Store
  with credits, memberships that set the tier this phase's hooks
  read. Owner gates unchanged: brand/domain, first location, real
  Discord app, real Proxmox/Docker nodes, payment/earn providers.
