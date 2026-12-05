# Design2 report — zinc app redesign + "make it feel alive" (2026-12-05)

Owner feedback addressed: "boring ui, use zinc dark colors, proper
padding, mobile application style interface on mobile screens and
desktop app style on desktop, use custom designs for all web ui
elements such as tables, scrollbars and other elements, implement mock
and real stuff everywhere so system is actually usable instead of
boring stuff."

## Scope A — zinc design system (frontend)

**Palette (Tailwind zinc, dark-only — this UI has never had a light
mode):** app background zinc-950 `#09090b`; sidebar zinc-925 `#101012`;
cards zinc-900 `#131315`; raised/inset zinc-900 `#18181b`; hover
zinc-800 `#27272a`; borders `#26262a` (soft `#1b1b1e`, strong zinc-700
`#3f3f46`); text zinc-100 `#f4f4f5`, secondary zinc-300, muted zinc-400
`#a1a1aa`, faint zinc-500. **Accent:** the existing indigo-blue family
kept and tuned to sit on zinc — `#6d8dff` (strong `#9db1ff`, deep
`#4a67d6`) — because every state colour, badge and chart already keys
off it; on zinc-950 it reads as a calm desktop-app blue rather than
the old saturated web blue. Semantic colours (ok/warn/danger/info) are
unchanged in hue, re-checked against the new surfaces.

**Spacing discipline:** content max-width 1480px; page padding 32px
desktop / 28px tablet / 16px mobile; card padding 20–22px; section gap
20px; stat grids use minmax tracks so nothing crams or floats.

**Custom-styled elements (no default browser chrome):** thin zinc
scrollbars (webkit + Firefox `scrollbar-color`, page + inner areas +
offcanvas + command menu); tables — zinc header row, row hover,
divider-only rows, rounded container, sticky header on long tables
(`.tall`, applied to audit/activity/wallet/admin accounts), custom sort
carets; selects with SVG chevron; custom checkbox (SVG tick) + toggle
switch variant (Providers/Templates/Store-items Enabled toggles);
custom radio + range; buttons with hover/active/focus-visible/
disabled states; badges/chips; tabs; pagination; modal + drawer;
toasts; skeleton shimmer; refined pool/Runtime meters (track + fill +
sheen); sidebar pool card with its own inner scrollbar + mask fade.

**Desktop (≥1024px) — desktop-app feel:** fixed app shell, 56px top
command bar with the page title, a **command search** ("Jump to…",
Ctrl/⌘+K, arrow keys + Enter, jumps to any page or the account's own
workloads), avatar chip + account menu cluster; content reads as an
app window, no hero spacing.

**Mobile (<640px) — mobile-app feel:** app bar (menu, title, avatar,
logout), safe-area insets, bottom tab bar with pill active indicator,
**FAB "+ New"** on the Workloads and Tickets lists (verified sitting
above the tab bar), 18px-radius app-tile cards, tables become grouped
key/value cards, stat tiles go 2-up, 44px touch targets, bottom
padding so the tab bar never covers content (re-verified). The
offcanvas drawer (full menu + pool) is retained.

**Charts (`web/src/components/charts.tsx`, hand-rolled SVG, zero new
dependencies):** Dashboard gains Pool usage (horizontal bars),
Workloads by state (donut + legend), Token balance trend (sparkline
rebuilt from the account's real token ledger entries, cumulative),
Recent activity (icon feed from the account's real audit entries).
Every chart reads live API data; empty states say so honestly.

**Tests:** Vitest **72/72** (65 baseline + 7 new in
`web/src/design2.test.tsx`: donut arcs incl. zero-total, bar clamping,
sparkline points, ledger→series builder, shell quick-jump end-to-end).
The no-emoji guard stays green (it caught nothing because the new code
is lucide-only). One real gap found by the gate: the workloads list
had no `workloads-page` testid (older gates silently timed out on it)
— added. Go suite unchanged by Scope A.

**Screenshot gate:** `tools/screenshot/shoot11.mjs` +
`shoot11-rest.mjs` — **89 captures** in `docs/qa/design2/` (29 routes ×
1440/768/390 + FAB + drawer-open), all read back and eyeballed for
zinc consistency, padding, app feel, custom tables/scrollbars. Known
capture artefacts (not UI bugs): fixed elements (tab bar, sticky
action bar) appear mid-page in full-page screenshots; the FAB can
overlay a card's action row at rest — content has enough bottom
padding to scroll fully clear of it, the standard native-app pattern.
Google Fonts is unreachable from this VM's headless browser (proxy),
so gate captures render in the system fallback stack; Inter loads in
real browsers and the stack degrades gracefully.

## Scope B — mock + real stuff, really wired

**Demo node — the REAL approach (no sidecar shortcut):**
`api/cmd/fakedocker` extracts the test-only fake Docker into a
standalone Docker Engine API server (all 7 endpoints the agent's
client calls). On the preview VPS, three new user services run beside
the panel: `scp-fakedocker` (127.0.0.1:23750), `scp-agent` (the
platform's REAL node agent binary, Docker URL → fakedocker, panel →
127.0.0.1:18080) and the panel itself. The agent heartbeats into the
panel; `/api/status` reports `nodes_online: 1`; the Nodes page shows
**demo-node-1 (simulated hardware)** online with live telemetry.
Game workloads genuinely route panel → agent → fakedocker: live proof
below. The node is labelled DEMO/simulated everywhere it appears;
nothing presents it as real hardware.

**Seed tool — `api/cmd/seeddemo`** (documented in its own package):
refuses a non-fresh DB; builds the whole demo world through exported
service methods + `Worker.Tick()` on a FakeClock timeline (no raw
SQL). Inventory as seeded live:

- **8 accounts:** admin, demo-admin, demo-user (250 tok/120 cr/€25
  granted, Discord linked, claims/conversion/store history), plus-user
  (Plus active), premium-user (Premium active), suspended-user,
  pastdue-user, newbie-user. Final demo-user balances after spends:
  234 tok / 70 cr / €22.50.
- **10 workloads** at seed time: running 3 (incl. demo-user's Minecraft
  ON the agent, provider `agent:fakecontainer0004`), stopped 4,
  queued 1, parked 1 (limbo), suspended 1; pastdue-user's paid
  container carries `billing_state: past_due` (since 2026-12-04).
- **6 tickets** covering open / awaiting_staff / awaiting_user /
  resolved / closed + a suspension appeal from suspended-user.
- **Providers:** platform FakeLink + "LinkDemo (signed)" (generic
  signed-callback); 3 completed minted-link claims for demo-user.
- **suspended-user:** 3 forged claim completions → 3 real fraud
  signals → real offence/suspension path; an admin FlagSuspicious at
  seed end leaves him **actively suspended (level 1)** at deploy time;
  `/admin/fraud` shows him with 3 signals.
- **Banners — the one seed gap, honestly:** banner slots are in-memory
  service config with no DB persistence path, so a seeder process
  cannot set them for the panel process; the seeder prints this note
  instead of faking it. The panel's built-in house banners still
  render in the UI.

**Queue persistence fix (live tuning, real mechanism):** the seeded
queued workload drained within minutes — correctly: once the real
agent reported truthful usage, capacity genuinely fit it, so the
worker started it (running 3→4). To keep a truthful queued item on
the preview, the demo node's RAM capacity was admin-edited down to
1792 MB (its real configured capacity now), and a fresh game
("queued-demo-server", newbie-user) queued against it and **stayed
queued across multiple worker ticks** (verified after 75 s and in the
final status read).

## Live verification (from the VPS, 2026-12-05)

- Public tunnel URL: **200**, serves the new bundle
  (`index-kpCRBN6q.js`, md5-verified file-by-file for binary + dist).
- `/api/status`: nodes_total 1, **nodes_online 1**, workloads
  parked 1 / queued 1 / running 4 / stopped 4 / suspended 1.
- Logins OK: admin/admin-dev-password, demo-admin/DemoAdmin-2026!,
  demo-user/DemoUser-2026! (credentials unchanged).
- Fresh create as demo-user (Minecraft Bedrock): **201, driver=agent,
  node_id = demo node, provider `agent:fakecontainer0007`** — then
  deleted to restore the seeded state. A Minecraft Paper create at
  50% CPU correctly 409s (demo-user's pool is genuinely 75% reserved)
  — real pool math, not a bug.
- demo-user wallet: 15 ledger entries (9 token — the sparkline draws),
  activity feed: 50 audit entries.
- Services active: scp-preview, scp-tunnel (untouched), scp-agent,
  scp-fakedocker. Backups kept: `data/scp.db.pre-design2.bak`,
  `web.pre-design2.bak` (plus the older pre-hardening pair).

## Counts & commits

- Go: **163 pass / 0 fail / 1 skip** (env-gated Postgres), vet clean.
- Vitest: **72/72**. Screenshot gate: **89 captures**, read back.
- Commits (local only, never pushed): `ff8f850` fakedocker,
  `fcd994a` seeddemo, `b060512` zinc frontend + gate.

## Honest limits

- The demo node's "hardware" is a fake Docker daemon on the same
  1 GB VPS — containers are bookkeeping objects, nothing executes;
  it is labelled simulated in the UI for exactly this reason.
- Agent usage accounting is in-memory (a Phase-3 known limit): after
  the agent restart during deploy it under-reports node usage (512 MB
  shown vs 3 running games) until workloads cycle through it. The
  panel's reservation sums still gate capacity correctly.
- Everything from the hardening report still applies: payment/link/
  Discord providers are fakes behind real interfaces; no real money,
  no real Discord, no real Proxmox anywhere in this preview.
- The owner's own test remains the final gate; the watchdog stays on.
