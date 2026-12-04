# Single Cloud Platform

One brand, one account, one panel, one shared resource pool, one wallet —
game/app servers, LXC containers and KVM VMs in a single panel, modelled on
the Zaleris / plugged.host / switched.cloud study (Plan v2).

**Status: BUILD COMPLETE — Phases 0–8 built and tested**, pending the
owner's own test and the owner-supplied accounts/hardware listed in
the [BUILD COMPLETE summary](#build-complete--summary) below. Phase 7
added the money flows behind a FAKE payment provider: Funds top-ups
(EUR 1/5/10 packs, signed exactly-once webhooks, blocked-when-spent
refunds), paid dedicated workloads billed monthly in Funds (EUR
1/thread + EUR 1/GB, EUR 2 floor, 100 GB storage included; no
pool/Runtime/queue/limbo/cuts; past-due → 3-day grace → delete), and
paid VPS snapshots (EUR 0.50/month RECOMMENDED, Proxmox driver layer +
fake API). Phase 8 added support tickets with suspension appeals, the
admin console, rate limiting, the public status page and the
Terms/Privacy/AUP pages. See
[`docs/PHASE8-REPORT.md`](docs/PHASE8-REPORT.md)
(and the earlier phase reports) for exact test evidence, what is real vs
simulated, and honest limits.

## Owner decisions baked in (DECIDED, Plan v2)

- Starter pool per account: **1 core CPU (100%), 1 GB RAM (1024 MB), 10 GB disk (10240 MB)**
- Discord link: **+1 GB RAM** while linked
- Discord boost reward: **500 Tokens** (ledger size used by admin grants)
- **No surveys anywhere** — earning is sponsored links + ad banners + Discord (built in Phase 6)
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
# SCP_DB_DRIVER=postgres makes SCP_DB a lib/pq DSN instead of a file path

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
**mock driver** (real call recording, used by the tests). VMs reserve
**2×** from the pool.

**Phase 2** adds a real **Proxmox VE driver for LXC containers**
(`proxmox.go`): token or ticket auth, create/start/stop/delete with task
waiting, config read-back, and cleanup of half-created containers when a
node task fails. It is tested end-to-end against an in-repo **fake**
Proxmox API server — it has **not** run against a real Proxmox node yet
(owner-side gate). Containers route to Proxmox automatically when a
registered Proxmox node is online (see Nodes); the create form's Engine
selector can force Mock or Proxmox.

**Phase 3** adds the **Docker node agent** for game/app workloads: a
separate binary (`api/cmd/agent`) that runs on a workload node, serves
the lifecycle API the panel pushes to (`api/internal/agentproto`),
executes it against the **Docker Engine API** (image pull, container
create with the reservation's CPU/RAM limits, allocated port bindings
and template env, start/stop/delete, log tail), and pushes heartbeats
to the panel. Game/app workloads route to an online agent node
automatically (Engine selector can force Mock or Docker agent); the
mock driver remains the fallback when no agent node is online. A
**template catalogue** (`GET /api/templates`: Minecraft Java (Paper),
Minecraft Bedrock, Node.js app, Python app) drives the create flow —
templates carry image, container ports, env and minimum/default sizes;
the platform allocates host ports (20000–29999) per workload. The
Docker client is real Engine-API code tested against an in-repo
**fake** Docker API — it has **not** run against a real Docker daemon
yet (later gate; no daemon exists in the build VM).

**Phase 4** extends the Proxmox driver to **KVM/QEMU virtual machines**
(same driver instance; provider IDs distinguish the kinds: `pve:` = LXC,
`pveq:` = QEMU). The primary path **clones an operator-prepared template**
on the node, then applies the requested size (the VM gets exactly what was
requested — the 2× charge is pool-side only), cloud-init user/password/SSH
keys (the password is write-only: passed to the node, never stored), and a
boot-disk resize when the request exceeds the template's disk. With no
template configured it falls back to a direct create (fresh disk + optional
ISO from the driver's `VMISO` setting). VMs route **only** to Proxmox
nodes — never to Docker agents; with no Proxmox node online they fall back
to the mock driver and the panel badges them as such. A **VM template
catalogue** (`GET /api/vm-templates`: Debian 13, Ubuntu 24.04) drives the
create flow; template VMIDs (9001/9002) are placeholders the operator must
match with real templates on their nodes. Like LXC, the KVM path is real
driver code tested against the in-repo **fake** Proxmox API — **not** yet
run against a real Proxmox node (owner-side gate).

**Phase 5** adds the capacity & lifecycle automation: a **start queue**
(create/start at node/platform capacity queues instead of failing; a
background worker releases in tier-priority order with round-robin
fairness across accounts, seeded from historical release counts), the
**limbo idle policy** for game workloads (48h idle → parked, +72h →
hibernated, +7 days → deleted; every transition audit-logged, countdowns
in the panel), **backups for game/app workloads** (5 slots per workload;
the Docker agent tars the workload's data directory via new endpoints,
the mock records fake archives; containers/VMs are told plainly that
snapshots are a paid add-on), and the **Runtime clock** (account-wide
balance, 3 days at signup; containers/VMs burn 1h per hour they exist;
Tokens top it up — 1 token = 1 day, 2 days at Plus tier and above —
atomically and idempotently; at zero, VPS workloads stop and restore
as-left on top-up within the 3-day grace, then are deleted). One
background **worker** (30 s) runs suspension restore, Runtime
settlement/grace, limbo and queue release. All of it is tested with a
fake clock against the fake drivers — no real node behaviour is claimed.

**Phase 6** adds the economy and the enforcement ladder: **real
memberships** (Free/Plus/Premium as account state — Plus 15 Tokens,
Premium 30 Tokens per 30 days, stacking, auto-renew flag, expiry →
downgrade with the plan's allowance-cut settler shrinking over-pool
workloads toward the floors; the Phase 5 queue priority and Runtime
Plus+ rate now read the real tier), a **Resource Store** (permanent
pool upgrades for Credits at the Plan v2 prices — 75/52/42 Cr — with
+10%-per-repeat escalation, purchase caps, atomic spend+grant and a
purchase history), the **Claim Centre** (daily token claim with 7-day
streak bonus, sponsored-link claims behind single-use signed
verification tokens with a 10/day cap, Discord boost registration at
500 Tokens with a 14-day reversal window, invites at 25 Credits after
a 7-day retention hold), **ad-banner slots** from panel config, and the
**enforcement ladder** (L1 1-hour suspension → L2 24 hours → L3 account
review → L4 termination for illegal categories; claim-fraud signals and
alt signals feed it; every step audit-logged and visible on the
Standing page with an appeals note). The payment, link-network, ad and
Discord-bot integrations are **provider interfaces with FAKE providers**
— no real accounts exist yet (owner gates).

**Phase 7** adds the money flows (details in the status summary
above and `docs/PHASE7-REPORT.md`): Funds top-ups through the provider
interface with signed exactly-once webhooks and a documented refund
rule, paid dedicated workloads billed monthly in Funds and exempt
from every free-tier mechanism, and paid VPS snapshots through the
driver layer. The **Ultra subscription is deferred** — it needs the
real Stripe account (owner gate).

**Phase 8** adds support, the admin console and hardening:
**support tickets** (threaded user↔staff conversations; categories
incl. *suspension appeal* linked to a standing entry — one click from
the Standing page, and filable while suspended; status lifecycle
open → awaiting staff/user → resolved → closed; per-viewer unread
markers driving the nav badges; no email — there is no mail provider;
attachments out of scope), an **admin console** (platform stats,
accounts with the real pool read model, suspend/restore through the
existing enforcement paths, a grants form for the Phase 1 grant
endpoint, the ticket queue, and a cross-account **audit viewer** with
account/action/date filters), **rate limiting** on the auth and claim
endpoints (in-memory sliding window — see the production checklist
for its documented limits), a **public status page** (`GET
/api/status`, aggregates only), and **Terms / Privacy / AUP** pages
whose figures match the panel (template text — the owner adopts the
final wording before launch).

Run an agent (on a node with a Docker daemon on TCP):

```bash
cd api && go build -o scp-agent ./cmd/agent
SCP_PANEL_URL=http://panel:8080 SCP_NODE_ID=<registry id> \
SCP_AGENT_SECRET=<secret from registration> \
SCP_DOCKER_URL=http://127.0.0.1:2375 ./scp-agent   # listens on :9100
```

## Nodes (Phase 2 + 3)

Admins register fleet nodes (`POST /api/admin/nodes` — driver `mock`,
`proxmox` or `agent`, endpoint + credentials, capacity). The response
returns a per-node **heartbeat secret exactly once**; node agents
report usage with it (`POST /api/nodes/{id}/heartbeat`, header
`X-Node-Secret`). For `agent` nodes the admin supplies the agent secret
at registration (in `api_token`): the same secret authenticates the
agent's heartbeats **and** the panel's lifecycle calls to the agent,
and only its hash is used for heartbeat verification; the plaintext is
stored in the nodes table like Proxmox API tokens — a secrets vault is
future work. Status (online/offline) is derived from heartbeat age
(90 s window) and shown in the panel's admin **Nodes** page, where
Proxmox and Docker agent nodes appear side by side.

## Database

The `Store` layer runs on **SQLite** (dev default) or **PostgreSQL**
(`SCP_DB_DRIVER=postgres`, lib/pq DSN) with dialect handling (placeholder
rebinding, `RETURNING id`, per-dialect DDL) inside the store, so service
code is dialect-free. A background **restorer** lifts expired 1-hour
suspensions on a 30 s tick (the Phase 1 lazy restore remains as backstop).

## BUILD COMPLETE — summary

All eight build phases are done, each gated by aggressive automated
testing and the 1440/768/390 screenshot review. **The build is
complete pending two things only: the owner's own test, and the
owner-supplied accounts/hardware below.** Per Plan v2, "done" never
means code alone — the owner's cold run of the full new-user path on
production hardware, with written sign-off, is the launch gate.

| Phase | What shipped | Go tests at gate |
|---|---|---|
| 0+1 | Panel shell + design system, accounts/auth (argon2id, hashed session tokens), starter pool (DECIDED 100%/1024/10240), workload CRUD via mock driver, three append-only ledgers, 1-hour suspension + audit | 17 |
| 2 | Real Proxmox LXC driver (fake-API tested), Postgres store driver (real embedded-Postgres run), background restorer, node registry/telemetry | 35 |
| 3 | Docker node agent binary, 4 game/app templates, platform port allocation, log tail (fake-daemon tested) | 52 |
| 4 | Proxmox KVM/QEMU driver (clone-first, cloud-init with write-only password), VM template catalogue | 64 |
| 5 | Start queue with fairness, limbo idle policy, game backups, Runtime clock | 82 |
| 6 | Memberships, Resource Store, Claim Centre (links/daily/boost/invites — NO surveys), enforcement ladder L1–L4 | 110 |
| 7 | Funds top-ups (exactly-once webhooks, refund rule), paid dedicated workloads, paid VPS snapshots | 133 |
| 8 | Support tickets + appeals, admin console, rate limiting, public status, Terms/Privacy/AUP | **139** |

**Final test counts (2026-12-04, all actually run):** Go **139 PASS,
0 FAIL, 1 SKIP** (`go test -count=1 ./...`; the skip is the env-gated
real-Postgres integration test, not re-run since Phase 2 — its DSN
was never recorded; the dialect layer is covered by sqlmock tests),
`go test -race ./internal/scp/` **clean**, `go vet` + `gofmt` clean
(one pre-existing gofmt nit in `phase7_test.go` at HEAD, untouched),
Vitest **46/46**, production build clean, screenshot gate **PASS**
(54 QA captures in `docs/qa/`, incl. 18 new Phase 8 captures). The
Phase 8 E2E journey test (`TestE2EJourneyPhase8`, run with `-v` for
the recorded step log) walks the full cold path on a fresh stack:
register → daily claim → oversize create refused (409) → Plus bought
with Tokens → game + container + VM created → EUR 10 Funds top-up via
signed webhook → paid workload (EUR 2) → paid snapshot (EUR 0.50,
Funds read back EUR 7.50) → ticket threaded and resolved by admin →
public status OK.

### Honest limits (the complete list)

- **Providers are FAKE.** Payments (`fake-stripe`), the sponsored-link
  network, ad creatives and the Discord bot are fake implementations
  behind real interfaces. No real money moves; no real claims pay
  out; Discord link is simulated. Swapping in real providers is
  configuration + the owner's accounts, not a rebuild.
- **Drivers are fake-tested.** The Proxmox LXC/KVM drivers are real
  code tested only against the in-repo fake Proxmox API; the Docker
  agent only against a fake Docker daemon. No real node has ever run
  them — real-node semantics (clone/task quirks, disk naming, token
  permissions, Docker volumes) are unverified.
- **docker-compose is NOT boot-tested** — this VM has no Docker
  (`docker`/`docker compose` → command not found, re-checked in
  Phase 8). The compose stack is production-shaped, not proven.
- **Postgres** is the production target and was really
  integration-tested in Phase 2; since then its changes are covered
  by sqlmock dialect tests only (see the skip note above). SQLite is
  the dev/test store.
- **Load testing at target node counts was not possible** (no nodes);
  the local substitutes are the concurrency/break-it race tests.
  Plan v2 expects real load numbers from the owner's hardware.
- **Ultra subscription deferred** (Plan v2 Phase 7 row) — it needs
  the real Stripe account.
- Proxmox API tokens / agent secrets are stored in the nodes table
  (a secrets vault is future work); the rate limiter is in-memory
  and per-process (see checklist); legal pages are template text.

### Owner gates (only the owner can supply these)

Brand name + domain (still open) · first hosting location (still
open) · at least one real Proxmox VE host + one real Docker node
host in that location · the Discord developer application (OAuth +
boost detection) · a payment provider account for Funds top-ups +
Stripe (incl. the deferred Ultra subscription) · a sponsored-link
network account · an ad network account · S3-compatible off-node
backup storage · the owner's own test of every phase, ending with
the Plan v2 Phase 8 cold-path sign-off on production hardware.

### Owner test — run it yourself

```bash
# API + panel on one port (fresh DB in ./scp.db)
cd api && go build -o /tmp/scp-server ./cmd/server
SCP_WEB_DIR=../web/dist /tmp/scp-server        # after: cd web && npm run build
# or dev mode: cd api && go run ./cmd/server   (:8080)
#             cd web && npm run dev            (:5173, proxies /api)
```
Sign in with the seeded dev admin (`admin` / `admin-dev-password`,
override with `SCP_ADMIN_PASSWORD`) for the Admin console + Nodes
pages, and register a fresh user account for the user path: claim the
daily token, link Discord (simulated), create one workload of each
kind, cross a limit and watch the 1-hour suspension land and lift,
appeal it by ticket, top up Funds (fake provider — the Wallet says
so) and buy a snapshot.

## Production checklist

Before any real deployment:

- **Database:** `SCP_DB_DRIVER=postgres` with `SCP_DB` set to a lib/pq
  DSN against a real PostgreSQL — Postgres is the production target;
  SQLite is dev-only. Back the database up off-node (S3-compatible
  storage) before and after every deploy.
- **Secrets that MUST be set** (dev defaults exist so the panel runs
  locally — they are not secrets): `SCP_ADMIN_PASSWORD` (the seeded
  admin) and `SCP_CLAIM_SECRET` (HMAC key for claim tokens, provider
  webhooks and boost events — rotating it invalidates outstanding
  claim links). Node heartbeat secrets are issued per node at
  registration; Proxmox API tokens live in the nodes table until a
  vault lands.
- **Server env:** `SCP_ADDR` (listen address), `SCP_DB`,
  `SCP_DB_DRIVER`, `SCP_WEB_DIR` (serve the built panel), plus the
  agent env on Docker nodes (`SCP_PANEL_URL`, `SCP_NODE_ID`,
  `SCP_AGENT_SECRET`, `SCP_DOCKER_URL`).
- **Provider accounts (owner-only):** Stripe + the Funds payment
  provider (replace `FakePaymentProvider` behind its interface and
  point the webhook at a public URL), the sponsored-link network,
  the ad network (banner slots are config), the Discord application
  (OAuth + boost bot feeding the signed endpoints).
- **Edge:** terminate TLS in front of the API, and ALSO rate-limit
  at the edge — the built-in limiter is in-memory, per-process, and
  keys auth attempts by client IP (behind a proxy that is the
  proxy's IP). Keep the panel host separate from workload nodes.
- **Nodes:** prepare the Proxmox VM templates at the catalogue VMIDs
  (9001 Debian 13, 9002 Ubuntu 24.04 — placeholders until matched to
  real templates), register nodes in the admin Nodes page, and run
  the Phase 2/3/4 real-node gates before trusting any driver.
- **Legal:** adopt the final Terms/Privacy/AUP text (the in-panel
  pages are templates whose figures match the implementation).
- **Rollback:** every phase is a local git commit in this repo —
  roll back by checking out the previous phase's commit and
  restoring the pre-deploy database backup. Migrations are additive
  (CREATE IF NOT EXISTS + tolerated duplicate-column ALTERs), so an
  older binary runs against a newer schema; the reverse is not
  guaranteed.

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
