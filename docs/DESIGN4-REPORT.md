# Design Pass 4 — Halfmoon/Tailwind re-skin, dashboard widgets, Settings page, sandbox OS catalogue, over-limit proof

Owner feedback answered here (2026-12-05): "still look to boring, no sharp
edges, too much radius, adapt ui like halfmoon css framework while still use
tailwindcss, don't stuff everything with too much elements or too much text,
make everything balanced, add widgets and other stuff, off limit instance
creation is not possible, different os options available for sandboxes, don't
add duplicate buttons on mobile screen, if menu button exist on bottom then
no need on top left, theme button shall be shown in settings, add more
enhancements."

## 1. Tailwind + Halfmoon look

- **Tailwind CSS v4.3.5** is integrated in the Vite build via
  `@tailwindcss/vite` (devDependencies `tailwindcss` + `@tailwindcss/vite`;
  no CDN/browser build anywhere). `theme.css` starts with
  `@import "tailwindcss"` and an `@theme inline` block mapping Tailwind
  tokens (`--color-surface`, `--radius-panel: 6px`, …) onto the live CSS
  variables, so utilities and the existing component classes follow the
  theme together. Test files are excluded from Tailwind's content
  detection (`@source not`) after a test assertion string was found
  minting a stray utility into the bundle.
- **Design language (Halfmoon)**: radius scale capped — panels/cards
  **6px**, controls **4px**, badges **3px**; the old 16/12/9/20px tokens
  are gone. Surfaces are **flat solids with 1px defined borders**;
  shadows are a single subtle step (`0 1px 2px`). **All glass is dead**:
  zero `backdrop-filter` in the source *and* in the built CSS (verified by
  grep on `dist/assets/*.css`), no aurora background, no gradient fills,
  no inset highlights, no pill shapes. Circles survive only where the
  shape is the function (switch knob, radio, status dot, spinner,
  avatar). The built CSS is 49.8 kB (gzip 10.7 kB).
- **Both themes** are Halfmoon: dark = flat charcoal (`#1f2227` panels on
  `#17191d`, borders `#383c43`); light = white panels on `#f4f5f7`
  (Halfmoon's light). The **orange accent is kept** (`#ff7a18` dark /
  `#e05e00` light — asserted by the gate in both themes). Lucide icons
  and the no-emoji guard are unchanged.
- Halfmoon details adopted: active nav item gets a 3px accent left edge;
  alerts/banners/toasts carry a strong 4px left edge in their semantic
  colour; the segmented tab strip is square; tables keep flat striped
  headers; the mobile drawer now has a **flat (0px) right edge**.
- Tailwind utilities are used in the new code (widget numerals) alongside
  the component-class layer, which was re-implemented flat under the same
  class names so every existing page re-skinned without markup churn.

## 2. Dashboard widgets

The dashboard is now a modular widget grid (`.dash-grid`, 12 columns):
**Package & resources** (pool HBars + the workload quota as used/total),
**Runtime** (balance, burn rate, Claim tokens action), **Wallet** (Tokens /
Credits / Funds + Convert shortcut), **Quick create** (four kind shortcuts
deep-linking the wizard rail via the new `?cat=` parameter + New workload),
**Nodes** (online count + up to 3 nodes with state badges), **Recent
activity** (5 audit entries), **Support** (open-ticket count + New
ticket), plus the Discord link card and Recent workloads as half-width
widgets. Desktop rows: 8+4 / 4+4+4 / 8+4 / 6+6; tablet halves; mobile
stacks app-style. Every widget: one title, one key visual, **one action
max**, honest empty/unavailable states (nodes/tickets are fetched per
widget data source and degrade independently). Verified in captures at
all widths in both themes.

## 3. Mobile dedup

- The **top-left hamburger is deleted** (markup, CSS and tests). The
  bottom nav's **Menu tab is the only drawer trigger**; focus returns to
  it on close (drawer behaviour otherwise unchanged: backdrop / Escape /
  close button / scroll lock).
- Duplicate create actions removed on mobile via `.hide-on-mobile`:
  workloads + tickets list headers and their empty-state buttons (the
  **FAB is the one create action** on list screens), and the dashboard
  header buttons (the Quick create widget carries them). The gate
  asserts the hidden state programmatically at 390px.
- Bottom nav remains **exactly 5 tabs** (Home / Workloads / Claims /
  Wallet / Menu) — asserted by count + labels in the gate.

## 4. Theme in Settings

- New **`/settings`** page (linked from the sidebar footer, the drawer
  user row, and a topbar gear icon in the desktop account area):
  - **Profile** — username, role, membership (+source), Discord link
    state, member-since; read-only facts from the account record.
  - **Appearance** — the theme control: a **Light / Dark / System**
    segmented control. The stored value is now a *mode* under the same
    `scp_theme` key; the pre-paint script in `index.html` resolves
    `system` (or unset) from the OS, and the runtime follows live OS
    changes while in system mode.
  - **Preferences** — states plainly that preferences are localStorage-
    only and never sent to the server; the theme is the only one today
    (nothing fake was added).
- Both old toggle placements (topbar, drawer) are removed;
  `ThemeToggle` is deleted. Theme tests moved to the Settings control
  (design3.test.tsx rewritten; design4.test.tsx covers the page).

## 5. Sandbox OS catalogue

New DB-backed catalogue **`tpl_os`**, seeded by the app's own seeding
(`ensureHarden`), admin-editable through a new **Sandbox OS templates**
tab in Admin → Templates (full CRUD, same capability + audit pattern as
game/VM templates; delete refuses while workloads reference the entry).

| ID | OS | LXC template (Proxmox `ostemplate`) | Docker image | Min CPU/RAM/Disk | Defaults |
|---|---|---|---|---|---|
| os-debian-13 | Debian 13 | `local:vztmpl/debian-13-standard_13.1-1_amd64.tar.zst` | `debian:13` | 25% / 512 / 2048 | 50 / 512 / 4096 |
| os-debian-12 | Debian 12 | `local:vztmpl/debian-12-standard_12.7-1_amd64.tar.zst` | `debian:12` | 25% / 512 / 2048 | 50 / 512 / 4096 |
| os-ubuntu-2404 | Ubuntu 24.04 | `local:vztmpl/ubuntu-24.04-standard_24.04-2_amd64.tar.zst` | `ubuntu:24.04` | 25% / 512 / 2048 | 50 / 512 / 4096 |
| os-ubuntu-2204 | Ubuntu 22.04 | `local:vztmpl/ubuntu-22.04-standard_22.04-1_amd64.tar.zst` | `ubuntu:22.04` | 25% / 512 / 2048 | 50 / 512 / 4096 |
| os-alpine-321 | Alpine 3.21 | `local:vztmpl/alpine-3.21-default_20241217_amd64.tar.xz` | `alpine:3.21` | 25% / 256 / 1024 | 25 / 512 / 2048 |
| os-fedora-41 | Fedora 41 | `local:vztmpl/fedora-41-default_20241104_amd64.tar.xz` | `fedora:41` | 25% / 512 / 2048 | 50 / 512 / 4096 |
| os-rocky-9 | Rocky Linux 9 | `local:vztmpl/rockylinux-9-default_20240912_amd64.tar.xz` | `rockylinux:9` | 25% / 512 / 2048 | 50 / 512 / 4096 |
| os-almalinux-10 | AlmaLinux 10 | `local:vztmpl/almalinux-10-default_20250128_amd64.tar.xz` | `almalinux:10` | 25% / 512 / 2048 | 50 / 512 / 4096 |
| os-arch | Arch Linux | `local:vztmpl/archlinux-base_20250204-1_amd64.tar.zst` | `archlinux:latest` | 25% / 512 / 2048 | 50 / 512 / 4096 |

**Mapping honesty**: a container workload records the OS template id,
the Docker image ref (its `image`, used by the mock path and shown in
the panel), and the LXC vztmpl ref (new persisted `workloads.lxc_template`
column). The Proxmox LXC driver passes the workload's own ref as
`ostemplate` when set, else the node default (fake-API test asserts
both). Containers never run on the Docker agent path today (agent =
game kind), so the Docker ref is the equivalent OCI image of the same
OS, not a second runtime. The vztmpl files must exist in the node's
template storage (`pveam download` names); Fedora's is operator-
provided (no official PVE template) and is labelled so in the
catalogue. The wizard's Sandboxes rail shows one card per OS (9) next
to the generic LXC card; minimums/defaults come from the entry and are
re-validated server-side on create **and** resize. Existing generic
container creation is unchanged.

## 6. Over-limit creation — audit + break-it battery

Every creation path funnels into `Service.CreateWorkloadOpts` (the
HTTP handler is the only production caller; there is **no admin
create-on-behalf endpoint**). Quota, pool, Runtime and capacity checks
run **inside `writeMu`**, held from the checks through the row INSERT —
no TOCTOU gap. `ResizeWorkload` re-checks under the same lock; queue
release re-checks node capacity under `startMu` immediately before
the driver start.

| Path | Invariant | Where enforced | Break-it test | Outcome |
|---|---|---|---|---|
| Wizard / API create (free) | Σ reservations ≤ pool per dimension (VM 2×) | `CreateWorkloadOpts` under `writeMu` | `TestOverLimitConcurrentPoolRace` — 16 goroutines race 50%/512/2048 creates at the starter pool | Exactly **2 succeed**, 14 × `ErrOverAllocation`, final usage = exactly the 2 reservations |
| Wizard / API create (free) | Workload-count quota (`limits.max_workloads_per_account`) | Same lock, before pool check | `TestOverLimitQuotaPlusOne` — quota set to 3 | 4th create refused with quota error; delete frees a slot; `PlatformInfo` surfaces the same number |
| API create (paid) | Server-recomputed price; pool-exempt by design but quota + hard ceilings still apply | `CreateWorkloadOpts` paid branch | Altare `TestTamperedPaidCreateRecomputedServerSide` (unchanged) + crafted-payload battery | Price recomputed server-side; ceilings hold |
| Resize | New size must fit pool with own old reservation excluded; template minimums; strict caps | `ResizeWorkload` under `writeMu` | `TestOverLimitResizePastPool` | Growth past a full pool → `ErrOverAllocation`, size unchanged; shrink OK; OS-minimum resize → validation error (`TestDesign4CreateContainerWithOS`) |
| Queue release | Node capacity by summed running reservations (max of reservations vs heartbeat usage) | `capacityOK` under `startMu` in `ProcessQueue` | `TestOverLimitQueueReleaseCapacity` — mock node capacity 512MB, one running 512MB workload | Release pass starts **0**; after stopping the first, exactly 1 starts |
| VM create | 2× pool cost | `CreateWorkloadOpts` multiplier | `TestOverLimitVMDoubleCost` — 60% VM on the 100% starter pool | Refused (cost 120 > 100); 50% VM fits exactly; pool then refuses everything |
| Crafted payloads | Sizes > 0 and ≤ hard ceilings (CPU 1000, RAM 65536, disk 102400); known kinds only | `CreateWorkloadOpts` validation | `TestOverLimitCraftedPayloads` — negative/zero/huge × service + HTTP | All `ErrValidation` / HTTP **400**, zero pool reserved; well-formed over-pool → HTTP **409** |
| Strict per-kind caps | `limits.lxc_*` / `limits.docker_*` config caps | `validateStrictCaps` in create + resize | Altare battery (unchanged, still green) | 400-class validation errors |

**Quota seeding fix**: `limits.max_workloads_per_account` existed but
seeded `0` (off). It now seeds **25** on fresh databases; the apps band
and the Package widget show used/total (the wizard also disables its
create button with the reason at quota — the server remains the
guarantee). Existing databases keep their stored value; the preview's
was set to 25 through the admin config API during this deploy.

**No hole was found** in the create/resize/queue paths: the audit
confirmed the checks already sat inside the reservation lock; the new
battery proves it under concurrency. The one real gap closed was the
quota being off by default.

## 7. Enhancements (small, real)

1. **System theme mode** — Light/Dark/**System** with live OS tracking
   (the old control was a binary toggle).
2. **Skip-to-content link** — keyboard users land on the content;
   focus-visible outlines kept and sharpened.
3. **Halfmoon alert language** — toasts/banners/notices re-shaped as
   flat panels with a strong semantic left edge.
4. **Wizard deep-links** — Quick create shortcuts open the wizard on
   the right category rail (`?cat=`), validated against the rail list.
5. **Flat skeleton states** — loading skeletons re-toned to the flat
   surfaces (no glass shimmer panels).

## Tests + gate

- **Go: 187 pass / 1 skip** (baseline 176/1; +11 Design4: OS catalogue
  ×5, over-limit battery ×6). The Postgres sqlmock migration test
  gained the two new DDL expectations (`tpl_os`, `lxc_template`).
- **Vitest: 94/94** (baseline 87; design4.test.tsx +7 net after the
  design3 theme tests moved to the Settings control).
- **Screenshot gate** (`tools/screenshot/shoot14.mjs`, output
  `docs/qa/design4/`): **213 captures, 0 failures** — all routes ×
  1440/768/390 × both themes, wizard steps incl. the Sandboxes OS
  step, Settings at every size, admin OS tab, drawer, system-mode
  resolution proof. Programmatic assertions: accent per theme, card
  radius ≤ 6px, primary-button radius ≤ 4px, no `.menu-btn`, no theme
  toggle in chrome, theme control present on /settings, ≥9 OS cards
  in the wizard, ≥9 rows in the admin OS tab, mobile header-create
  hidden while the FAB shows, bottom nav = exactly 5 labelled tabs,
  pool band + quota present. Captures were read back: dashboards
  (both themes), settings, wizard sandboxes, mobile dashboard,
  mobile workloads, drawer, admin OS tab.

## Live verification (preview, 2026-12-05)

Redeployed to `~/scp-preview/` on 129.225.123.251: new API binary
(md5 `baac2cb7736bb45082bcdb155610ed92`, matches the local build) +
new web dist; previous artefacts kept as `bin/scp-server.pre-design4.bak`
and `web.pre-design4.bak`. **Only `scp-preview` was restarted**;
`scp-agent`, `scp-fakedocker`, `scp-tunnel` untouched and active;
database preserved. Verified from the VPS (this VM's egress IP gets a
Cloudflare 403 at the tunnel edge — known quirk):

- Public URL **200**; `/healthz` ok; all four services active.
- The app's own seeding added the catalogue on boot: `GET
  /api/os-templates` as demo-user returns **9 entries** with both
  image refs; the admin OS tab shows the same 9 rows.
- Quota: the preview DB held the old stored value, set to **25** via
  `PUT /api/admin/config/limits.max_workloads_per_account` (admin
  API, audit-logged); `GET /api/platform` now reports 25 and the
  demo node **online**.
- **Sandbox create with a chosen OS works live**: fresh account →
  create with `template_id=os-debian-13` and zero sizes → 201 with
  OS defaults (50/512/4096), `image=debian:13`,
  `lxc_template=local:vztmpl/debian-13-standard_13.1-1_amd64.tar.zst`,
  driver mock. (For demo-user the same call correctly 409s — its
  seeded workloads already reserve 100% of its CPU pool.)
- **Over-limit create rejected live**: 200% CPU container on the
  starter pool → **409** `pool over-allocation on cpu`; negative-size
  payload → **400**.
- **Quota proven live**: quota temporarily set to 3 → fresh account
  creates 3 tiny containers, the **4th is refused** ("workload quota
  reached: this account may hold at most 3 workloads"); quota
  restored to 25 and re-verified; both throwaway proof accounts and
  their workloads deleted afterwards.

## Honest limits

- The OS catalogue is exercised against the mock driver and the fake
  Proxmox API only; no real Proxmox node has the vztmpl files
  downloaded, so a real-node LXC create with a chosen OS is unproven
  (the driver payload is fake-tested, as in every prior pass).
- The preview's demo node is simulated hardware (fake Docker); OS
  sandboxes there run on the mock path with the image ref recorded.
- Tailwind is used for tokens + utilities in new code; the bulk of the
  component layer remains hand-written CSS classes (re-skinned flat).
  A utility-first rewrite of every page was deliberately not done —
  it would have been churn without visual gain.
- The quota seed change affects fresh databases; existing deployments
  keep their stored value until an admin sets it (the preview was set
  explicitly, see live verification).
