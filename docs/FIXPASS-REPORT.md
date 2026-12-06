# Fix pass — box sizing & colours (2026-12-06)

Owner report: "box sizing and colors issues" on the Design4 build
(HEAD c8c5898). The parent agent confirmed 10 concrete defects
from the Design4 gate captures; this pass fixes exactly those,
plus the same defect classes found elsewhere (chart state
colours, wizard step text on the accent tint, hard-coded
dark-tuned border colours in banners/notices/staff messages).
Frontend/CSS only. Verification is machine-checked by the new
gate `tools/screenshot/shoot15.mjs` (the full Design4 capture set
plus contrast, grid, sidebar, badge and row-action assertions):
**213 captures, 0 failures**. Vitest **94/94** (3 assertions
updated for the changed runtime text and wordmark — see below).
Go API untouched.

## Root cause of the layout breakage (defects 1 + 2)

The dashboard span classes were named `.w-sm` / `.w-md` /
`.w-lg`. Tailwind v4 generates utilities with exactly those
names from its container scale (`width: 24rem / 28rem / 32rem`).
Every widget therefore carried BOTH a grid-column span AND a
fixed pixel width: it rendered narrower than its grid area, sat
left-aligned inside it, and the span-4 Runtime widget (384px)
overflowed the grid's right edge — the document scrolled
horizontally (scrollWidth 1488 at a 1440 viewport, 1168 at 768,
532 at 390). The span classes are renamed `gw-sm / gw-md /
gw-lg`; items now always stretch to their grid area.

## Per-defect before → after

1. **Ragged dashboard grid.** Before (measured, light 1440):
   rows were [Package 512px + Runtime 384px], [Wallet 384 +
   Quick create 384 + Nodes 384], [Activity 512 + Support 384],
   [Discord 448 + Recent 448 at a different x-offset]; the
   Package card's 8-column area is 755px wide but the card was
   512px, leaving voids; Runtime ended at x=1488, past the
   grid's right edge (1408). After: one true 12-col grid —
   gate-measured row top spread **0px** and height spread
   **0px** in every row at 1440 and 390 in both themes; Package
   measures exactly the 8-col span; Discord and Recent
   workloads share the same span and left edge; horizontal
   document overflow **0px** at 1440/768/390. Widget actions
   moved out of card headers into `.w-action` footers pinned to
   the bottom of the stretched card (Runtime "Claim tokens",
   Wallet "Convert tokens", Nodes "Status", Activity "View
   all", Recent "View all", Discord link/unlink row, Package
   quota line); the gate asserts every `.w-action` bottom sits
   within 30px of its card's bottom. No content was deleted.
2. **Banner narrower than the grid.** Before: the banner box
   itself was 1112px like the grid, but the grid's rendered
   content extended to 1488px (defect 1's overflow), so the
   banner was effectively 376px narrower than the content
   below it. After: banner width == grid width == rendered
   extent (1112px at 1440, 350px at 390, ±0 measured); the
   gate also asserts banner == pool-band width on /workloads.
3. **Sidebar Runtime line wrapping mid-unit.** Before: the
   runtime facts were one free-text sentence; at sidebar width
   it wrapped as "1 token = 1d" / "0h" (parent capture), pool
   box 332px tall. After: label/value rows in the same style
   as the meters — Burn rate `1h 0m / hour`, VPS workloads,
   Per token `1d 0h`; grace state: Status `Empty — held`,
   Held workloads, Deleted after (date), Per token. Values
   are `white-space: nowrap`; all facts preserved (the two
   phase5 test assertions were updated to the row text).
4. **Sidebar footer clipped.** Before (measured): footer
   links bottom = **943.3px in a 900px viewport** — half-cut,
   reachable only by scrolling the whole sidebar. After: the
   sidebar is a flex column with the brand fixed on top, the
   nav in its own internal scroll region (`.sidebar-nav`), and
   the pool box + footer pinned in flow. Gate-measured footer
   bottom = **880px ≤ 900** for a regular user AND for the
   admin (longer nav) in both themes; pool box bottom (800.6)
   sits above the footer top (815.6).
5. **Inconsistent table row buttons.** Before: row actions
   used the generic `.btn-sm` (36px) mixed with surrounding
   controls of other heights. After: ONE row-action spec —
   `.btn-row` and contextually `.table .row-actions .btn`:
   32px height, 0 12px padding, fs-sm (40px on mobile for tap
   targets). Gate-measured heights on the workloads row:
   **[32, 32, 32]** in both themes.
6. **Light secondary text below AA.** Measured before: light
   `--faint` #8a9099 = **2.95–3.22:1** (FAIL) on the card
   surfaces; dark `--faint` #6e747d = **3.09–3.55:1** (FAIL);
   light `--warn-text` 4.57:1 (borderline). After: light
   `--faint` → #6a7076 (**4.59–5.01:1**), light `--muted`
   #5f656e → #545a62 (**6.38–6.96:1**), light `--warn-text`
   → #7c5607 (**5.73:1**), dark `--faint` → #8f959e
   (**4.83–5.54:1**). Full table below — 23/23 pairs pass in
   both themes.
7. **Meter tracks invisible.** Before: `--track` measured
   **1.33/1.22:1** (dark) and **1.32/1.21:1** (light) against
   the card surfaces. After: dark `--track` #33373e →
   #585e66 (**2.44/2.23:1**), light #dde0e5 → #a7adb6
   (**2.26/2.07:1**); the fill stays the accent orange. One
   token drives every meter (sidebar, package band, widgets,
   wizard impact bars).
8. **Muddy state badges.** Before: `stopped`, `parked`,
   `awaiting_user`, `pending` all rendered on the AMBER pair
   (brownish-olive in dark, pale beige in light) and
   `queued`/`open` on the accent pair. After — one semantic
   palette, same hue family in both themes, every text colour
   ≥4.5:1 on its tint: running/active/online/paid = green;
   stopped/closed/created = **neutral grey** (new
   `--neutral-*` tokens); queued/starting/pending/open/
   awaiting_staff/review = amber; awaiting_user = info;
   parked/hibernated/resolved = violet; suspended/past_due/
   offline/failed/cancelled/terminated = red. The gate
   verifies the rendered stopped badge's computed colour
   equals `--neutral-text` and not `--warn-text` in both
   themes. The chart `STATE_COLORS` map was aligned to the
   same palette (stopped was amber #e0a63f → grey #8e8e97;
   parked amber → violet; queued brand-orange → amber).
9. **Inconsistent accent usage.** Before: widget title icons,
   stat icons, feed icons, empty-state icons and quick-create
   icons were all orange (`--accent-strong`) while sidebar
   icons were muted; the wordmark was split-colour ("Cloud"
   in orange); the avatar chip used the accent tint; the
   selected filter chip measured **4.30:1** in light (FAIL)
   with a hard-coded dark-tuned border. After — one rule:
   orange is reserved for the brand mark, primary actions,
   selected/active states, links and meter fills. Title/nav
   icons use `--muted` (orange only on the active nav item,
   as before); the wordmark is a single colour; the avatar
   chip is the identical neutral treatment in both themes
   (`--glass-3` bg, `--text`, 1px `--border`); the selected
   chip uses the new measured pair `--chip-active-text` on
   `--chip-active-bg` (**5.73:1 dark / 6.13:1 light**). The
   wizard's active/done step text, which sat on the same
   failing tint pair in light, uses the chip pair too.
10. **Destructive buttons inconsistent.** Before:
    `.btn-danger` used a hard-coded `rgba(229,83,75,0.45)`
    border (a dark-theme red) in both themes. After: ONE
    destructive spec from tokens — `--danger-text` +
    `--danger-dim` + the new per-theme `--danger-border` —
    for every `.btn-danger` in both themes. The same
    hard-coded-border class was fixed in `.banner`,
    `.banner.warn`, `.notice` and `.msg-staff` (now
    `--danger-border` / `--warn-border` /
    `--chip-active-border`).

## Contrast table (gate-measured from the live CSS variables)

| Pair | Need | Dark before | Dark after | Light before | Light after |
|---|---|---|---|---|---|
| text on bg | 4.5 | 15.40 | 15.40 | 16.15 | 16.15 |
| text on glass | 4.5 | 13.96 | 13.96 | 17.61 | 17.61 |
| text-2 on glass | 4.5 | 9.91 | 9.91 | 10.28 | 10.28 |
| text-2 on glass-2 | 4.5 | 9.05 | 9.05 | 9.43 | 9.43 |
| muted on bg | 4.5 | 6.68 | 6.68 | 5.39 | **6.38** |
| muted on glass | 4.5 | 6.05 | 6.05 | 5.88 | **6.96** |
| muted on glass-2 | 4.5 | 5.53 | 5.53 | 5.39 | **6.38** |
| muted on glass-bar | 4.5 | 6.34 | 6.34 | 5.88 | **6.96** |
| faint on glass-bar | 4.5 | 3.55 ✗ | **5.54** | 3.22 ✗ | **5.01** |
| faint on glass | 4.5 | 3.39 ✗ | **5.29** | 3.22 ✗ | **5.01** |
| faint on glass-2 | 4.5 | 3.09 ✗ | **4.83** | 2.95 ✗ | **4.59** |
| accent-strong (link) on bg | 4.5 | 8.87 | 8.87 | 4.94 | 4.94 |
| accent-strong (link) on glass | 4.5 | 8.04 | 8.04 | 5.39 | 5.39 |
| ok-text on ok-dim/glass | 4.5 | 7.38 | 7.39 | 5.17 | 5.17 |
| warn-text on warn-dim/glass | 4.5 | 7.22 | 7.23 | 4.57 | **5.73** |
| danger-text on danger-dim/glass | 4.5 | 6.85 | 6.84 | 5.05 | 5.04 |
| info-text on info-dim/glass | 4.5 | 7.89 | 7.87 | 4.72 | 4.71 |
| violet-text on violet-dim/glass | 4.5 | 6.50 | 6.51 | 5.75 | 5.76 |
| neutral-text on neutral-dim/glass | 4.5 | — (new) | 7.79 | — (new) | 8.72 |
| chip-active text on tint/glass-2 | 4.5 | 5.74 | 5.73 | 4.30 ✗ | **6.13** |
| on-accent on accent (primary btn) | 3.0 | 7.44 | 7.44 | 3.64 | 3.64 |
| track on glass | 2.0 | 1.33 ✗ | **2.44** | 1.32 ✗ | **2.26** |
| track on glass-2 | 2.0 | 1.22 ✗ | **2.23** | 1.21 ✗ | **2.07** |

("Before" values computed offline from the pre-fix token
values with the same WCAG formula; "after" values are the
gate's live measurements from the running build. Small ±0.02
differences on unchanged pairs are rounding in the offline
pass.)

## Grid assertion results (gate, both themes)

- 1440: rows [Package+Runtime], [Wallet+Quick create+Nodes],
  [Activity+Support], [Discord+Recent workloads] — top spread
  0px, height spread 0px in every row; banner 1112px == grid
  1112px; document overflow 0px; no widget content overflow;
  every widget action pinned (gap ≤ 30px).
- 390: single column, banner 350px == grid 350px, overflow
  0px, all actions pinned.
- Sidebar: footer bottom 880/900 user + admin, both themes.
- Badges: stopped == neutral pair, both themes.
- Row actions: heights [32, 32, 32], both themes.

## Tests

- Vitest: **94/94 pass**. Three assertions updated, all for
  text/markup this pass intentionally changed: the two
  phase5 PoolMeters runtime assertions (sentence → rows) and
  the App drawer brand assertion ("Single" → "SingleCloud").
- Gate: `tools/screenshot/shoot15.mjs` → **213 captures,
  0 failures** in `docs/qa/fixpass/` (all Design4 checks kept:
  accent per theme, radii ≤6/≤4, no hamburger, no chrome theme
  toggle, theme control on /settings, OS cards ≥9, admin OS
  rows ≥9, exactly-5 bottom tabs, FAB, mobile dedup, drawer,
  system mode).
- `tsc --noEmit` clean; production build clean (CSS 51.36 kB —
  no backdrop-filter, Halfmoon language unchanged).

## Files changed

- `web/src/theme.css` — token layer (faint/muted/warn-text/
  track values; new `--neutral-*`, `--chip-active-*`, per-state
  `--*-border`, `--danger-border`), badge palette remap, chip
  pair, one destructive spec, one row-action spec, sidebar
  structure (`.sidebar-nav`), `gw-*` grid spans, pool rows,
  avatar/wordmark/icon accent rules, tokenized banner/notice/
  staff-message borders.
- `web/src/pages/dashboard/widgets.tsx` — `gw-*` classes,
  widget action → pinned footer, muted title icons, Package
  quota line as footer.
- `web/src/pages/Dashboard.tsx` — `gw-md` sections, Discord
  actions + Recent "View all" as pinned footers.
- `web/src/app/Shell.tsx` — nav wrapped in `.sidebar-nav`,
  spacer removed, one-colour wordmark.
- `web/src/components/PoolMeters.tsx` — runtime label/value
  rows.
- `web/src/components/charts.tsx` — `STATE_COLORS` aligned to
  the badge palette.
- `web/src/phase5.test.tsx`, `web/src/App.test.tsx` — the 3
  assertion updates above.
- `tools/screenshot/shoot15.mjs` — the extended gate (new).
