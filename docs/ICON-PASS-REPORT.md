# Icon Pass + Mobile Offcanvas — Report (2026-12-04)

Owner feedback on the live preview: (1) the UI uses emojis —
remove them, use proper icons; (2) no offcanvas sidebar on
mobile — add a proper one. Both fixed in this pass, tested, and
redeployed to the preview on 129.225.123.251.

## 1. Emoji audit — every occurrence found

Method: full scan of `web/src` (plus `index.html`) for every
non-ASCII character, classified by hand. All UI-chrome offenders
were in `web/src/App.tsx` — 15 occurrences:

| # | Where | Was | Replaced with (lucide-react) |
|---|-------|-----|------------------------------|
| 1 | App.tsx nav — Dashboard | `▦` U+25A6 | `LayoutDashboard` |
| 2 | App.tsx nav — Workloads | `⬢` U+2B22 | `Boxes` |
| 3 | App.tsx nav — Wallet | `◈` U+25C8 | `Wallet` |
| 4 | App.tsx nav — Membership | `★` U+2605 | `Star` |
| 5 | App.tsx nav — Store | `✚` U+271A | `Store` |
| 6 | App.tsx nav — Claim Centre | `🎁` U+1F381 (colour emoji) | `Gift` |
| 7 | App.tsx nav — Tickets | `✉` U+2709 | `Ticket` |
| 8 | App.tsx nav — Standing | `⚖` U+2696 (emoji-presented) | `Scale` |
| 9 | App.tsx nav — Activity | `☰` U+2630 | `Activity` |
| 10 | App.tsx nav — Nodes | `▤` U+25A4 | `Server` |
| 11 | App.tsx nav — Admin | `⚙` U+2699 (emoji-presented) | `Settings` |
| 12 | PublicShell back button | `←` U+2190 arrow glyph | `ArrowLeft` |
| 13 | Workload card, paid billing line | `💶` U+1F4B6 (colour emoji) | `Banknote` |
| 14 | Workload card, start-queue line | `⏳` U+23F3 (emoji-presented) | `Hourglass` |
| 15 | Workload card, Runtime-held line | `⏸` U+23F8 (emoji-presented) | `CirclePause` |

The nav glyphs appeared twice each in the UI (sidebar + mobile
bottom nav) — both renderings now use the same lucide component.

Checked and deliberately NOT changed (typography, not icons):
em/en dashes, `·` separators, `€`, `§`, `×` (in "2×"), `…`,
curly quotes — in copy, comments and legal text. User-typed
content is rendered as data and was never in source.

## 2. Icon approach

No icon library existed (package.json: only react/react-dom),
so **lucide-react** (MIT) was added — `npm install lucide-react`
succeeded, plus `@types/node` (dev) for the guard test's fs
imports. All icons inherit `currentColor` (theme-tinted by the
existing CSS), sized to the design system: 18px in the sidebar,
20px in the bottom nav and drawer close, 15px inline in card
lines. Icon-only buttons carry accessible names: the hamburger
(`aria-label="Open menu"`, `aria-expanded`, `aria-controls`),
the drawer close (`aria-label="Close menu"`); decorative icons
are `aria-hidden`. Alignment utilities added to theme.css
(`.with-icon`, `.icon-inline`, `.icon-line`) — the three card
lines no longer rely on emoji width/baseline quirks.

Bundle effect: dist JS 301.4 → 311.5 kB (89.8 → 93.6 kB gzip);
lucide is tree-shaken to the 17 icons used.

## 3. Regression guard

`web/src/no-emoji.test.ts` — runs as part of `npm test`. It
scans every non-test source file under `web/src` plus
`index.html` and fails with file:line + codepoint if any banned
range appears (pictographs U+1F000–1FAFF, arrows U+2190–21FF,
misc technical U+2300–23FF, geometric shapes U+25A0–25FF,
dingbats/symbols U+2600–27BF, U+2B00–2BFF, U+FE0F, ‼/⁉).
Exclusions (documented in the file): `*.test.*` files, whose
fixtures may legitimately contain user text. Proven both ways:
passes on the cleaned tree; a probe commit of `🎁` into
`src/main.tsx` made it fail with `src/main.tsx:12: U+1F381`
(probe reverted).

## 4. Mobile offcanvas sidebar

Below 640px (the design system's existing breakpoint) the
topbar now has a hamburger button (lucide `Menu`, 44px touch
target) that opens the **full sidebar** as an offcanvas drawer
from the left:

- **Same content, one definition.** The sidebar JSX was
  extracted into a single `sidebarContent()` render used by
  both the desktop `<aside>` and the drawer — brand, all nav
  sections, pool meters + Runtime meter, wallet summary,
  footer links. Desktop and mobile can never drift. One
  drawer-only addition: a user row (username · role · tier +
  Log out, sharing the topbar's `logout()`), because on
  mobile the topbar's chip and Log out sit behind the
  backdrop while the drawer is open.
- Backdrop (tap to close), close button, Escape to close.
- Focus moves into the drawer on open (lands on the close
  button) and returns to the hamburger on close; body scroll
  is locked while open; `role="dialog" aria-modal="true"`.
- Slide-in is a transform animation
  (`offcanvas-in`, cubic-bezier matching the system's ease),
  disabled under `prefers-reduced-motion`.
- The bottom nav stays as it was; the drawer sits above it
  (backdrop z-40, drawer z-41 vs bottom nav z-20, topbar z-5)
  and the drawer has safe-area bottom padding. No overlap.

### Offcanvas tests (Vitest, in App.test.tsx)

4 new tests: opens with the complete sidebar content + focus
in + scroll locked + `aria-expanded`; backdrop tap closes +
focus returns + scroll restored; Escape and close button
close; a drawer nav click navigates and closes. (jsdom has no
layout — visual proof is the screenshot gate below.) The
App.test mock also gained `/api/templates` + `/api/vm-templates`
shapes, which the navigation test exposed as missing.

## 5. Test evidence (all run 2026-12-04)

- Baseline before changes: 46 tests, 45 pass + 1 flake
  (phase8 tickets test timed out under full-suite parallel
  load; passed standalone 9/9 — pre-existing flake, unrelated).
- After: **`npx vitest run` → 51/51 PASS** (46 baseline + 4
  offcanvas + 1 no-emoji guard), 10 files, no unhandled errors.
- `npm run build` → PASS (tsc + vite; 311.68 kB / 93.69 kB gzip).
- Screenshot gate against the real stack (fresh DB, built
  dist, seeded nodes: 1 Proxmox offline + 1 agent online):
  `shoot.mjs`, `shoot6.mjs`, `shoot8.mjs` re-run (dashboard,
  workloads, wallet, nodes, membership, store, claims, tickets,
  thread, admin, audit, status, terms × 1440/768/390) plus the
  new `shoot9.mjs` (dashboard-p9 ×3 widths, offcanvas OPEN and
  CLOSED at 390, with in-script assertions: drawer dialog
  appears, its pool meters are visible, Escape detaches it,
  backdrop tap detaches it). **Gate: PASS.** Captures read
  back: sidebar + bottom-nav icons render aligned at all
  widths; the open drawer shows brand, all 9 nav items with
  icons, pool/Runtime meters, wallet summary and footer links
  over a dimmed page, close button top-right; **no emoji
  visible in any capture.**

## 6. Noticed but not fixed (out of scope for a targeted pass)

- At 390px the topbar user chip wraps to two lines
  ("qa9x390 · user / · free") and the Log out button wraps —
  pre-existing, cosmetic, unchanged by this pass.
- Full-page screenshots stitch the fixed bottom nav mid-page
  (a capture artifact, not a layout defect).

## 7. Redeploy

Frontend rebuilt and the new `web/dist` shipped to
`~/scp-preview/` on 129.225.123.251 (backend unchanged — no
binary swap needed); only the `scp-preview` user service was
restarted, `scp-tunnel` untouched, so the preview URL is
unchanged: https://fall-brought-symposium-alien.trycloudflare.com
Verified from the VPS itself (this VM's egress IP gets a
Cloudflare 403 at the tunnel edge): public URL 200, API status
ok, new bundle hash served. Nothing else on the box touched;
`~/win10-class-os` untouched.
