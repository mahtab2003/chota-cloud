# Design5 — ChotaCloud design system (2026-12-07)

Owner order: "use these config" — a complete design-token config
for a Firecrawl-style system named **ChotaCloud**, supplied
2026-12-07. The config is saved verbatim as the source of truth
at `docs/design-system/chotacloud-design-tokens.yaml` and is now
implemented as the token layer of `web/src/theme.css`, driving
both themes. It supersedes the Design4/FixPass Halfmoon tokens
where they conflict (accent, radii, surfaces). The fix-pass
machine gates were re-run against the new tokens and pass:
**gate `tools/screenshot/shoot16.mjs` → 213 captures, 0 failures**
(`docs/qa/design5/`), **Vitest 94/94**, production build clean.
Go API untouched (no brand string leaks into API output —
`/api/status` and the legal pages carry no product name; the
legal copy lives in the frontend and never used it).

Commits (local only, never pushed): `63d4e05` implementation,
this report + captures in the follow-up commit.

## Before → after (headline values)

| Token | Design4/FixPass | Design5 (config) |
|---|---|---|
| Accent (dark) | `#ff7a18` | **heat `#fa5d19`** |
| Accent (light) | `#e05e00` | **heat `#fa5d19`** (one value, both themes) |
| Card radius | 6px | **12px** |
| Control radius | 4px | **8px** |
| Badge radius | 3px | **8px** |
| Large surface radius | — | **16px** (`--radius-lg`) |
| Dark surfaces | `#17191d / #1f2227 / #26292f` | **`#0a0a0a / #171717 / #1f1f1f`** (+ lighter `#141414`) |
| Light surfaces | `#f4f5f7 / #ffffff` | **`#f9f9f9 / #ffffff`** (+ lighter `#fbfbfb`) |
| Borders (light) | `#d3d7dd / #b4bac2` | **`#e8e8e8` muted (default) / `#e6e6e6` loud / `#ededed` faint** |
| Borders (dark) | `#383c43 / #4b5058` | **`#333333 / #404040 / #2a2a2a`** |
| Primary text | `#eef0f2 / #17191c` | **`#f5f5f5 / #262626`** (accent-black) |
| Links | heat (`--accent-strong`) | **bluetron** (config tertiary) |
| Body size / weights | 15px, up to 800 | **14px (body-medium), 400/450/500 only** |
| Motion curve | `cubic-bezier(.32,.72,.24,1)`, translateY press | **`cubic-bezier(.25,.1,.25,1)`, scale press (.995 primary / .99 small)** |

## Token mapping (config → CSS var → where used)

| Config token | CSS var(s) | Used by |
|---|---|---|
| heat-100 `#fa5d19` | `--accent`, `--heat-100` | primary buttons, brand mark, meter fills, active states, focus outline, FAB |
| heat-4…90 scale | `--heat-4/8/12/16/20/40/90` | hover/selected tints, chip tint, input focus ring (16), selection (20), ASCII flame (40), primary hover (90) |
| background-base / lighter | `--bg`, `--bg-lighter` | page background; nested-section tint |
| surface / surface-raised | `--glass`, `--glass-2` (+ `--overlay`) | cards, inputs, pool box / raised panels, menus, toasts, drawer |
| border-faint / muted / loud | `--border-soft`, `--border`, `--border-strong` | dividers / default borders (cards, inputs, tables) / emphasis borders |
| accent-black | `--text` | primary text + icons |
| black-alpha steps (light) / white-alpha (dark) | `--alpha-1…88` (per theme) | secondary-button fills (4 hover 6 active 7), chips, segmented tracks, nav hover/active, text ramp steps |
| text ranking | `--text-2` (α88/72), `--muted` (α72/56), `--faint` (α64/48) | secondary / muted / faint text — all AA-measured (table below) |
| accent-forest `#42c366` | `--ok`, `--ok-text`, `--ok-dim`, `--ok-border` | running/active/online/paid badges, success toasts, chart fills |
| accent-honey `#ecb730` | `--warn*` | queued/starting/pending/open badges, notices, hot meters |
| accent-crimson `#eb3424` | `--danger*`, `.btn-danger` fill | suspended/error/past-due badges, destructive buttons (solid), full meters |
| accent-bluetron `#2a6dfb` | `--info*`, `--link` | awaiting_user badge/info, **all links** |
| accent-amethyst `#9061ff` | `--violet*` | parked/hibernated/resolved badges |
| (neutral) | `--neutral-*` | stopped/closed/created badges (alpha grey, both themes) |
| illustrations-faint/muted/default | `--illustrations-*` | decorative fills (skeleton family, empty-state art) |
| heat + accents, P3 | same vars under `@media (color-gamut: p3)` | wide-gamut displays only; sRGB hex is the fallback |
| primary-button shadow | `--shadow-heat` (config stack, verbatim) | `.btn-primary`, `.fab` — the one loud depth moment |
| typography tokens | `--fs-xs…2xl` + element rules | h5 page titles 24/500, label-large section titles 16/450, label-medium buttons/nav 14/450, body-medium 14/400, body-input 15 inputs, mono for data/IDs |
| spacing 4px rhythm | `--sp-1…24` | all layout spacing (unchanged scale, config-confirmed) |
| rounded sm/md/lg/full | `--radius-sm 8`, `--radius 12`, `--radius-lg 16`, `999px`/`50%` | controls / cards, menus, modals / large surfaces / pills, avatars, switch |

Component tokens applied literally: primary = heat fill +
accent-white + 40px + 8/16 padding + warm shadow; secondary =
alpha-4 fill (hover α-6, active α-7); tertiary = transparent;
destructive = solid crimson + white; small = 32px; large = 48px;
input = surface + 1px border-muted + 40px + body-input; card =
surface + 1px border-muted + 12px + 24px padding. Focus-visible
= 2px heat outline on every interactive element (the old rule's
stray `border-radius: 2px` override, which mutated the focused
element's own radius, is gone).

## Deviations from the config (each with its reason)

1. **SuisseIntl → Inter.** SuisseIntl is commercial and
   unavailable; Inter (the app's existing stack, weights
   400/450/500 now loaded) carries the config's sizes, weights
   and letter-spacing. Documented per the brief.
2. **Geist Mono — used, via Fontsource.** `@fontsource/geist-mono`
   (400 + 500) installed cleanly and is bundled locally
   (`src/main.tsx` imports); `--mono` = `"Geist Mono", ui-monospace,
   "SF Mono", …`. No CDN dependency.
3. **AA alpha step-ups (the config's own AA rule wins).**
   - Light `--faint`: config-implied black-alpha-56 measures
     **3.67:1** on surface → stepped to **alpha-64** (4.59–4.65:1).
   - Light `--muted`: alpha-72 (5.91–6.06:1) instead of 64, to
     keep a visible rank step above the stepped-up faint.
   - Dark `--faint`: white-alpha-48 (4.79–4.95:1); alpha-44
     measured 4.36:1 and was rejected.
   - Dark `--muted` = white-alpha-56, the config's own
     white-alpha step (6.05–6.48:1).
4. **Accent text variants.** The config solids are exact for
   fills/dots/borders, but as *text* two fail AA on their real
   backgrounds, so per-theme text variants sit beside them (the
   config's "slightly brighter in Dark" clause covers the dark
   direction; light variants darken instead):
   - `--link`: config bluetron `#2a6dfb` = 4.26:1 on light bg /
     3.99:1 on dark surface → light `#1f5bf0` (5.23/5.51), dark
     `#6b93ff` (6.83/6.18). Badge info text: `#1750d4` / `#7ba2ff`.
   - `--accent-strong` (heat as text): light `#c74508` (4.90),
     dark = heat itself (5.67 — heat passes on dark).
   - Badge text for forest/honey/crimson/amethyst tuned per theme
     (`#1c7a3d`, `#7c5607`, `#c22418`, `#6543c4` light; `#6fdc8f`,
     `#f2cd6b`, `#ff8a7d`, `#bda2ff` dark) — all ≥4.5:1 on their
     tints (table below).
   - Dark selected-chip text: heat on heat-16 measured 4.24:1 in
     the first gate run → `#ff8a52` (5.74:1). Light chip text
     `#b93f06` on heat-12 (4.68:1).
5. **White on heat = 3.16:1, kept.** The config explicitly
   prescribes accent-white on heat-100 for the primary button;
   the gate keeps the fix-pass ≥3:1 threshold for this pair
   (large/UI component) rather than the 4.5:1 text threshold.
   Same story for white on crimson (destructive): 4.16:1,
   config-prescribed pairing.
6. **Meter track colour.** The config has no track token; the
   fix-pass gate requires ≥2:1 visibility. Light `#b0b0b0`
   (2.10–2.17:1), dark `#595959` (2.35–2.56:1) — plain neutrals
   in the config's spirit.
7. **`--sp-5` (20px) retained.** The config rhythm jumps
   16 → 24; the app's layout uses one intermediate 20px step
   (content gaps, card-adjacent spacing). Kept to avoid a
   layout-wide respacing the owner didn't ask for.
8. **Content max-width 1200px** (was 1320px) per the config's
   layout note; the sidebar shell is unchanged.
9. **Spinner under reduced-motion.** The global reduced-motion
   block now kills page-in, toast, shimmer and transition
   durations; the spinner's rotation is also stopped (config:
   drop looping animation) leaving a static heat-topped ring so
   the loading state still reads.
10. **P3 scope.** P3 values apply to the solid brand/accent
    tokens only; the heat *alpha* scale stays sRGB-based (the
    config lists no P3 alpha steps).

## Brand rename

Visible product name **SingleCloud → ChotaCloud**: sidebar +
drawer wordmark, auth screens, `<title>` ("ChotaCloud"), the
topbar fallback title, and the gate asserts the rendered brand
on login and in the shell for every route/width/theme. The
brand mark is now a **flame** in a heat tile (Lucide `Flame`);
the wordmark text itself is one colour (accent-black) per the
system. Code packages, DB names, service names and the
`scp_*` storage keys are untouched, as ordered. One restrained
**ASCII flame** (5 lines, Geist Mono, heat-40, static) sits at
the top of the auth card — read back in the captures, it reads
as a quiet signature, not a gimmick; it is `aria-hidden` and
needs no reduced-motion handling (no animation).

## Contrast gate (machine-measured from the live CSS vars)

All 24 pairs pass in **both** themes (48/48). Full table:

| Pair | Dark | Light | Need |
|---|---|---|---|
| text on bg | 18.16 | 14.37 | 4.5 |
| text on glass | 16.44 | 15.13 | 4.5 |
| text-2 on glass | 9.69 | 10.31 | 4.5 |
| text-2 on glass-2 | 9.12 | 10.04 | 4.5 |
| muted on bg | 6.48 | 5.91 | 4.5 |
| muted on glass | 6.30 | 6.06 | 4.5 |
| muted on glass-2 | 6.05 | 5.96 | 4.5 |
| muted on glass-bar | 6.37 | 6.06 | 4.5 |
| faint on glass-bar | 4.95 | 4.65 | 4.5 |
| faint on glass | 4.92 | 4.65 | 4.5 |
| faint on glass-2 | 4.79 | 4.59 | 4.5 |
| link on bg | 6.83 | 5.23 | 4.5 |
| link on glass | 6.18 | 5.51 | 4.5 |
| accent-strong (heat text) on glass | 5.67 | 4.90 | 4.5 |
| ok-text on ok-dim/glass | 8.15 | 4.85 | 4.5 |
| warn-text on warn-dim/glass | 8.68 | 6.02 | 4.5 |
| danger-text on danger-dim/glass | 6.94 | 5.10 | 4.5 |
| info-text on info-dim/glass | 6.31 | 5.72 | 4.5 |
| violet-text on violet-dim/glass | 7.06 | 5.71 | 4.5 |
| neutral-text on neutral-dim/glass | 8.27 | 5.62 | 4.5 |
| chip-active text on chip bg/glass-2 | 5.74 | 4.68 | 4.5 |
| on-accent on accent (primary btn) | 3.16 | 3.16 | 3.0 |
| track on glass | 2.56 | 2.17 | 2.0 |
| track on glass-2 | 2.35 | 2.10 | 2.0 |

## Gate results (shoot16, all machine-checked)

- **213 captures, 0 failures** — all routes × 1440/768/390 ×
  both themes + wizard steps + system-mode proof.
- **Grid**: every dashboard row top/height spread **0px** at
  1440 + 390 in both themes; banner == grid width (1112px @1440,
  350px @390); document overflow **0px**; widget actions pinned.
- **Radii (new assertions)**: card **12px**, primary button
  **8px** measured live in every chrome check (the button radius
  is measured on the dashboard — /settings renders no primary
  button; run 1 exposed that the fix-pass gate had silently read
  −1 there under its old ≤4 condition).
- **Sidebar**: footer bottom 880px in a 900px viewport, user +
  admin, both themes.
- **Badges**: stopped renders the neutral pair in both themes
  (computed `rgba(255,255,255,0.72)` dark / `rgba(38,38,38,0.72)`
  light == `--neutral-text`).
- **Row actions**: heights [32, 32, 32] both themes.
- **Chrome**: no hamburger, no chrome theme toggle, theme
  control present on /settings, brand reads "ChotaCloud",
  accent var == `#fa5d19` in both themes, exactly-5 bottom tabs,
  FAB, mobile dedup, drawer, OS cards ≥9, admin OS rows ≥9,
  system mode resolves from the OS.
- **Read back visually**: dashboard (both themes), login,
  settings, wizard step 3 — heat is disciplined (primary
  actions, selection, meter fills, brand mark; not orange
  soup), surfaces are the config neutrals, the primary button's
  warm shadow is present and tasteful, the type scale landed
  (24px titles, 450-weight labels, calmer hierarchy). A pixel
  sample of the sidebar wordmark confirms one-colour text (an
  apparent tint in the downscaled capture was headless font
  fringing, verified by crop + colour histogram).
- Gate history: run 1 = 213 captures / 7 failures (dark chip
  text 4.24 + the btnRadius measurement flaw above); both fixed,
  run 2 = **0 failures** on a fresh DB.

## Tests

- Vitest **94/94** (16 files). Updated: the Design4 token block
  (now asserts the ChotaCloud tokens, config radii, P3 block,
  warm-shadow stack, retired oranges absent) and the App drawer
  brand assertion ("ChotaCloud"). No test deleted.
- `tsc -b` + production build clean; built CSS 94.3 kB, zero
  `backdrop-filter`. Geist Mono font files bundled (16 files).
- Go suite untouched and not re-run — no Go file changed.

## Files changed

- `docs/design-system/chotacloud-design-tokens.yaml` — the
  owner config, verbatim (new).
- `web/src/theme.css` — token layer + component rules rebuilt
  on the config (heat/alpha/semantic tokens, P3 block, type
  scale, weights 400/450/500, radii, component tokens, motion).
- `web/src/app/Shell.tsx` — ChotaCloud wordmark + fallback
  title, flame brand mark.
- `web/src/pages/Auth.tsx` — ChotaCloud brand, flame mark,
  ASCII-flame motif.
- `web/index.html` — `<title>ChotaCloud</title>`, theme-color
  metas on the new bases, Inter weights 400/450/500.
- `web/src/main.tsx` — Fontsource Geist Mono 400/500 imports.
- `web/src/components/charts.tsx` — STATE_COLORS = config
  accents; donut weights 500.
- `web/src/pages/dashboard/widgets.tsx` — one inline weight
  700 → 500.
- `web/package.json` / `package-lock.json` — `@fontsource/geist-mono`.
- `web/src/design4.test.tsx`, `web/src/App.test.tsx` — the
  assertion updates above.
- `tools/screenshot/shoot16.mjs` — the Design5 gate (new).
- `docs/qa/design5/` — 213 gate captures.

## Redeploy (preview, 129.225.123.251)

Web dist only — the preview server serves `~/scp-preview/web/`
live from disk (SCP_WEB_DIR), so **no service was restarted**
and the binary did not change. Previous web kept as
`~/scp-preview/web.pre-design5.bak`. All **19 dist files**
uploaded file-by-file and **md5-verified identical** between
local dist and the VPS (index.html `bd12c5ae…`, JS
`index-DCnljnOz.js` `e98858b8…`, CSS `index-DY_qF7aE.css`
`fae8766e…`); the two stale Design4-era assets were removed.
Tunnel/agent/fakedocker/DB untouched.

Verified from the VPS: public URL
https://fall-brought-symposium-alien.trycloudflare.com → **200**,
served `<title>ChotaCloud</title>`, new CSS bundle served
(94,328 B, contains the heat tokens), `/api/status` **ok** with
**nodes_online 1/1** and the 12 seeded workloads intact; all
four user services (scp-preview, scp-tunnel, scp-agent,
scp-fakedocker) active.

## Honest limits

- Gate captures render in the headless browser's font stack for
  Inter (Google Fonts unreachable from this VM, as before);
  Geist Mono *is* bundled and renders for real. Inter loads
  normally in real browsers.
- The P3 block is exercised only by the CSS cascade — the
  headless browser is sRGB, so P3 values are asserted present
  in source (Vitest) but not screenshot-verified.
- White-on-heat (3.16:1) and white-on-crimson (4.16:1) are
  below the 4.5:1 text threshold by the config's own explicit
  prescription (deviation 5); they pass the gate's ≥3:1
  large/UI-component threshold.
- Everything else about the preview is unchanged: providers
  are still FAKE behind real interfaces, the demo node is
  simulated hardware, and the owner's own test remains the
  final gate.
