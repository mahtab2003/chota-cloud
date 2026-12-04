# Phase 3 — Build & Test Report

Built 2026-12-04 in this VM, continuing from Phase 2 (f506121). Every
result below is from a command actually run here. Nothing is claimed
without a run behind it; fake vs real is labelled throughout.

> **Numbering note:** this "Phase 3" is the Phase 2 report's *Next*
> (game/app workloads via a Docker node agent — Plan v2 §15's Phase 2
> scope). The build trajectory's numbering is kept for continuity with
> the Phase 0-1 / Phase 2 reports.

## What was built

### 1. Node agent binary (`api/cmd/agent`, `api/internal/agent`)
A real agent that runs on a workload node:
- **Docker Engine API client** (`docker.go`): image pull
  (`POST /images/create`), container create (`POST /containers/create`)
  with the workload's env, **port bindings from the allocated host
  ports**, **resource limits from the reservation** (RAM → `Memory`
  bytes, CPU % → `NanoCpus`), `unless-stopped` restart policy;
  start/stop, force delete, log tail (with Docker's multiplexed-frame
  stripping), container list.
- **Lifecycle API server** (`server.go`): `POST /v1/workloads`,
  `.../start`, `.../stop`, `DELETE`, `GET .../logs`, all behind
  constant-time secret auth (`X-Node-Secret`); `/healthz` is open. The
  agent tracks what it created so heartbeats report the usage those
  workloads reserve; Docker is the source of truth for running state.
- **Heartbeat sender** (`heartbeat.go`): immediate beat + ticker
  (default 20 s, panel's online window is 90 s) to the Phase 2
  registry endpoint; send errors are logged, never fatal.

### 2. Agent protocol (`api/internal/agentproto`)
The panel↔agent JSON contract, versioned by the `/v1/` prefix.
**Design choice (documented): the panel pushes.** The panel calls the
agent directly; a dead agent fails a create fast. The agent separately
pushes heartbeats. One per-node secret authenticates both directions:
for agent nodes the admin supplies it at registration (stored in the
nodes table's token column, like Proxmox API tokens in Phase 2); its
SHA-256 hash verifies heartbeats, and the panel presents the plaintext
on lifecycle calls.

### 3. Panel side (`api/internal/scp`)
- **Agent driver** (`agentdriver.go`) behind the existing
  `Provisioner` interface, plus a `LogTailer` capability interface
  (agent + mock implement it; `GET /api/workloads/{id}/logs?tail=N`).
- **Routing:** game/app workloads auto-route to the online agent node
  with the most free RAM; the create API accepts `driver: "agent"`
  (game only — a clean 400 with no online node, and rejected for
  containers) and `"mock"` still forces the fallback. Containers keep
  their Phase 2 Proxmox/mock routing untouched. Start/stop/delete/logs
  route back to the owning node.
- **Node registry:** driver `"agent"` added — registration requires an
  endpoint and a ≥16-char agent secret.
- **Failure behaviour:** agent pull failure, agent 401 (bad secret)
  and agent offline all fail the create with the error surfaced, and
  **nothing is persisted — pool and port block roll back** (the same
  guarantee as Phase 2's Proxmox rollback; asserted by tests).

### 4. Template catalogue (`templates.go`, `GET /api/templates`)
Four starter templates as data: **Minecraft Java (Paper)**
(`itzg/minecraft-server`, port 25565, `EULA=TRUE, TYPE=PAPER`,
min/default 50% / 512 MB / 2048 MB), **Minecraft Bedrock** (19132),
**Node.js app** (`node:22-alpine`, 3000), **Python app**
(`python:3.12-slim`, 8000). Template creates (game kind only) take
default sizes when 0, reject below-minimum sizes, merge env overrides
over template env, and get **host ports allocated platform-wide**
(lowest free block in 20000–29999, freed on delete). Workloads persist
`template_id`, `image`, `ports`, `env` (new columns on both dialects).

### 5. Panel UI
- Create flow: for Game/app, a **template picker** (selecting a
  template applies its default sizes and shows image / container
  ports / minimums) and an Engine selector (Auto / Mock / Docker
  agent). Workload cards show template, image, allocated host ports
  and the **Docker agent** engine badge.
- Admin **Nodes page**: agent nodes render alongside Proxmox nodes
  with a "Docker agent" badge, endpoint and usage meters.
- Design system unchanged (Phase 0 tokens/components reused).

## Test evidence (exact commands, as run)

### Go — full suite
- `cd api && go test -count=1 ./...` → **51 PASS, 0 FAIL, 1 SKIP**
  across `internal/scp` + `internal/agent` (52 tests total). All
  Phase 0–2 tests stay green (35 of the 51).
- The 1 SKIP is the env-gated `TestPostgresRealIntegration` — and it
  was **run for real again this phase** (embedded-Postgres server from
  the Phase 2 setup, as user `nobody`, port 15433):
  `SCP_TEST_PG_DSN='host=localhost port=15433 ...' go test -run
  TestPostgresRealIntegration` → **PASS (0.44 s)** — the Phase 3
  schema (new workload columns) migrates and runs on real Postgres.
  Effective result: **52/52 PASS**.
- `go vet ./...` clean, `gofmt -l .` clean.
- `go test -race -count=1 ./...` → **ok, no races** (36 s).

New tests (17):
- **Agent package (8):** Docker client create maps limits/ports/env/
  restart policy onto the Engine API body exactly (512 MB →
  536870912, 50% → 5e8 NanoCpus, 25565→host 20000, `EULA=TRUE`);
  lifecycle + logs + list via the client; pull failure propagates the
  daemon's message; log-frame stripping (framed + plain); agent
  server auth (missing/wrong secret → 401 on create + delete, nothing
  created; healthz open); agent lifecycle end-to-end vs fake Docker
  (create → usage reports 50%/512/1 running → logs → stop → delete);
  agent pull failure creates nothing; heartbeat sender loop (≥2 beats
  on a 10 ms ticker against an httptest panel, payload + secret header
  asserted) and SendOnce surfacing a 401.
- **Panel Phase 3 (9):** template catalogue + validation (unknown
  template, template on a container, below-minimum, defaults applied,
  disjoint port allocation, port reuse after delete, env merge);
  full game lifecycle routed through the **real agent server** to the
  fake Docker API (driver/node/provider id, container body carries
  image/env/port binding/limits, start/logs/stop/delete); driver
  preference rules (explicit agent with no node fails, auto falls back
  to mock, agent-for-container rejected); **pull failure rollback**
  (error propagates, 0 workloads, pool 0/0/0, 0 containers); **agent
  offline rollback** (node reads online from a fresh heartbeat but its
  endpoint is dead → clean failure, nothing persisted); **bad-secret
  rollback** (agent's 401 surfaces, nothing created/persisted);
  agent node registration validation (endpoint + secret rules, shared
  secret heartbeats, wrong secret → ErrUnauthorized); templates over
  HTTP (401 unauthenticated, catalogue contents, template create with
  ports, logs endpoint); **break-it race**: 8 concurrent full-pool
  template creates through the agent — exactly 1 winner, exactly 1
  container on the node.

### Live smoke (real binaries, fake Docker over HTTP)
The panel binary and the **agent binary** were run for real, with a
standalone fake Docker Engine server (a small Python HTTP server
implementing the same endpoints) at `127.0.0.1:23750`:
admin registered `agent-smoke-1` (endpoint `http://127.0.0.1:19100`) →
the agent binary heartbeated and the node read **online** → a user
created `smoke-mc` from the Minecraft Paper template → response:
driver `agent`, provider `agent:smoke0001`, ports `[20000]`, env
`{EULA, TYPE}` → start → state `running`, container running in the
fake → `GET /logs` returned its output → delete → fake Docker empty.
**All as expected.** (The fake is a test double — see Limits.)

### Frontend — `cd web`
- `npm test` (Vitest) → **12/12 PASS** (Phase 2's 8 + 4 new:
  engineLabel for agent, NodesPage rendering a Docker agent node,
  template picker appears for game kind and applies template
  defaults, template provenance on workload cards).
- `npm run build` → **PASS** (tsc + vite; dist 244.1 kB / 75.1 kB gzip).

### Screenshot gate — `tools/screenshot/shoot.mjs` (Chrome for Testing)
Extended for Phase 3: the workloads capture now switches the create
form to Game/app and selects the Minecraft Paper template; the seeded
fleet is an **online Docker agent node** (heartbeated via curl) next
to an offline Proxmox node. Fresh server + seeded nodes →
**9 screenshots** in `docs/qa/` (dashboard, workloads, nodes ×
1440/768/390), visually read back: at 1440 the create form shows the
template picker with defaults applied (50 / 512 / 2048) and the
template info line; the Nodes page shows `agent-berlin-1` **online**
with the Docker agent badge beside the offline Proxmox node; at 390 px
the form stacks, the picker stays usable, cards stack and the bottom
nav includes Nodes. **Gate: PASS.**

## Failures encountered and fixed
- `TestAgentBadSecretCreateFails`: the test helper heartbeated with
  the agent's real secret after registering the node with the wrong
  panel-side secret — the heartbeat itself was (correctly) rejected.
  Helper fixed to heartbeat with the registered secret; the test now
  isolates the panel→agent auth failure it means to prove.
- `TestPostgresMigrateEmitsSerialDDL`: the sqlmock migration test
  enumerates every ALTER — extended with the four Phase 3 columns.
  The migrator code was correct in both cases.

## Honest limits — fake vs real
- **No Docker daemon exists in this VM** (`docker` not installed,
  nothing installable/runnable found), so the agent and its Docker
  client are tested only against **fake Docker API servers** (one in
  the agent package's tests, one in the panel's tests, one standalone
  Python double for the binary smoke). The client speaks the real
  Engine API shape, but real-daemon differences (pull output
  streaming, error shapes, unix-socket transport — the client is
  HTTP/TCP only) are **not** verified. A real-Docker test is a later
  gate, on a real node.
- The agent's heartbeat **disk usage is reported as 0** — Docker's
  API gives no cheap per-container disk usage; CPU/RAM/running are
  real (from the agent's tracked reservations + daemon state).
- Agent secrets are stored in the nodes table (needed by the panel to
  call the agent), same Phase 2 caveat as Proxmox tokens; heartbeat
  secrets for non-agent nodes remain hash-only. A secrets vault is
  future work.
- The agent tracks created workloads **in memory**: an agent restart
  loses its usage accounting (containers keep running; the panel's
  workload rows are unaffected). Reconciliation from the daemon's
  container list on boot is future work.
- docker-compose remains **not boot-tested** (no Docker in this VM)
  and does not yet include an agent service.
- Discord link remains simulated (unchanged from Phase 1).

## What's next (Phase 4)
Per the trajectory: KVM VMs on the Proxmox driver (the 2× pool cost
already applies), then the queue/limbo/backups work (Plan v2 Phase 3),
enforcement wiring (Plan v2 Phase 5) and the claim centre/economy
(Plan v2 Phase 6). The two owner-side gates remain: a **real Proxmox
node** test for the Phase 2 driver and now a **real Docker node**
test for this agent — both promote drivers from fake-tested to
node-tested.
