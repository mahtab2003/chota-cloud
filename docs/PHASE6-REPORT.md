# Phase 6 Report — Memberships, Resource Store, Claim Centre, Enforcement Ladder

**Date:** 2026-12-04 · **Repo:** `~/workspace/single-cloud-platform` (local git only, never pushed)
**Plan mapping:** Plan v2 §15 Phase 6, economy sections §10–§12, membership entity §14,
enforcement ladder §8 (L1 DECIDED by owner; L2–L4 labelled RECOMMENDED in the plan).

## What was built

### 1. Memberships (real account state)
- Accounts carry `tier` plus membership source (`tokens` | `cash_fake` | `admin`),
  start/end timestamps, auto-renew flag — the §14 membership entity.
- **Token purchase:** Plus **15 Tokens / 30 days**, Premium **30 Tokens / 30 days**
  (COPIED from the reference panel via Plan v2 §11). Re-buying **stacks** 30 days
  onto the current end. Purchases are idempotency-keyed: a replay returns the
  current status without spending or extending.
- **Pool effect:** while active, Plus adds +50% CPU / +512 MB RAM / +5 GB disk,
  Premium +100% / +1 GB / +10 GB (RECOMMENDED figures — the plan names membership
  expiry as a pool-shrink cause but publishes no tier pool numbers). The Phase 5
  hooks now read the **real** tier: start-queue priority and the Runtime rate
  (1 token = 2 days at Plus+) both follow purchases, not an admin field.
- **Expiry / downgrade:** settlement runs on login, on session auth, and in the
  worker tick. With auto-renew ON and enough Tokens it renews (spend + extend
  from the old end); otherwise the account downgrades to Free, a standing note is
  written, and the **allowance-cut settler** (Plan v2 §4) shrinks over-pool
  workloads — per dimension, largest-above-floor first, toward floors
  25% CPU / 512 MB RAM / 1 GB disk — each cut audit-logged. Nothing is deleted.
- **Cash path:** a `PaymentProvider` interface with a **FAKE provider only**
  (`fake-stripe (no real payments)`): checkout creates a pending claim, the
  signed callback grants the membership (source `cash_fake`), callback replays
  are no-ops, bad signatures are rejected. Prices: Plus €3/mo, Premium €5/mo
  (RECOMMENDED). No real payment account exists — owner gate.

### 2. Resource Store
- Catalogue (Plan v2 §11, v2-rescaled): **+50% CPU 75 Cr** (cap 6),
  **+512 MB RAM 52 Cr** (cap 8), **+5 GB disk 42 Cr** (cap 10).
- **Escalation:** price at step n = ceil(base × 1.1ⁿ) — CPU runs 75, 83, 91, …
  The API exposes `current_price_credits` (what the next purchase costs) and
  `next_price_credits` (the one after); the panel shows both.
- **Atomicity:** the ledger spend and the purchase row happen inside one
  write-locked transaction unit — a failed spend leaves no row and no pool
  increase (pool totals are derived from purchase rows). Idempotency-keyed
  replays return the original purchase. Full purchase history is served and shown.

### 3. Claim Centre
- **Daily claim:** 1 Token per UTC day, idempotent (the claim row id is derived
  from account + day). 7-day streak pays a **+5 Token** bonus (Plan v2 §12).
- **Sponsored links:** start issues a single-use verification token (only its
  SHA-256 hash is stored; 2 h TTL). Completion requires a minimum 30 s trip,
  pays **1 Token**, hard cap **10/day** (COPIED). Replayed / expired / too-fast
  completions pay nothing and record a **claim-fraud signal**; forged tokens are
  rejected and audit-logged globally (unattributable). The link network is a
  **FAKE provider** (`fake-link-provider`) behind the same token flow the real
  network callback will use.
- **Ad banners:** slots served from panel config (`GET /api/banners`), rendered
  on the Dashboard and the start/waiting surface (Workloads create card). Free
  sees both slots, Plus only the start slot, Premium none (Plan v2 §11).
  Creative is a **FAKE house-ads provider**, honestly labelled "Advertisement".
- **Discord boost:** signed bot-shaped endpoints
  (`POST /api/providers/discord/boost`, `.../boost-ended`, HMAC over the
  payload, key = `SCP_CLAIM_SECRET`). One claim per boost id, pays
  **500 Tokens** (DECIDED). A boost ending **within 14 days reverses** the 500
  Tokens via a compensating ledger entry (may drive the balance negative —
  clawback is not blocked by spending); after 14 days the payment stands.
  A reversed boost id can never be re-claimed.
- **Invites (Plan v2 §12 includes them):** invite a registered user → **25
  Credits** after a **7-day retention hold**, settled by the worker/read path;
  an admin reversal endpoint claws the payout back on alt/merge findings.
- **No surveys / CPX anywhere** — the Claim Centre page states it in words and
  a frontend test asserts no CPX string renders.

### 4. Enforcement wiring
- One offence path (`RecordOffence`) drives the ladder (Plan v2 §8):
  **L1 = 1-hour suspension** (DECIDED — the Phase 1 behaviour, now level-tagged),
  repeat within **30 days → L2 = 24-hour suspension**, third → **L3 = account
  review** (suspension with no automatic end; `review_state='review'`; an admin
  resolves it clear or terminate), **illegal class → L4 = termination**
  (login and existing sessions stop working immediately).
- Signals feeding it: repeated over-allocation attempts (Phase 1 counter, now
  routed into the ladder), claim-fraud signals (**3 within 24 h = one offence**),
  and an **alt-signal placeholder** (`alt_signal` field + endpoint-shaped service
  call) for the future device/IP correlation.
- Every step writes standing + audit entries. The panel **Standing page** shows
  the level, the review/terminated state, the ladder explainer and the
  appeal-via-ticket note (ticket creation itself is a later phase, per scope).

### 5. Panel UI
- New pages: **Membership** (current plan, days left, auto-renew toggle, tier
  cards, fake-cash checkout box), **Resource Store** (items with owned/cap,
  current + next price, history table), **Claim Centre** (daily claim with
  claimed state + streak, link start/complete flow with cap counter, boost
  status, invite form + counts, recent claims).
- Wallet gains a membership summary card; the topbar chip shows the real tier
  and review state; the suspension banner shows the ladder level; the Standing
  page is the appeals/read view. Mobile bottom nav scrolls horizontally now
  that it carries 8–9 entries.

## Test evidence (exact commands, run 2026-12-04)

| Command | Result |
|---|---|
| `cd api && go test -count=1 ./...` | **ok** — 110 tests PASS across `internal/scp` + `internal/agent` (82 pre-Phase-6 + **28 new**) |
| `go test -race -count=1 ./internal/scp/` | **ok** (75.9 s) — includes concurrent store buys racing one balance, 10× concurrent daily claims, 8× concurrent completions of one link token (exactly one pays) |
| `go vet ./...` / `gofmt -l .` | clean / no files |
| `cd web && npm test` | **30/30** Vitest (24 prior + **6 new** in `phase6.test.tsx`) |
| `npm run build` | clean (tsc + Vite) |
| Screenshot gate `tools/screenshot/shoot6.mjs` | **9 captures** (membership/store/claims × 1440/768/390) against the real stack, seeded through the real API; all 9 read back and reviewed — see below |

New Go tests (`api/internal/scp/phase6_test.go`, 28): membership buy/stack/
insufficient/auto-renew/auto-renew-insufficient/expiry-downgrade-with-settler/
fake-cash-callback (incl. bad signature + replay); store escalation math
(75→83→91), atomic spend failure, cap + replay, concurrent-buy race; daily
claim idempotency + UTC day boundary + streak bonus + concurrency; link claim
pay-once, replay-is-fraud, forged/expired/too-fast, daily cap, concurrent
same-token; boost 500-once, unsigned rejection, 14-day reversal (incl.
clawback after spending), kept-after-14-days; invite hold/payout/reversal;
ladder L1→L2→L3→review-clear, illegal→termination (login + session refused),
fraud-signal threshold → offence, alt signal; one HTTP surface test.

## Failures found and fixed during the phase
1. **Store price label bug (caught by the screenshot gate):** the panel first
   displayed `next_price_credits` as the purchase price — a fresh account was
   shown "83 credits" for a first CPU purchase that actually costs 75. The API
   semantics are `current_price_credits` = price of the next purchase,
   `next_price_credits` = the one after. Panel fixed to show both, labelled;
   re-shot and verified (75 / 58→63 / 42 on the captures).
2. **Frontend/API shape drift (caught by the first screenshot run):** the
   Claim Centre page was written against assumed field names
   (`links_completed_today`, `recent_claims`, claim `kind`, banner `cta`/`url`)
   while the API serves `links_today`, `claims`, claim `type`, banner `label`.
   The page hung on "Loading…". Types and page aligned to the real API;
   Vitest fixtures updated to the real shapes; gate re-run green.
3. One pre-existing Vitest assertion (`App.test.tsx`) expected the old topbar
   chip text; the chip now includes the tier by design — assertion updated.

## Real vs fake — plainly
- **Real:** membership state machine, token purchases, pool math, allowance-cut
  settler, store pricing/caps/atomicity, claim verification tokens, boost
  bookkeeping + reversals, invite hold/payout/reversal, enforcement ladder,
  audit/standing records. All of it runs against the real API in tests and in
  the screenshot gate.
- **FAKE providers behind real interfaces:** payments (`FakePaymentProvider`,
  HMAC-signed callbacks, no money moves), sponsored links (`fake-link-provider`
  destination; the token verification flow is the real one the future network
  callback will use), ad creatives (`fake-house-ads`), Discord boost delivery
  (signed endpoint exists; no Discord bot exists yet), Discord link (simulated
  since Phase 1). Swapping any of them is a provider implementation + config,
  not a redesign.
- **Still fake from earlier phases:** all provisioning drivers are tested
  against fakes (fake Proxmox API, fake Docker daemon, mock); the Postgres
  driver is sqlmock-tested only (real-PG integration test remains env-gated
  and skipped — embedded-PG password unrecorded).

## Honest limits
- Tier pool bonuses (+50/+512/+5120, +100/+1024/+10240) are RECOMMENDED
  figures — Plan v2 does not publish tier pool numbers.
- Fraud thresholds (3 signals/24 h), the 30 s minimum link trip and the
  2 h token TTL are operator-tunable service config with the defaults above;
  the plan fixes the cap (10/day) and reward (1 Token), not these internals.
- The link completion callback is unauthenticated by design (the token is the
  credential) — with the real network this becomes their postback URL; the
  token is single-use, hashed at rest, and TTL-bound.
- docker-compose was not boot-tested (no Docker in this VM) — unchanged from
  earlier phases.
- Owner gates unchanged: brand/domain, first location, real Discord app/bot,
  real payment (Stripe), link-network and ad-network accounts, real
  Proxmox/Docker nodes.

## What's next — Phase 7 (money)
Per Plan v2 §15: real Funds top-up via the payment provider (Stripe-shaped,
owner supplies the account), paid dedicated workloads, paid VPS snapshots —
the Funds ledger and the provider interface from this phase are the seams.
Support tickets (the appeals note on the Standing page points at them) belong
to the support phase that follows.

## Commits (local only)
- `222e7c5` — Phase 6 backend: memberships, Resource Store, claim centre,
  enforcement ladder, allowance-cut settler
- `36cfdbc` — Phase 6 panel: Membership/Store/Claim Centre pages, banner
  slots, wallet + standing integration
- (this commit) — Phase 6 screenshot gate (9 captures) + price-label and
  API-shape fixes + this report + README status
