# Phase 7 Report — Money: Funds top-ups, paid workloads, paid snapshots

Built and tested 2026-12-04. Local git only — nothing pushed.

**THE PAYMENT PROVIDER IS FAKE.** `fake-stripe` moves no real
money: top-up checkouts are local records and the only way Funds
arrive is a signed callback that nothing outside a test/dev setup
can produce for real. Every money surface in the panel says so
(Wallet top-up card, `/api/money`, the checkout response). Real
Stripe is an **owner gate** (account + keys + a public webhook
URL). Everything else in this phase — pricing, exactly-once
crediting, refunds, billing lifecycle, snapshot billing — is real
logic behind the provider interface, tested end to end.

## Plan v2 mapping (every figure labelled)

| Item | Figure | Label | Source |
|---|---|---|---|
| Top-up packs | EUR 1 / EUR 5 / EUR 10 | **COPIED** | Plan v2 §12 rail 3 ("Funds top-ups EUR 1/5/10") |
| Custom top-up amounts | not offered (packs only) | **COPIED by silence** | the plan names packs and no custom amount |
| Paid price | from EUR 2/month; CPU EUR 1/thread/month; RAM EUR 1/GB/month; 100 GB storage included | **COPIED** | Plan v2 §12 rail 3; matches the live switched.cloud paid builder observed 2026-12-04 |
| Paid = no pool, no Runtime, no queue, no limbo, no allowance cuts, not suspended by enforcement | — | **COPIED** | Plan v2 §10 ("Paid workloads are not suspended"), §12 |
| Unpaid at renewal | suspended → deleted 3 days later | **COPIED** | Plan v2 §10 ("Unpaid at month end: suspended, deleted 3 days later") |
| Billing period | 30 days | **RECOMMENDED** | the plan bills monthly; the rest of the platform (memberships) already uses 30-day periods |
| Snapshot price | EUR 0.50 per snapshot per 30-day month | **RECOMMENDED** | Plan v2 §4: "Snapshot retention is a paid add-on billed from Funds" — no price/period published, so per-snapshot monthly was chosen (the task's default) |
| Snapshot unpaid rule | a failed renewal deletes the snapshot in the same worker pass (no grace) | **RECOMMENDED** | the plan names no snapshot grace; the deletion is audit-logged and noted on the user's standing record |
| Refund rule | see below | **DECIDED here** (task instruction) | — |
| Ultra subscription | **not built — deferred** | — | Plan v2's Phase 7 row also names Ultra; it was not in this phase's dispatched scope (it needs the real Stripe account anyway). Flagged for the owner |

**Refund rule (documented choice).** A top-up refund is
**blocked while the account's Funds balance is below the top-up
amount** — the money was already spent, and the append-only ledger
cannot go negative. The block reason is recorded on the payment
row (`refund_blocked_reason`, shown in the user's payment history
and to admins), written to the audit log, and added to the user's
standing record; it clears automatically once the balance covers
the amount again. A successful refund posts a compensating ledger
entry (`funds top-up refund (reversal)`) — history is never
rewritten — and re-refunding is an idempotent no-op. Refunds are
admin-only (`POST /api/admin/payments/{ref}/refund`, 409 with the
reason when blocked).

## What was built

### 1. Funds top-up (real flow, fake provider)
- `POST /api/wallet/topup {amount_cents}` — accepts exactly the
  plan's packs (100/500/1000); creates a `payments` row (state
  `pending`) and a provider checkout through the extended
  `PaymentProvider.CreateTopupCheckout`. Fake refs are prefixed
  `faketopup_`.
- `POST /api/providers/fake-pay/webhook {ref, payload, signature}` —
  HMAC-signed provider callback (same signing scheme as the Phase 6
  cash checkout). The Funds credit is keyed
  `funds-topup-<provider payment_id>` in the append-only ledger, so
  **replayed callbacks credit exactly once**; a second, different
  payment id for an already-paid checkout is rejected; `failed` /
  `cancelled` are terminal and credit nothing; a forged signature
  is rejected and audit-logged.
- `GET /api/money` (public money config: packs, paid pricing,
  snapshot price, provider + FAKE warning), `GET /api/payments`
  (the user's payment history incl. refund block reasons).
- Refund flow as above.

### 2. Paid dedicated workloads
- Create with `"paid": true`: price from the plan formula
  (ceil threads × EUR 1 + ceil GB × EUR 1, EUR 2 floor, disk must
  fit the included 100 GB). The first month is charged **inside the
  create critical section, before provisioning**; insufficient
  Funds → nothing charged, nothing created; a driver failure
  refunds via a compensating ledger entry. Paid workloads skip the
  pool check, the Runtime gate and the capacity queue.
- Exemptions wired everywhere the free rules live: pool accounting
  (`Cost()` = 0, `PoolFor` reads the persisted flag), Runtime burn
  and holds, the limbo idle policy, the membership allowance-cut
  settler, and enforcement suspension (`suspendLocked` only touches
  `paid=0` rows). Account-level suspension still blocks *new*
  creates — paid or free — by design; existing paid workloads keep
  running through it.
- `PaidBillingTick` (in the 30 s worker): renewals charged with
  key `paid-renew-<id>-<period>`; insufficient Funds →
  `past_due`: workload stopped, audit + standing entries, retried
  every tick — a top-up resumes billing automatically for a fresh
  period (the workload stays stopped until the user starts it);
  still unpaid after the plan's 3-day grace → **deleted**
  (driver + backups + snapshots + row), audit-logged.
  Cancellation (`POST /api/workloads/{id}/cancel`) stops renewal:
  the workload runs to the period end, then is stopped and
  deleted, never charged again.
- Panel: "Paid dedicated" toggle in the create form with the live
  EUR price (same formula in the client, unit-tested against the
  API's), the Funds-balance guard (Create disabled with the reason
  shown), Paid badge + price + renewal date on cards, past-due
  warning with the deletion date, cancelled note, Cancel renewal
  button.

### 3. Paid VPS snapshots
- `SnapshotDriver` interface with three implementations behind the
  existing provisioner split: **Proxmox** (native snapshot API —
  `POST/DELETE .../snapshot[/{name}]`, `POST .../snapshot/{name}/rollback`,
  `GET .../snapshot`; `vmstate=0` — disk state only; create failure
  cleans up the half-made snapshot; guest must be stopped to roll
  back, so the service stops it first and leaves it stopped),
  **mock** (records fake snapshots), **agent** (returns a clear
  "not supported on Docker agent nodes yet" — game workloads keep
  using Phase 5 backups; snapshots are for containers/VMs).
- The fake Proxmox API gained matching snapshot endpoints for LXC
  and QEMU with failure injection.
- Service: create charges the monthly price atomically with the
  driver call (driver failure → compensating refund; insert
  failure → driver delete + refund), idempotency key replays the
  existing snapshot uncharged; restore and delete via the driver;
  deleting a workload deletes its snapshots (driver + rows).
  `SnapshotBillingTick` renews monthly (key
  `snapshot-renew-<id>-<period>`); an unpayable renewal deletes
  the snapshot per the documented rule above.
- Panel: every container/VM card now carries a Snapshots section —
  the Phase 5 plain sentence stays verbatim ("Backups are not
  included for containers/VMs on the free tier — snapshots are a
  paid add-on") and directly under it sits the purchase flow it
  pointed at: price, list, take (charged), restore, delete.

### Schema
`payments` and `snapshots` tables; workloads gained `paid`,
`price_cents`, `billing_state`, `next_charge_at`, `past_due_since`.
Postgres sqlmock expectations extended (new tables + 5 ALTERs);
the env-gated real-Postgres test was **not** re-run (DSN
unrecoverable, same status as Phases 5–6).

## Tests (all run 2026-12-04)

```
cd api && go test -count=1 ./...     → 133 PASS, 0 FAIL, 1 SKIP
                                       (110 pre-existing + 23 new Phase 7;
                                        SKIP = TestPostgresRealIntegration,
                                        env-gated, not re-run — see above)
cd api && go test -race ./internal/scp/  → clean (57.3 s)
cd api && go vet ./... && gofmt -l .  → clean
cd web && npm test                    → Vitest 37/37 (30 + 7 new)
cd web && npm run build               → clean
```

New Go tests (23) cover: price math vs the plan figures (incl. the
EUR 2 floor, ceil rounding, >100 GB rejection); top-up exactly-once
across webhook retries; forged signature; failed/cancelled credit
nothing and are terminal; second payment id rejected; pack
validation; **16 concurrent identical webhooks → exactly one
credit**; refund reversal with both entries in history + idempotent
re-refund; **refund blocked-when-spent** (reason recorded +
standing-visible) then unblocked after a top-up; paid create
atomicity (insufficient Funds → no charge, no workload, driver
untouched); driver-failure refund; **8 concurrent paid creates →
exactly one winner, balance never negative**; renewal timing (no
charge at 29 days, charge at 30, re-tick no double); past-due →
stopped → alive at +2 days → deleted at +3; past-due auto-resume
after top-up; cancel → idempotent, runs to period end, deleted,
never recharged; paid exemptions (pool/Runtime/suspension/limbo);
snapshot lifecycle on the mock (charge, idempotent replay,
restore, delete, cross-account 404); snapshot with insufficient
Funds creates nothing; snapshot renewal + unpaid deletion;
snapshots rejected for game workloads (pointing at backups);
snapshot lifecycle against the fake Proxmox API (create/list/
rollback/delete + injected-failure refund); the full HTTP surface.

New Vitest tests (7) cover: the client price formula vs the API's;
Wallet packs + FAKE warning + checkout start + pending payment row;
blocked-refund reason rendering; paid toggle live price + Funds
guard disabling Create; paid badge/renewal/past-due rendering +
Cancel renewal visibility; snapshots section (plain sentence,
price, list, actions).

### Failures found and fixed during the phase
- `TestPaidWorkloadExemptions` first failed with "account
  suspended": the test created its workloads *after* flagging the
  account. Reordered (create first, then flag) and the restore step
  made explicit. The behaviour it exposed is by design and is now
  documented: an account suspension blocks new creates, paid or
  free, while existing paid workloads keep running.
- Screenshot-gate setup: the first run's `text=€7.50` wait matched
  two elements (stat + sidebar) and timed out in strict mode; the
  selector was made specific (`.stat .v:text-is(...)`). One shell
  mishap (a `pkill` pattern matched the command's own shell) cost
  one restart of the QA server; no code impact.
- One `gofmt` fix in `config.go` before the final run.

### Screenshot gate (owner requirement: refined + responsive)
`tools/screenshot/shoot7.mjs` against the real stack (fresh DB,
built `web/dist`): per width it registers a QA user through the UI,
completes a EUR 10 top-up through the **real signed-webhook flow**
(HMAC computed in the script), creates a paid container and a free
container with a paid snapshot, then captures Wallet + Workloads.
Funds read back exactly EUR 7.50 (= 1000 − 200 − 50) at every
width; the ledger shows all three entries with reasons; the paid
card shows badge, price, renewal date and Cancel renewal; the
snapshot shows with its price and renewal. Captures read back and
checked: `docs/qa/wallet-p7-{1440,768,390}.png`,
`docs/qa/workloads-p7-{1440,768,390}.png` — **gate PASS** (6 new
captures; 36 QA screenshots total).

## Real vs fake (honest limits)

- **Provider: FAKE.** No real money moves anywhere; no Stripe
  account exists (owner gate). The webhook is genuinely signed and
  verified, and the crediting logic is production-shaped.
- **Proxmox snapshots: fake-API tested only.** The driver speaks
  the real Proxmox snapshot API shape and the fake implements the
  same endpoints, but no real node has run them (the Phase 2/4
  real-node gate still stands).
- **Docker agent nodes:** snapshots return an explicit
  "not supported" — no fake success.
- Paid workloads on the mock driver are full-fidelity; on real
  drivers they inherit the Phase 2–4 caveats.
- The real-Postgres integration test remains un-run since Phase 2
  (recorded limitation, not a Phase 7 regression).

## What's next

- **Phase 8** (Plan v2 §15): support tickets (the Standing page's
  appeals note already points at them), admin polish, final
  hardening pass.
- Owner gates unchanged: brand/domain, first location, real
  Proxmox node (now incl. snapshot endpoints), real Docker node,
  real Discord app/bot, real Stripe (incl. the deferred **Ultra**
  subscription), real link/ad networks — and the owner's own test
  of every phase.
