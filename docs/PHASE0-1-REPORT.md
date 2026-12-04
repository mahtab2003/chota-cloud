# Phase 0 + Phase 1 — Build & Test Report

Built 2026-12-04 in this VM. Every result below is from a command actually
run here; commands and outputs are recorded as-run. Nothing in this report
is claimed without a run behind it.

## Environment (checked first, adapted honestly)

| Tool | Result |
|---|---|
| Go | **not installed** → installed Go 1.24.4 from go.dev into `~/workspace/tools/go` |
| Node / npm | v24.22.1 / 10.9.4 ✓ |
| Docker | **not available** → docker-compose written, **NOT boot-tested** |
| PostgreSQL | **not available** → SQLite used for dev/tests behind the `Store` repository layer; Postgres remains the documented production target (compose file + README). No Postgres test is claimed. |
| sqlite3 / gcc | 3.45.1 / 13.3 ✓ (cgo SQLite driver) |
| Browser for screenshots | Playwright's Chromium CDN failed twice through the egress proxy → used **Chrome for Testing 158.0.8127.107** (headless shell) direct from Google storage + `playwright-core` |

## What was built

### Phase 0
- Repo layout `api/`, `web/`, `docs/`, README with run instructions, `.gitignore`, local git with per-milestone commits.
- Design system in `web/src/theme.css`: dark-first tokens, refined shell —
  persistent sidebar with **live pool meters**, topbar, card content;
  responsive: sidebar narrows ≤1023px, **hidden + bottom navigation <640px**,
  **tables collapse to cards**, **44px touch targets** on mobile.
- `docker-compose.yml` (db + api + web, Dockerfiles + nginx proxy) —
  syntax-reviewed only, **not boot-tested** (no Docker in this VM).

### Phase 1 (backend, real logic)
- **Accounts**: register/login/logout, argon2id password hashing, opaque
  bearer session tokens (SHA-256 hashed at rest, 7-day expiry, revoked on
  logout). Choice documented in README.
- **Starter pool (DECIDED)**: exactly CPU 100%, RAM 1024 MB, disk 10240 MB on
  signup. Discord link (simulated OAuth — see Limits) adds **+1024 MB RAM**.
- **Pool accounting**: workloads reserve from the pool; any create that would
  exceed any dimension is rejected (409 with the dimension); **VMs reserve 2×**.
- **Workloads**: CRUD + lifecycle (create → stopped → running → stopped →
  deleted; suspended state) for kinds game/container/vm through the
  `Provisioner` interface with a working thread-safe **mock driver**
  (call-logged, failure-injectable).
- **Ledgers**: credits/tokens/funds, append-only, balance = SUM(entries),
  negative-balance spends rejected, **idempotency keys** (replay returns the
  original entry, never double-applies), admin-only grant endpoint.
- **Enforcement (DECIDED)**: flag (admin or automatic after 5 over-allocation
  attempts in 10 min) suspends **all** workloads for **exactly 1 hour** —
  suspension record with reason + `ends_at`, audit entry, standing entry;
  actions blocked while suspended; **auto-restore** on the next authenticated
  touch after expiry (workloads → stopped, standing + audit entries written).
- **Audit log**: register, login/logout, discord link/unlink, workload
  create/start/stop/delete + rejected creates, ledger credit/debit +
  rejected spends, enforcement start/lift — all recorded and API-exposed.
- Seeded dev admin: `admin` / `admin-dev-password` (env-overridable, README).

### Frontend
Auth screen, dashboard (live pool stats, Discord link card), workloads page
(create form + lifecycle cards), wallet (balances + ledger table→cards),
standing page, audit page — all wired to the real API; pool meters refresh
every 15 s.

## Test evidence (exact commands, as run)

### Go — `cd api && go test ./...`
- **17 tests, 17 PASS, 0 FAIL** (`ok scp/api/internal/scp`), `go vet` clean.
- Coverage: starter pool exact 100/1024/10240 · Discord +1024 (spendable,
  removed on unlink) · over-allocation rejected per dimension (cpu/ram/disk)
  with nothing persisted · exact-fill boundary · **VM 2× reservation**
  (50/512/5120 VM = whole pool) · lifecycle + provisioner call log · injected
  provisioner failure persists nothing · ledger rules (idempotent grant and
  spend replays, overspend rejected, currency isolation, validation) ·
  suspension lifecycle on a fake clock (exactly 1 h; blocked at +59 m;
  restored at +61 m; standing + audit entries) · 5× over-allocation
  auto-suspension · validation break-it set (bad usernames, short passwords,
  duplicate username, bad kind, zero/negative/astronomical sizes).
- Break-it concurrency:
  - `TestConcurrentCreateRaceOnlyOneWins` — 16 goroutines racing for the
    whole pool: **exactly 1 winner**, pool exactly full, never over.
  - `TestConcurrentLedgerSpendsNeverNegative` — 20 concurrent spends of 10
    against 100 tokens: **exactly 10 succeed**, final balance 0, never negative.
  - `go test -race -run Concurrent ./internal/scp/` → **ok (9.9 s), no races**.
- HTTP integration (httptest): full auth flow (401s, logout revocation,
  garbage token), pool totals over HTTP, workload lifecycle, cross-account
  isolation (404), admin grant role enforcement (user 403 / admin 200),
  500-token grant + replay, overspend 409, suspension bypass attempts
  (create/start/spend all **403**) and auto-restore after clock advance.

### Live smoke test (real binary, curl)
Built `go build ./cmd/server`, ran on :18080 with a fresh DB and curled the
whole flow: healthz ok · register · pool = 100/1024/10240 · create container
201 · over-alloc **409** · Discord link → pool RAM **2048** · admin grant
500 tokens · wallet shows 500 tokens. All as expected.

### Frontend — `cd web`
- `npm run build` → **PASS** (tsc + vite; dist 239.5 kB / 74 kB gzip).
- `npm test` (Vitest) → **5/5 PASS**: PoolMeters rendering/width-clamp/ARIA
  (3) + App shell session-restore and auth-screen tests (2).

### Screenshot gate — `tools/screenshot/shoot.mjs` (Chrome for Testing)
Dashboard + workloads captured at **1440, 768 and 390 px** against the real
stack (real registration through the UI), saved in `docs/qa/`, and visually
read back: 1440 — sidebar + live pool meters + stat cards clean; 768 —
narrower sidebar, form grid adapts; 390 — cards stack, bottom nav present,
no sidebar. **Gate: PASS.**
- The gate **caught a real crash**: after login the app rendered a blank
  page (React error #310). Root cause: `useCountdown` was called after
  `App`'s early returns, changing hook order when the account loaded.
  Fixed by hoisting the hook above the returns; regression test added
  (`App.test.tsx`) and passing.
- Also fixed during the build: TS error (missing `StandingEntry` import)
  and a Vitest cleanup issue (renders leaking between tests).

## Honest limits — simulated vs real

- **Provisioning is a mock driver.** No real VM/container exists yet;
  Proxmox (LXC/KVM) and Docker node-agent drivers are Phase 2+ behind the
  same interface.
- **Discord link is a simulated OAuth callback** (labelled in the UI and
  README): it records a username as linked. The +1 GB pool effect is real.
  A real Discord app is an owner-supplied credential (later phase).
- **Database is SQLite** in dev/tests. The `Store` layer isolates SQL, but
  the Postgres driver swap + migration parity is **not yet done or tested**.
- **docker-compose is not boot-tested** (no Docker in this VM).
- Suspension auto-restore is lazy (checked on authenticated requests), not
  a background timer — behaviour is identical for users, noted for Phase 2.
- Funds are stored as EUR cents; no payment provider is integrated (Phase 6).
- No surveys/CPX code exists anywhere — by owner decision, not omission.

## What's next (Phase 2)

Real drivers behind the `Provisioner` interface (Proxmox LXC first), the
Postgres driver for `Store`, a background suspension-restorer, and node
registration/telemetry — per Plan v2 §Phases.
