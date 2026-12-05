# Hardening + Completeness Phase — Report (2026-12-05)

Owner orders implemented here: seeded test accounts; full
customisation (everything entry-based / role-based, admin-alterable
at any time, every change audit-logged with before → after);
pagination everywhere (server-side); full CRUD for every manageable
entity; multiple sponsored-link providers with on-the-spot link
generation; anti-cheat / security measures; Token → Credit
conversion at 10:1 (owner decision 2026-12-05, ratio itself a config
entry); clean URLs; and an adversarial break-it pass with fixes.

## 1. Entry-based configuration

New table `config_entries(key, value, updated_by, updated_at)`,
seeded on first use from the pre-hardening constants — **behaviour
does not change until an admin edits an entry**. `GET
/api/admin/config` lists every entry with its definition (kind,
min/max, description, default, current value, source);
`PUT /api/admin/config/{key}` validates, stores, applies **live**
(the Service's live fields are re-derived on every write: limbo
thresholds, suspension durations, claim caps/TTL, snapshot price,
Runtime grace, VM pool multiplier, …) and writes an audit entry in
the form `key: before → after` — the exact format the redesigned
audit viewer's diff renderer parses.

Catalogue (51 entries): `pool.*` (starter CPU/RAM/disk, Discord
bonus, VM multiplier), `tier.*` (Plus/Premium pool bonuses),
`rewards.*` (daily, streak every/bonus, boost 500, invite, link),
`membership.*` (token + EUR prices, period days), `store.*`
(escalation %), `funds.pack_cents` (JSON array), `paid.*` (per-thread
/ per-GB rates, minimum, included storage, period, grace),
`snapshot.*` (price, period), `runtime.*` (initial grant, grace),
`limbo.*` (stop/hibernate/delete hours), `backups.slots`,
`claims.*` (daily cap, min trip, token TTL, mint TTL, mint hourly
cap), `fraud.*` (threshold, window), `offence.window_days`,
`suspension.*` (level-1 minutes = 60 DECIDED, level-2 hours),
`invite.retention_days`, `boost.reversal_days`,
`conversion.tokens_per_credit` (default 10).

Validation rejects absurd values with clear 400s: negative prices,
a zero conversion ratio, empty/non-positive Funds packs, out-of-range
numbers, non-integer values, unknown keys (all covered by tests).

## 2. Roles & permissions

New table `roles(name, description, caps JSON, builtin, …)`. Seeded:
**admin** (all capabilities), **moderator** (panel, workloads,
claims, economy, topup, tickets open+moderate, audit view, fraud
review), **user** (panel, workloads, claims, economy, topup, tickets
open). 15 capabilities: `panel.use`, `workloads.create`,
`claims.use`, `economy.buy`, `wallet.topup`, `tickets.open`,
`tickets.moderate`, `admin.panel`, `accounts.manage`,
`config.manage`, `roles.manage`, `nodes.manage`, `audit.view`,
`grants.manage`, `fraud.review`.

Enforcement: the old `admin()` middleware now checks the
`admin.panel` **capability** (the seeded admin role holds it, so
existing behaviour is unchanged); each new admin surface is gated on
its own capability (`capAdmin`); the staff ticket queue is gated on
`tickets.moderate`, which is what lets moderators work tickets
without getting the config/roles/accounts surfaces. Accounts keep
their role **name** in `accounts.role`; role CRUD is
`GET/POST/PUT/DELETE /api/admin/roles`, assignment is
`PUT /api/admin/accounts/{id}/role`. Safeguards: builtin roles
cannot be deleted, in-use roles cannot be deleted, the last
admin-capable account cannot be demoted or deleted, unknown
capabilities are rejected. Every role create/update/delete and
every assignment is audit-logged with cap-level diffs
(`caps: config.manage on → off`).

## 3. Full CRUD matrix

| Entity | C | R | U | D | Guard on delete |
|---|---|---|---|---|---|
| Config entries | (seeded) | ✓ | ✓ | — (fixed catalogue) | n/a |
| Roles | ✓ | ✓ | ✓ | ✓ | builtin / in-use refused |
| Link providers | ✓ | ✓ | ✓ | ✓ | minted links exist → disable instead |
| Store items | ✓ | ✓ | ✓ | ✓ | purchase history → disable instead |
| Game templates | ✓ | ✓ | ✓ | ✓ | workloads use it → disable instead |
| VM templates | ✓ | ✓ | ✓ | ✓ | workloads use it → disable instead |
| Nodes | ✓ (existing) | ✓ | ✓ **new** | ✓ **new** | hosts workloads → refused |
| Accounts (admin) | ✓ **new** | ✓ | role ✓ / tier ✓ (existing) | ✓ **new, soft** | self / last admin / owns workloads refused |
| Tickets | ✓ | ✓ | status ✓, priority ✓ **new** | ✓ **new (staff)** | — |
| Workloads | ✓ | ✓ | **resize ✓ new** | ✓ | — |

Store items and both template catalogues are now **DB tables**
(`store_items`, `tpl_game`, `tpl_vm`) seeded from the code
catalogues; the public reads (`/api/store`, `/api/templates`,
`/api/vm-templates`) and the create path serve the DB entries, so
admin edits take effect for the next purchase/create. Deleting with
history is refused everywhere money or workloads are involved —
disable is the supported path, and the error says so.

**Workload resize** (`PUT /api/workloads/{id}`): name and/or
cpu/ram/disk; pool re-checked with the VM 2× rule (409 on
over-allocation), template minimums still enforced, paid workloads
re-price from config rates for the next renewal. A **running**
workload resizes live only if its driver implements the optional
`Resizer` interface; the mock/Proxmox/agent drivers do not, so the
API returns the honest error "driver … cannot resize a running
workload; stop it first, then resize" instead of pretending.

**Account delete is a soft delete** (`deleted_at`): ledgers and
audit history are never orphaned, sessions are revoked, login and
existing tokens stop working immediately (asserted in tests via
service checks).

## 4. Server-side pagination

List endpoints accept `?page=&page_size=` and then return
`{<key>: [...], total, page, page_size}`: workloads, own tickets,
admin tickets, admin overview accounts, admin audit, admin nodes,
wallet ledger entries, own audit, store history, claims history.
**Without** the params the legacy shapes are byte-identical (old
clients and the existing test suite are unaffected — asserted by a
test). Abuse values are clamped, never 500s: page < 1 → 1, size ≤ 0
→ 25, size > 100 → 100, non-numeric → defaults; a page beyond the
end returns an empty window with the true total.

## 5. Sponsored links — multi-provider + on-the-spot generation

`link_providers` entries: `{id, name, type, payout_tokens,
daily_cap, enabled, secret, config}`. Two provider **types** behind
the interface: `fake` (the dev network, labelled FAKE everywhere)
and `signed` (generic signed-callback network: completion arrives
at `POST /api/providers/{id}/callback` with
`signature = HMAC-SHA256(provider secret, token)`, verified per
provider). Provider secrets are write-only over the API — reads
never serialise them (test-asserted); an empty secret on update
keeps the stored one. Real networks remain owner-supplied accounts;
two providers are seeded (fake-link enabled, generic-signed
disabled).

Claim flow is now **on-the-spot only**: `GET /api/claims/offers`
lists enabled providers with effective payout/cap; `POST
/api/claims/link/mint` mints a unique single-use token bound to
account + provider with a **300 s** TTL (config:
`claims.mint_ttl_seconds`) and returns the sponsor URL
(`/api/claims/link/go/{token}` — an interstitial for the fake
provider; a real provider's URL in production). There are no
pre-generated or shareable links anywhere in the new flow. The
legacy start/complete endpoints remain for compatibility and keep
their original verification. Completion (either path) enforces:
token exists, state `minted`, not expired, minimum trip time, daily
cap, and a **transactional single-use flip** (`UPDATE … WHERE
state='minted'`, row-count checked under the write lock) — a racing
second completion is a replay and becomes a fraud signal.

## 6. Token → Credit conversion

`POST /api/wallet/convert {tokens, idempotency_key}`: converts at
the config ratio (default **10:1**, owner decision), whole multiples
of the ratio only (400 otherwise), both ledger legs posted under
the service write lock sharing one idempotency stem, audit-logged
(`wallet.convert`, detail `tokens: -N; credits: +M (ratio R:1)`),
and shown in both ledgers' history (reason "convert tokens to
credits"). `GET /api/wallet/convert` returns the live ratio +
max convertible amount. A replay returns the **stored** amounts —
a replay with a different amount is told what actually converted,
never what it asked for (regression-tested).

## 7. Anti-cheat / security

- Mint velocity cap per account per hour (config
  `claims.mint_hourly_cap`, default 20) — exceeding it is blocked
  and audit-logged (`claim.mint_velocity_block`).
- One completion per minted link, enforced transactionally (above);
  forged tokens land in the global audit; replayed/expired/too-fast
  completions become claim-fraud signals feeding the existing
  enforcement ladder (the battery proved this end-to-end: three
  signals → the account is suspended by the ladder).
- Per-provider callback signature verification; bad signatures are
  audit-logged (`claim.callback_bad_signature`) and pay nothing.
- Alt signals: registration IP, last-login IP, and a **hash** of the
  panel's per-browser fingerprint token are stored on the account
  (never the raw token). `GET /api/admin/fraud` (cap
  `fraud.review`) lists accounts with fraud-signal counts, review
  state, alt signals and **shared-IP peer counts** (accounts sharing
  a registration IP — the alt-account tell).
- New endpoints ride the existing rate limiter (conversion + mint
  are claim-limited per account; completions/callbacks per IP).
- Role-escalation battery: a plain user token gets **403 on every
  one of 19 admin calls** (config, roles, providers, store items,
  templates, accounts, fraud, overview, audit, grants) and 401
  unauthenticated — and the battery asserts the attempts changed
  nothing (no role/provider created, reward unchanged).

## 8. Clean URLs

The Go binary now serves the frontend through `scp.SPAHandler`:
real files served as-is, unknown non-API paths return `index.html`,
`/api/*` never falls back (404). The frontend switches from
HashRouter to BrowserRouter with a one-time `#/` → path redirect
shim for old preview links.

## 9. Break-it log (attempt → result → fix)

| # | Attempt | Result | Fix / verdict |
|---|---|---|---|
| B1 | Concurrent conversion double-spend (10 goroutines, same funds, distinct keys) | Exactly 1 success, balances 0/10, never negative | No fix needed — write lock + balance check held |
| B2 | Conversion replay with a **different amount**, same key | **BUG (found by review, regression-tested):** replay reported the *requested* amounts | Fixed: replay reads the stored ledger legs and reports them (M3) |
| B3 | Simultaneous store + membership + conversion race | Balances consistent; my first assertion forgot conversions *add* credits | Test math fixed to the full ledger identity (granted − store + conversions); platform was correct |
| B4 | Fraud battery on minted links: too-fast, replay, expired | All rejected as fraud signals; after 3 signals the ladder **suspended the account**, which broke a later test expectation (disabled-provider mint returned ErrSuspended, correctly) | Test adjusted to a fresh account + explicit assertion that the fraudster IS suspended — ladder integration proven, not a bug |
| B5 | Role escalation: user token × 19 admin endpoints | 403 on all, 401 unauthenticated, zero state changed | No fix needed |
| B6 | Moderator over-reach (config, overview) | 403; tickets queue + fraud review correctly 200 | No fix needed |
| B7 | Pagination abuse (page 0/-1/abc/99999, size 0/-5/1 000 000) | All clamped, 200s, true totals, empty window beyond end | No fix needed |
| B8 | Absurd config (negative price, zero ratio, empty packs, 0-cent pack, unknown key, non-numeric) | All 400 with clear messages; valid pack edit applies live | No fix needed |
| B9 | Delete in-use template / VM template / store item / provider / role; demote/delete last admin; delete self; delete account with workloads | All refused with explicit 400s naming the reason and the supported alternative (disable) | No fix needed |
| B10 | Resize beyond pool / absurd size / cross-account / below template minimum | 409 over-allocation / 400 validation / 404 isolation / 400 minimums | No fix needed |
| B11 | Resize a **running** workload on the mock driver | Honest 400 "stop it first" — no reservation/driver divergence | By design (Resizer interface is the live path for future drivers) |
| B12 | Concurrent config edits (8 goroutines, same key) | Last-writer-wins value applied; **all 8** edits present in the audit log | No fix needed |
| B13 | Forged provider callback signature; forged minted token; bad-secret callback | Rejected, audit-logged, pays nothing | No fix needed |
| B14 | Provider secret leak check via read APIs | Secrets never serialised | No fix needed |
| B15 | SPA fallback probing (`/api/unknown`, deep links, real files) | API 404 (no fallback), deep links → index, files served | No fix needed |
| B16 | sqlmock Postgres migrate after new tables | Initially failed: expectation list predated the hardening DDL | Extended per the repo's per-phase pattern (7 CREATEs + 5 ALTERs) |

Known limits (documented, not hidden): the Postgres integration
test remains env-gated (no DSN in this VM — same status as Phases
5–8); Proxmox/Docker drivers remain fake-tested (owner hardware
gates unchanged); the `signed` provider type is verified against
its documented HMAC scheme with a test provider — a real network's
exact postback dialect is configured per provider entry when the
owner supplies the account.

## 10. Frontend wiring (commits f61e25b, 1dddbae, 8c6ee61, 19ba939)

- /admin/settings: real entry-list editor (grouped by prefix, per-row save, inline
  server validation errors, source + updated_by/at shown). /admin/providers: full CRUD,
  write-only secret with "leave blank to keep", guard errors surfaced.
  /admin/roles: full CRUD with the live capability matrix + a roles×caps read view.
  New pages: /admin/templates (game + VM tabs, full CRUD), /admin/store-items (full
  CRUD), /admin/fraud (signals, shared-IP peers, alt signals, fingerprint prefixes).
- Admin console: account create form with role select, per-row role assignment,
  two-step account delete; nodes get edit + two-step delete; staff ticket thread gets
  a priority selector + delete.
- Wallet: Token→Credit conversion card (live ratio, credits preview, per-attempt
  idempotency key, honest replay message). Claims: offers list + "Generate link" mint
  flow with expiry countdown — no pre-generated links anywhere; the legacy
  linkStart/linkComplete client calls were removed.
- Workload detail: the Edit section is a real form over PUT /api/workloads/{id};
  409 over-allocation and the stop-first driver error surface inline.
- Server-side pagination via a useServerPagination hook (same controls/design) on:
  workloads, tickets, admin tickets, admin accounts, admin audit, admin nodes, wallet
  ledger, own activity, store history, claims history. Two honest exceptions:
  workloads/tickets fall back to local paging while search/filter/sort is active
  (those endpoints take no filter params), and payments + standing keep client paging
  (their endpoints are not paginated).
- BrowserRouter replaces HashRouter; a one-time shim rewrites old `#/...` URLs to
  clean paths. Admin nav gained Templates, Store items, Fraud (lucide icons only;
  no-emoji guard green).
- API mismatches found (reported, not silently worked around): template POST/PUT
  return {status, id} rather than the object — the UI re-fetches after save; provider
  objects carry no has_secret flag — the edit form always shows the keep-secret hint.
- Vitest 65/65 (59 baseline kept, fixtures adapted to paginated envelopes; 6 new
  hardening tests: config save + validation error, roles matrix toggle, conversion
  math, mint flow, server pagination). One transient observation: a single full-suite
  run showed 2 failures under parallel load; two subsequent full runs were 65/65
  green (same load-flake pattern seen in earlier phases). Production build passes
  (452 kB / 131 kB gzip).

## 11. Redeploy + live verification (preview, 2026-12-05)

- New API binary + web dist shipped file-by-file to ~/scp-preview/ on
  129.225.123.251 with md5 verification (binary 569ad663…, index d3292f7b…,
  JS 2b43be92…, CSS 2d6de618… — all matched). Only scp-preview was restarted;
  scp-tunnel untouched, URL unchanged:
  https://fall-brought-symposium-alien.trycloudflare.com
- The preview DB is FRESH: the previous DB was moved aside to
  data/scp.db.pre-hardening.bak and the previous web dir to web.pre-hardening.bak
  (both reversible, nothing outside ~/scp-preview/ touched).
- Demo accounts seeded on the fresh DB (throwaway preview credentials):
  - README dev admin: admin / admin-dev-password (server seed, unchanged)
  - Demo admin: demo-admin / DemoAdmin-2026! (role admin)
  - Demo user: demo-user / DemoUser-2026! (role user) — pre-loaded with grants
    (250 tokens / 120 credits / €25 funds), Discord linked (+1 GB pool), and one
    workload of each kind: game (Minecraft Paper template), container, and a PAID
    VM (Debian 13 template, €2/mo). After the verification battery its balances
    read back tokens 201 / credits 130 / funds €23.00 — exactly consistent
    (250 − 50 converted + 1 daily claim; 120 + 10 converted; 25.00 − 2.00 VM).
- Live verification battery (run on the VPS against the PUBLIC URL): 32/32 PASS —
  public index 200 with the new bundle; SPA deep link /workloads → 200; /api/status
  ok; logins as README admin, demo-admin and demo-user; demo account creation via
  the admin API; grants; Discord link; game/container/paid-VM creation; pagination
  (page 1 size 2 → total 3; page 2 → 1 item; page 99999 → empty with total 3);
  config edit live effect (ratio 10 → 5 via demo-admin, wallet info showed 5,
  converting 50 tokens paid exactly 10 credits, ratio restored to 10); claim offers
  list + on-the-spot mint (201, signed single-use URL); daily claim; workload
  resize 256 → 512 MB via PUT; demo-user 403 on config/roles/providers/fraud;
  demo-admin roles read 200; wallet balances present.

## 12. Commits (local only, never pushed)

- c770e7b M1 backend core (config registry, roles/capabilities, catalogues)
- f72a3d0 M2 HTTP surface + hardening/break-it battery + SPA fallback
- 35a5cf3 M3 conversion replay fix + extra break-it tests
- f61e25b web M1 BrowserRouter + admin CRUD pages
- 1dddbae web M2 server pagination + node/account admin
- 8c6ee61 web M3 conversion card, mint flow, resize form, ticket priority
- 19ba939 web M4 tests
- (this report)
