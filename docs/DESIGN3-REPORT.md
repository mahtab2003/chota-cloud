# Design Pass 3 — "Silk Glass" (dual theme, decluttered)

Owner feedback on Design2 (2026-12-05): "too bloated with elements and
text, make it clean and clear, redesign it make it have a modern silk
like ui with glass effects, light and dark mode both, consistent
spacing, don't make it too compact or to crude."

Frontend only. The Go API is untouched. Commits: `7d09d5c` (design
system + pages), `459eba1` (gate script + captures), this report.

## Theme implementation

- One token sheet (`web/src/theme.css`, rewritten as "silk glass v4").
  `:root` carries the DARK theme; `[data-theme="light"]` overrides the
  same variables. Every component consumes variables only — the only
  hard-coded colour left in the app is the log viewer, which stays
  near-black in both themes by design (terminal convention), plus chart
  state colours chosen to read on both.
- Toggle: `web/src/app/theme.ts` (a tiny `useSyncExternalStore` store)
  + `ThemeToggle.tsx`. Sun/Moon lucide icon button in the top bar
  (which is also the mobile app bar) and a labelled "Light mode / Dark
  mode" item in the mobile drawer. The choice persists in
  `localStorage` key `scp_theme`; with no stored choice the OS
  `prefers-color-scheme` wins.
- No flash of wrong theme: `web/index.html` carries an inline pre-paint
  script that reads the same key / media query and sets
  `documentElement.dataset.theme` (and the `theme-color` meta) before
  first paint. React keeps it in sync afterwards.
- Tests: `web/src/design3.test.tsx` — toggle flips `data-theme` and
  persists, stored-choice contract, labelled variant, Shell topbar
  toggle end-to-end, dashboard declutter shape.

## Glass tokens

| Token | Dark | Light |
|---|---|---|
| `--bg` | `#08080d` | `#eef0f5` |
| `--glass` (cards) | white 4.5% | white 62% |
| `--glass-2` (raised) | white 7.5% | white 78% |
| `--glass-3` (controls) | white 11% | white 92% |
| `--glass-bar` (bars/drawer) | black 55% | white 72% |
| `--border` | white 9% | black 9% |
| `--text` / `--muted` | `#f4f4f7` / `#a2a2ae` | `#17171d` / `#5d5d6a` |
| `--accent` | `#6d8dff` (on: `#0a0c14`) | `#4a67d6` (on: white) |
| blur | `blur(18px) saturate(1.55)`; bars `blur(20px) saturate(1.6)` | same |
| aurora | indigo/violet/teal radial glows at 5–7% alpha | same hues at 10–16% on off-white |
| radius | cards 16, controls 12, small 9, pills full | same |
| shadow | layered, near-black | layered, slate at low alpha |

Semantic text colours (badge/label text) are per-theme variables
(`--ok-text`, `--warn-text`, `--danger-text`, `--violet-text`,
`--info-text`) because the dark-theme pastel values wash out on light
glass. Meter/chart track is a `--track` token for the same reason.

## Spacing / type

One 4/8 scale: page padding 32px desktop / 20px mobile, card padding
24px, section gaps 24px, grid gaps 20px. Body 15px at line-height 1.6,
page titles 26px, section titles 17px. Density sits between Design2's
compactness and a marketing page — deliberately neither.

## Declutter — what moved or shrank, per page

- **Dashboard**: greeting + one-line sub; quick actions reduced to
  Claim tokens + New workload. Four stat tiles stay. The state Donut
  and the wallet Sparkline cards are GONE from the dashboard; the one
  primary visual is the Pool usage bars, beside a 5-item Recent
  activity list. Discord card slimmed to one line of copy. Recent
  workloads table cut to Name / Kind / State (size and created moved
  to the Workloads page, where they already were).
- **Wallet**: the membership summary card is removed (it duplicated
  the Membership page). A compact token-balance trend (Sparkline over
  ledger history) takes its place. Funds / Runtime / Convert / Ledger
  copy cut to about one line each; the fake-provider honesty text and
  the runtime grace warning are kept verbatim — they are facts, not
  decoration.
- **Claim Centre**: every card's copy trimmed to the rule + the
  action. The "No surveys — ever." line stays (owner rule, asserted
  by tests).
- **Workloads list**: Engine column removed (it lives on the detail
  page); the redundant footer paragraph removed; empty state shortened.
- **Workload detail**: Overview / Edit / Backups-or-Snapshots / Logs
  are now TABS (segmented glass pill strip) instead of four stacked
  sections — one panel visible at a time. All panels, forms and
  actions unchanged and reachable in one click.
- **Headers everywhere**: page subtitles cut to a single short line
  (Membership, Store, Standing, Activity, Tickets, Admin console).
- Nothing was deleted functionally. Parity holds: every route, form,
  action and admin surface from Design2 is still reachable; two
  phase-5 tests were adapted to click the new detail tabs before
  asserting (assertions unchanged, noted in the test file).

## Charts

Hand-rolled SVG charts restyled, not replaced: donut track and
sparkline end-dot now use theme tokens; state greys lightened so the
legend reads in light mode. The dashboard keeps only the pool bars;
donut/sparkline remain in use on Status / Wallet / Admin.

## Verification

- Vitest: **77/77 pass** (72 Design2 baseline + 5 new design3 tests;
  no-emoji guard included and green). `tsc --noEmit` clean.
  Production build passes (JS 457.7 kB / gzip 132.8 kB, CSS 38.8 kB).
- Screenshot gate (`tools/screenshot/shoot12.mjs`): **29 routes ×
  1440/768/390 × dark+light = 174 captures**, plus the workload-detail
  data tab at every size/theme (6), FAB checks and drawer-open
  captures at 390 in both themes (4) = **184 captures, 0 failures**.
  The script seeds `scp_theme` before first paint and asserts
  `<html data-theme>` matches on every context — no theme mismatches,
  FAB visible above the tab bar in both themes, drawer Escape-close
  verified in both themes. All captures read back (6 contact sheets +
  full-size dashboard/list/detail/wallet/claims/admin-settings/
  drawers in both themes).
- Live redeploy: frontend only, file-by-file with md5 verify to
  `~/scp-preview/web/` on the preview VPS; only the `scp-preview`
  service restarted (tunnel/agent/fakedocker untouched, DB untouched,
  no reseed). Verified from the VPS: public index 200 serving the new
  bundle, `/api/status` still shows the demo node online, logins
  unchanged.

## Honest limits

- The gate ran against a local stack with a fresh DB (mock workloads,
  house banners); the live preview's seeded demo data was not
  re-screenshotted route-by-route — the same build serves it, and the
  live checks above cover serving + API health.
- Gate captures use the fallback font stack (Google Fonts unreachable
  from this VM's headless browser), same as Design2; the live site
  loads Inter where reachable.
- Backdrop blur is GPU-composited; on very old hardware the panel
  still works (translucent fills remain readable without blur).
- The aurora is intentionally quiet — at full-page scale it reads as
  depth behind the glass, not as decoration.
