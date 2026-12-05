# Altare pass — report

Owner orders (2026-12-05): study Altare Cloud's console UI and
reimplement accordingly; strict LXC and Docker application resource
limitation. Refinements folded in the same pass: preset size cards
in the Resources step, a mobile bottom bar of exactly 5 tabs, and
"more secure + dedicated" (exclusive reservations, server-side
re-validation of everything the wizard submits, a per-account create
rate limit).

Commits (local only, never pushed): `897fe64` (Part B backend +
agent), `572996a` (Part A frontend + gate), this report.

## Part A — Altare elements adopted

From the studied Altare console (console.altare.gg): dark console,
strong orange brand accent, a stepped create wizard with a category
rail and software cards, a sticky summary panel with live resource
meters, an apps list led by package meters, and region as a
first-class step.

1. **Orange re-skin of the silk-glass system** (`theme.css` v5):
   dark accent `#ff7a18` on near-black glass (`#0a0a0b`), light
   accent `#e05e00` on white glass with black text — Altare's
   black/white/orange contrast in both themes. The Design3 blue is
   retired everywhere: tokens, charts, meters, badges, FAB, links,
   focus rings, scrollbar thumbs. Semantic state colours (green /
   amber / red / violet for hibernated) are unchanged.
2. **Create wizard** (`/workloads/new`, replaces the single form):
   - *Step 1 — Software:* left category rail (All, Games,
     Languages & Apps, Sandboxes, Machines, Databases when a
     template fits, Custom) filtering software/image cards built
     from the real catalogues (game templates, VM templates, Custom
     app, Linux container (LXC), Custom VM (KVM)). Template
     categories are derived server-side and shipped on
     `/api/templates` + `/api/vm-templates`. Selected card gets the
     orange ring + check badge.
   - *Step 2 — Region & Node:* node cards from the real registry
     (`GET /api/platform`, no secrets): Automatic (platform default
     region, a config entry) or a pinned node — offline or
     driver-mismatched nodes are disabled with the reason. Pinning
     is validated server-side (node exists, online, driver fits the
     kind).
   - *Step 3 — Resources:* **preset size cards** (Starter =
     template minimums, Balanced = 2×, Performance = 4×, Max = the
     strict caps, deduplicated; derived from config per-kind
     min/max) with the same orange ring/check treatment, plus a
     **Custom** card revealing sliders + number inputs bounded by
     template minimums and the strict caps. Presets that exceed the
     remaining pool are shown **disabled with the reason**, never
     hidden; paid selections show the EUR/mo on the card.
   - *Step 4 — Name & Review:* name, VM cloud-init fields, and a
     review of software/region/node/size/billing.
   - **Sticky summary rail** (desktop) / **collapsible summary
     sheet** (mobile): software, region, node, name, Memory, CPU,
     Disk, billing (free pool vs live EUR/mo), the **Dedicated**
     note when strict enforcement applies, and **pool impact bars**
     (before → after with % for CPU/RAM/Disk, VM cost at 2×) that
     turn full/red with the exact reason when the create would
     exceed the pool; Create disables on over-pool, insufficient
     Funds, suspension, or storage mode.
3. **Apps list header:** the workloads list leads with a *Package
   usage* band — pool CPU/RAM/Disk meters with % plus the workload
   quota (`N / Q workloads` from the `limits.max_workloads_per_account`
   config entry, plain count when unlimited).
4. **Workload detail — Limits section:** reserved vs enforced
   limits read back from the engine (CPU, Memory, Disk, Swap, and
   process limit for Docker apps), with a **Dedicated** badge and
   an honest note when the engine cannot report (VMs).
5. **Mobile bottom bar = exactly 5 tabs:** Home, Workloads,
   Claims, Wallet, Menu (Menu opens the offcanvas drawer). The FAB
   keeps its clearance above the bar (gate-verified geometrically).
6. Dashboard and every other route keep Design3's calm layout and
   parity, re-accented. No feature dropped; the no-emoji guard
   test stays green.

## Part B — strict resource limitation

Config entries (all admin-editable, audit-logged on change, seeded
on boot): `limits.strict_enabled` (1), `limits.lxc_max_cpu_percent`
(1000), `limits.lxc_max_ram_mb` (65536), `limits.lxc_max_disk_mb`
(102400), `limits.lxc_swap_mb` (0), `limits.docker_max_cpu_percent`
(1000), `limits.docker_max_ram_mb` (65536),
`limits.docker_max_disk_mb` (102400), `limits.docker_pids_limit`
(512), `limits.compliance_minutes` (5), `limits.create_per_hour`
(10), `limits.max_workloads_per_account` (0 = off),
`platform.default_region`.

Validation: exceeding a per-kind strict cap on create or resize is
a **400** with a specific message, distinct from pool
over-allocation (**409**) and from template-minimum violations
(400). With `limits.strict_enabled = 0` the caps lift (pool and
template rules still apply).

### Proxmox LXC payload (create + config-update)

`cores` = ceil(CPU% / 100) (minimum 1), `cpulimit` = CPU% / 100 in
Proxmox's whole-core units (150% → `1.5`) — a host-level cap, no
burst above the reservation — `cpuunits` = 1024, `memory` =
reservation MB, `swap` = `limits.lxc_swap_mb` (default **0**),
`rootfs` as before. After create the driver **reads the config
back** and asserts actual ≤ reservation; on mismatch it issues one
corrective config PUT; if the re-read still exceeds, it **deletes
the container and fails the create** (pool reservation rolls
back). Disk IO limits are **skipped, deliberately**: PVE exposes
them only as rootfs mount options on newer versions, reservations
carry no IO dimension, and a malformed option can wedge a create —
documented here rather than half-applied.

### Docker agent payload

HostConfig on create: `Memory` = reservation bytes, `MemorySwap` =
`Memory` (no swap beyond RAM), `NanoCpus` = CPU% × 10⁷ exactly,
`CpuShares` = CPU% × 1024 / 100, `PidsLimit` =
`limits.docker_pids_limit` (default 512), `SecurityOpt` =
`no-new-privileges`. **ReadonlyRootfs is deliberately NOT set**:
game servers and app images write outside their data volume and
would break; the data volume stays the writable path (documented
choice). After create the agent **inspects the container and
verifies the caps**; on drift it removes the container and fails
the create. New agent endpoints `GET/POST /v1/workloads/{id}/limits`
serve inspect/update for the compliance worker.

### Compliance worker

Runs inside the existing 30 s worker, throttled per workload by
`limits.compliance_minutes` (default 5). For every running LXC or
Docker workload whose driver can report limits, it re-reads the
actual caps and compares them to the reservation: drift **above**
the reservation → re-apply via the driver; success is audited
(`limits.drift_corrected`); re-apply failure (or an engine error)
→ the workload is **stopped**, audited (`limits.drift_stop`), and
a standing signal is recorded — every
`anticheat.fraud_signal_threshold`-th signal inside the window
becomes a ladder offence of class `limit_drift`. The mock driver
and both fakes implement the same read-back, so the whole loop is
covered by tests. Disk is reported but never drift-compared (LXC
rootfs is GB-rounded; the Docker model has no disk cap).

### "Dedicated" — what it means here

Guaranteed (with strict limits on): the engine caps equal the
reservation exactly (no burst, no swap beyond the configured
amount); node capacity checks already sum reservations with **no
oversubscription factor**; caps are verified by read-back at
create and re-verified by the compliance worker; the wizard and
the detail page label this "Dedicated" and show the enforced
values. **Not** guaranteed: physical host isolation (that is the
hypervisor's/host's business, not the panel's), disk enforcement
on Docker (no cap exists in the model — reported as 0 enforced),
and — on the preview — real kernel enforcement: the preview's
Docker daemon is the platform's own fake and the demo node is
labelled simulated hardware, so the preview proves the payloads,
read-backs and correction loop, not cgroup behaviour on real
hardware. Real Proxmox/Docker hosts remain owner gates.

### Wizard security (server never trusts the client)

Everything the wizard submits is re-validated server-side by the
same create path as any API call: template minimums, strict caps,
pool, paid Funds, account quota, node pinning, suspension and
storage gates. A client-sent `price_cents` is ignored — the price
is recomputed from size and the config rates (break-it test: a
paid create with `price_cents: 1` stores 300). Every wizard-touched
endpoint keeps its existing capability/ownership checks (workload
limits endpoint is owner-or-admin). Creates are rate-limited per
account by `limits.create_per_hour` (default 10/hour): the 429
carries a clear message + `Retry-After`, and the trip is
audit-logged once per hour (`workload.create_rate_limited`).

## Tests

- **Go: 176 PASS / 1 SKIP / 0 FAIL** (baseline 163 + 13 new; the
  skip is the pre-existing env-gated real-Postgres test). New
  evidence: fake Proxmox asserts the exact LXC create form
  (`cpulimit "1.5"`, `cpuunits 1024`, `swap "0"`, memory pinned);
  read-back tamper-once → corrective PUT succeeds; tamper-always →
  create fails, container deleted, pool rolled back. Fake Docker
  asserts the HostConfig payload (Memory/MemorySwap/NanoCpus/
  PidsLimit) and inspect drift → container removed. Compliance:
  injected drift corrected + audited; uncorrectable drift →
  workload stopped + `limit_drift` standing signal; throttle
  respected. Caps: 400 (not 409) on create + resize, lifted when
  strict is off. Rate limit trips at the configured count → 429 +
  exactly one audit entry. Tampered paid create stores the
  server-computed price.
- **Vitest: 87/87** (baseline 77 + 10 new): preset derivation,
  category filtering, VM 2× summary impact math, size cards driving
  the summary, over-pool preset disabled with reason, over-pool
  custom size disabling Create with the exact reason, node pinning
  in the summary, Dedicated note, list package band + quota,
  detail Limits section, and the bottom bar rendering exactly the
  5 specified tabs.
- **Screenshot gate** (`tools/screenshot/shoot13.mjs`,
  `docs/qa/altare/`): **202 captures, 0 failures** — all routes ×
  1440/768/390 × both themes, wizard steps 1–4, category filter,
  size cards (desktop + 390), custom sliders, mobile summary
  sheet, drawer, FAB clearance, plus programmatic Altare-fidelity
  checks on every pass: `--accent` equals the theme's orange, the
  summary rail and pool band exist, and the 390 px bottom bar has
  exactly 5 children labelled Home/Workloads/Claims/Wallet/Menu.

## Live verification (preview, 2026-12-05)

Redeployed file-by-file with md5 verification (server
`1d1a9ae1…`, agent `dbe928ac…`, fakedocker `b946f30e…` — its code
changed, so it was restarted too; scp-tunnel untouched), DB and
seed data preserved (11 workloads). Battery run from the VPS
against the public deployment, **all pass**:

- the six spot-checked `limits.*` config entries live in admin
  settings with the specified defaults;
- demo node region set via the admin API to "Frankfurt, Germany
  (simulated)" and exposed on `/api/platform` with
  `strict_enabled: true`;
- a Docker game created on the demo node reads back
  reserved == enforced (CPU 25%, RAM 256 MB, swap headroom 0,
  PidsLimit 512, `dedicated: true`);
- a mock container reads back equally (swap enforced 0);
- a paid create with a tampered `price_cents: 1` stored the
  server-computed 300;
- public URL 200, `/api/status` node online; the two earlier
  battery failures were the platform's own rules firing correctly
  (409 pool over-allocation, then the template-minimum 400) against
  the seeded demo-user's nearly-full pool — recorded here rather
  than hidden. Verify workloads were deleted afterwards.

## Honest limits

- Proxmox and Docker drivers remain fake-tested; no real Proxmox
  host or real Docker daemon has enforced these caps yet (owner
  gates: real hardware).
- The preview's demo node is simulated (fake Docker daemon); its
  region label says so.
- Agent usage accounting is still in-memory (pre-existing Design2
  note); reservations, not agent counters, gate capacity.
- The old create page's explicit driver preference (agent/proxmox
  without a node) is subsumed by node pinning; Automatic keeps the
  previous behaviour.
