# Phase 8 Report — Support tickets, admin console, hardening (final build phase)

Built and tested 2026-12-04. Local git only — nothing pushed.

**THE BUILD IS COMPLETE.** Phases 0–8 are built and tested. What
remains is not code: the owner's own test of every phase (ending in
the Plan v2 Phase 8 cold-path sign-off on production hardware) and
the owner-supplied accounts/hardware listed at the end. Everything
fake is labelled fake, in this report and in the panel itself.

## Plan v2 mapping (§15 Phase 8 — "Hardening and launch")

| Plan item | Status here |
|---|---|
| Support tickets + appeals (task scope; §8 appeals route) | **Built** — tickets, threading, statuses, appeal tickets linked to standing entries |
| Admin polish (task scope) | **Built** — overview, accounts, grants UI, ticket queue, audit viewer |
| Ad banners live (site, waiting, queue pages) | Slots + config built in Phase 6; going *live* needs the owner's ad-network account — **owner gate** |
| Full abuse drill | **Automated form built** — the E2E journey refuses an oversize create (409), the ladder/appeal tests exercise suspension → appeal → lift; the timed real-hardware drill (miner signature on a real node) is the **owner gate** in the plan's own verification text |
| Load test at target node counts | **Not run** — no nodes exist in this VM; local substitutes are the race/break-it suites. Plan: numbers come from the owner's hardware |
| Terms, Privacy, AUP published, one-number rule | **Built as in-panel pages** whose figures were checked against the implementation (starter 100%/1024/10240, +1 GB Discord, 3-day Runtime, packs EUR 1/5/10, paid from EUR 2/mo, snapshot EUR 0.50, ladder 1h→24h→review→termination). Labelled template text — final legal adoption is the owner's |
| Status page public | **Built** — `GET /api/status` (no auth, aggregates only) + a public Status page linked from the sign-in screen |
| Launch checklist + rollback plan | **In the README** (Production checklist): env, secrets, Postgres, providers, edge, nodes, legal, rollback by phase commit + DB backup |
| Owner runs the full new-user path cold + written sign-off | **Owner gate** — the automated twin is `TestE2EJourneyPhase8` (below) |

## What was built

### 1. Support tickets
- Schema: `tickets` (subject, category, status, `standing_entry_id`,
  timestamps), `ticket_messages` (thread), `ticket_reads` (per-viewer
  read markers). Postgres sqlmock migration expectations extended.
- Categories: general / billing / technical / **suspension_appeal** /
  other. An appeal **must** link a standing entry, and the entry must
  belong to the filer (validated server-side) — an appeal always
  points at the exact record an admin reviews.
- Lifecycle: `open` → `awaiting_staff` / `awaiting_user` (set by
  whoever replied last) → `resolved` → `closed`. Replying to a
  resolved ticket reopens it; closed takes no replies (staff can
  reopen). Owners may close/reopen their own; resolution is staff-only.
- **Appeals work while suspended**: ticket create/reply never check
  suspension state — an appeal that required an unsuspended account
  would be useless. The Standing page grew a one-click **Appeal this
  entry** button on suspension/offence entries (its stale "tickets
  arrive later" copy was replaced).
- Notifications: in-panel unread badges (Tickets nav item, per-ticket
  "N new", and the admin's queue-wide count) from the read markers.
  **No email** — no mail provider exists; the panel says so.
  **Attachments are out of scope** and the UI says so.
- Isolation: another user's ticket is a 404 on read/reply/status —
  existence is never confirmed.

### 2. Admin console (`/api/admin/*`, Admin page)
- **Overview**: platform stats (accounts/admins/suspended, workloads
  by kind + state, nodes online/total, open tickets, ledger net
  totals + entry count) and one row per account: tier, review state,
  the **real `PoolFor` read model** (the same numbers the user sees),
  balances, suspension state, workload/ticket counts.
- **Actions reuse existing paths — no parallel implementations**:
  Suspend = the Phase 1 admin flag endpoint (`FlagSuspicious`,
  level-1 1-hour); Restore = new `AdminLiftSuspension`, a thin admin
  wrapper over the shared `liftSuspensionLocked` primitive the
  restorer and review resolution already use; Clear review = the
  Phase 6 `ResolveReview` endpoint.
- **Grants UI** for the Phase 1 grant endpoint (username, currency,
  amount, reason, generated idempotency key) — it had no UI until now.
- **Audit viewer**: cross-account audit log with filters (account by
  username or id, action prefix, from/to dates), usernames joined.
  `AuditFor` (the user's own view) is unchanged.
- **Ticket queue**: all tickets with a status filter, owner +
  unread shown, the same thread component as the user side.

### 3. Hardening
- **Rate limiting** (`ratelimit.go`): in-memory sliding window —
  register+login 30/min per IP; claim endpoints (daily, link start,
  invite) 60/min per account; the unauthenticated link-completion
  callback 60/min per IP. 429 + `Retry-After`. Limits are Server
  fields read at request time. Documented limits: per-process
  buckets (replicas multiply the effective limit) and IP keying
  behind a proxy — the README checklist tells production to also
  limit at the edge.
- **Security review, as tests** (`TestSecuritySurfacePhase8`): every
  protected route 401s without a token; admin routes 403 for plain
  users; the public status endpoint leaks no account fields; session
  tokens are stored **only** as SHA-256 hashes (asserted against the
  sessions table); passwords only as argon2id salt$hash. The Phase 4
  cloud-init password rule (write-only, never persisted/returned)
  still holds — its Phase 4 HTTP assertion remains in the suite and
  green.
- **docker-compose boot test: attempted, impossible here.**
  `docker version` and `docker compose version` both return
  `command not found` in this VM (re-checked 2026-12-04). The
  compose stack remains production-shaped and **unproven** — a
  standing limit since Phase 0, not a Phase 8 regression.

### 4. E2E regression (the journey)
`TestE2EJourneyPhase8` — fresh store + real HTTP stack, 10 logged
steps, all assertions passed (run `go test -v -run
TestE2EJourneyPhase8 ./internal/scp/` to reproduce the log):

```
step 1: registered, starter pool granted
step 2: daily claim paid 1 token(s)
step 3: oversize create refused with 409 (pool limit enforced)
step 4: Plus membership bought with Tokens
step 5: created game, container, vm (one of each kind, mock driver)
step 6: Funds topped up: EUR 10.00 via signed webhook (FAKE provider)
step 7: paid dedicated workload created, first month charged (EUR 2.00)
step 8: paid snapshot taken (EUR 0.50), Funds now EUR 7.50
step 9: ticket threaded user<->admin and resolved
step 10: public status ok
```

## Tests (all run 2026-12-04)

```
cd api && go test -count=1 ./...        → 139 PASS, 0 FAIL, 1 SKIP
                                          (133 pre-existing + 6 new Phase 8;
                                           SKIP = TestPostgresRealIntegration,
                                           env-gated, not re-run — same status
                                           as Phases 5–7, DSN unrecoverable;
                                           Phase 8 DDL is covered by the
                                           extended sqlmock migration test)
cd api && go test -race ./internal/scp/ → clean (107 s)
cd api && go vet ./...                  → clean
gofmt -l on Phase 8 files               → clean (phase7_test.go has a
                                          pre-existing nit at HEAD, untouched)
cd web && npm test                      → Vitest 46/46 (37 + 9 new)
cd web && npm run build                 → clean (301 kB / 89.8 kB gzip)
```

New Go tests (6): ticket lifecycle + cross-account isolation
(404-not-403 on read/reply/status, empty foreign list, queue +
status filters, resolve-is-staff-only, closed-ticket rules); the
appeal flow end-to-end (appeal without a link → 400, with someone
else's entry → 400, filed and answered **while suspended**, admin
lift restores, second lift 404s, the other flagged account stays
suspended); admin overview + audit viewer (stats vs seeded state,
row pool/balances, action-prefix + account + date filters, bad date
400, user lockout 403); rate limiting (4th registration → 429; 3rd
claim → 429; second account unaffected — per-account buckets);
security surface (above); the E2E journey.

New Vitest tests (9): tickets list + unread badge + create flow
(opening the thread), thread rendering (staff labelling, Resolve
staff-only), the Standing appeal button (posts the linked appeal
and navigates), admin overview rendering, the grants form posting
to the real endpoint shape, the audit viewer loading joined rows,
the status page, and the Terms figures/template note.

### Failures found and fixed during the phase
- Journey step 3 first asserted 409 for a CPU-10000 create; the API
  correctly refuses it earlier with 400 (range validation). The
  journey now oversizes *within* the valid range (200% vs the 100%
  pool) and gets the intended 409 over-allocation. Behaviour was
  right; the test's expectation was wrong.
- Journey step 6 expected 200 from the top-up checkout; it is a 201
  (a payment row is created). Fixed the expectation.
- Screenshot gate, first run: after the admin UI login the gate
  waited for the dashboard's `.stat-grid` — but the SPA keeps the
  last-visited page across logout/login, so the admin landed back on
  Tickets. The gate now waits for the Admin nav entry. App behaviour
  is by design; the gate's assumption was wrong.

### Screenshot gate (owner requirement: refined + responsive)
`tools/screenshot/shoot8.mjs` against the real stack (fresh DB,
built `web/dist`): per width it registers a QA user through the UI,
seeds a ticket + staff reply through the real API, captures the
Tickets list (nav badge + "1 new" visible), the thread, the admin
console (stats + accounts), the audit viewer, and — through the
public logged-out path — the status page and Terms. All 18 captures
read back and checked: `docs/qa/{tickets,ticket-thread,admin,
admin-audit,status,terms}-p8-{1440,768,390}.png` — **gate PASS**
(54 QA screenshots total).

## Real vs fake (honest limits — final list)

- **Fake providers, real logic**: payments, link network, ad
  creatives, Discord (link simulated; boost endpoint signed but no
  bot). No real money moves anywhere.
- **Fake-tested drivers**: Proxmox LXC + KVM against the in-repo
  fake API; Docker agent against a fake daemon. Real-node tests
  remain owner gates (now incl. snapshot endpoints).
- **Compose never boot-tested** (no Docker in this VM — attempted
  again this phase, see above).
- **Postgres**: really integration-tested in Phase 2 only; Phases
  3–8 schema changes are sqlmock-covered, SQLite-exercised.
- **Load test**: not run (no nodes); concurrency is covered by the
  race/break-it suites instead.
- **Ultra subscription**: deferred since Phase 7 (needs real Stripe).
- Node secrets live in the nodes table (vault = future work);
  template VMIDs 9001/9002 are placeholders; the legal pages are
  templates for the owner to adopt.

## What's next

Nothing in the build plan. The remaining gates are the owner's:
brand/domain, first location, real Proxmox + Docker hosts, Discord
app, Stripe + payment/link/ad provider accounts — and the owner's
own test of every phase, ending with the Plan v2 Phase 8 cold-path
run on production hardware and written sign-off. Only then does the
platform open.
