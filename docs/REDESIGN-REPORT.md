# Frontend Redesign — Report (2026-12-05)

Owner verdict on the Phase 0–8 UI: "too crude", and list / create /
modify must be individual pages. This pass rebuilt the frontend
(`web/` only — **the Go API is untouched**) around proper routing, a
refined design system, and a page per resource. Feature parity with
the old single-page UI is mandatory and was verified item by item
(checklist below).

## Architecture

- **react-router-dom 7.18.7**, **HashRouter**. The Go binary serves
  `web/dist` through a plain `http.FileServer` (no SPA fallback) and
  the backend could not change, so hash URLs are what keep refresh
  and deep links working on every route. Route names are canonical;
  if a server-side fallback is ever added, switching to
  BrowserRouter is a one-line change.
- Shared shell (`app/Shell.tsx`): desktop sidebar + mobile offcanvas
  drawer (one shared sidebar render, backdrop / Escape / close
  button, focus in on open and back to the trigger on close) +
  mobile bottom nav. Pool + Runtime meters stay in the sidebar.
- Cross-cutting pieces: `app/AppContext.tsx` (account / pool /
  workloads / balances / runtime / suspension, 15 s polling as
  before), `app/Toasts.tsx` (action results are toasts now, not
  inline text), `app/ui.tsx` (page headers with breadcrumbs, stat
  cards, state badges, empty / error / loading states), and
  `app/pagination.tsx`.
- `theme.css` was rewritten as a design system: dark-first tokens,
  8 pt spacing scale, Inter type scale, layered surfaces (app /
  card / raised), 1 px borders, soft shadows, one accent, semantic
  state colours, tables that become labelled cards on mobile.

## Route map (as built)

Public: `/login` `/register` `/status` `/terms` `/privacy` `/aup`

Signed in:

| Route | Page |
|---|---|
| `/` | Dashboard (stats, Discord link, recent workloads, banner) |
| `/workloads` | List — search, kind chips, state filter, sort, pagination |
| `/workloads/new` | Create — sectioned form, template / VM-template pickers, paid builder with live EUR price, inline validation, sticky submit bar |
| `/workloads/:id` | Detail — overview, lifecycle actions (start / stop / restart / delete, cancel renewal), Edit slot (see below), backups or snapshots, logs, ports, paid billing |
| `/wallet` | Balances, Funds top-up packs, payment history (incl. refund-blocked reasons), Runtime top-up, ledger |
| `/membership` | Current tier, buy / renew with tokens, auto-renew, fake-provider cash checkout |
| `/store` | Resource Store items (escalating prices, caps) + purchase history |
| `/claims` | Claim Centre — daily, sponsored links, Discord boost, invites, claims history |
| `/standing` | Standing record + appeal entry point |
| `/activity` | Own audit log |
| `/tickets` | List (status filter chips, unread badges) |
| `/tickets/new` | Create (appeals arrive preselected from Standing) |
| `/tickets/:id` | Thread (reply, close; staff also resolve) |
| `/admin` | Console — stats, accounts (suspend / restore / clear review), ticket queue, grants |
| `/admin/audit` | Audit viewer — filters, pagination, per-entry details / diff |
| `/admin/nodes` | Node registry + heartbeat status |
| `/admin/settings` | Platform settings — entry-list editor (shell, below) |
| `/admin/providers` | Providers — entry-list editor (shell, below) |
| `/admin/roles` | Roles & permissions matrix (shell, below) |
| `*` | 404 (inside the shell when signed in, public layout when not) |

## Owner additions (2026-12-05 steers) — designed-for vs wired

1. **Pagination — REAL now.** Client-side pagination (page-size
   selector 5 / 10 / 25 / 50, prev / next, page numbers, "x–y of z")
   on workloads, tickets, admin accounts, audit, nodes, store
   history, wallet ledger, claims history and activity. One hook
   (`usePagination`) + one control component; when the API gains
   server-side pagination the swap is a data-layer change only.
2. **`/admin/settings` + `/admin/providers` — real pages, editing is
   a shell.** Both are entry-list editors (tables of named entries
   with current value + source). Values are read live from today's
   APIs (`/api/money`, `/api/membership`, `/api/store`,
   `/api/claims`, `/api/runtime`, `/api/banners`). There is no
   configuration API yet, so every Edit button is present but
   disabled and a notice states plainly that editing arrives with
   the hardening phase. **Nothing fake-saves.**
3. **Full CRUD editors where the API allows.** Create pages are
   complete forms; every update/delete the API supports is wired
   (workload lifecycle + cancel renewal, ticket reply / status,
   membership auto-renew, admin suspend / restore / grants). Where
   update is missing — workload resize — the detail page carries a
   reserved **Edit** section that says so; no fake save.
4. **Role / entry-based admin (steer 2).** Settings and Providers
   are entry lists, not hard-coded forms, so the hardening phase can
   back them with DB entries without redesign. **`/admin/roles`** is
   a shell in the same style: roles list (live account counts from
   `/api/admin/overview`) + a roles × capability permissions matrix
   whose checkboxes reflect what the API enforces today and are
   disabled until the configuration API. **`/admin/audit`** is
   designed as the log of record: each entry expands to a details
   view, and change details in the form `field: before → after`
   render as a diff table (parser is wired and unit-tested; the
   entries themselves arrive with the hardening phase's config API —
   today's entries show their full recorded detail).
5. Previous requirements kept: 390 px topbar wrap fixed (user chip
   collapses, topbar is one line — visible in the 390 captures),
   lucide icons only, offcanvas behaviour unchanged.

## Parity checklist (old UI → redesign)

All verified present and working; the flows are covered by the
ported Vitest suite and the screenshot gate:

- [x] Register / login / logout, admin gating
- [x] Discord link simulation (+1 GB pool effect shown in meters)
- [x] Workload lifecycle: create (game / container / VM, engine
      picker, cloud-init), start / stop / restart / delete
- [x] Queue position + leave queue, parked / hibernated limbo
      countdowns, Runtime hold note
- [x] Logs viewer (game / container detail)
- [x] Backups (game, 5 slots, create / restore / delete)
- [x] Snapshots (paid add-on, €0.50/mo, restore / delete)
- [x] Paid builder with live EUR price + Funds guard, paid badges,
      billing states, past-due warning, cancel renewal
- [x] Membership buy / renew (tokens), auto-renew toggle, fake
      cash checkout labelling
- [x] Store purchases with +10 % escalating prices and caps,
      purchase history
- [x] Claims: daily + streak, sponsored links (cap, no surveys —
      ever), 500-token boost rule, invites with 7-day hold
- [x] Funds top-up packs (€1 / €5 / €10) with FAKE provider warning,
      payment history, blocked-refund display
- [x] Runtime balance / burn / buy with tokens, grace + hold states
- [x] Tickets: list, create, thread, reply, close / resolve,
      unread badges; suspension appeals linked to standing entries
- [x] Standing record with enforcement ladder explanation
- [x] Admin: stats, accounts (pool + balances), suspend / restore /
      clear review, ledger grants, ticket queue
- [x] Audit viewer with account / action / date filters
- [x] Node registry with driver badges + heartbeat status
- [x] Public status page, legal pages (terms / privacy / AUP)
- [x] Banner slots (dashboard, start) with fake-provider labelling
- [x] Error surfaces: API errors land in toasts / error states with
      retry; suspension banner; rate-limit errors surface the same
      way (no behaviour change — same API contract)

## Tests

- Baseline at HEAD `0e1be10`: **51** Vitest tests. Final: **59/59
  pass** (11 files), typecheck clean, production build passes.
- Ported, not deleted: every baseline test's assertions survive.
  Where the redesign changed the surface, assertions were adapted
  and the fact checked is unchanged:
  - Template / VM provenance moved from list cards to the detail
    page definition list (phase3 / phase4).
  - Backups section + the free-tier snapshot sentence moved from
    the list page to the detail page (phase5 / phase7).
  - Inline success messages became toasts (membership, claims,
    wallet checkout, admin grants — phase6 / 7 / 8).
  - The tickets test now walks the real route flow list → create →
    thread; the audit test targets the dedicated `/admin/audit`
    page; the appeal test follows the Standing → preselected
    create form → submit path (phase8).
  - Signed-out test lands on `/login` (register is one link away);
    drawer nav items are links now, not buttons (App.test).
  - Node fixtures were corrected to the API's actual field names
    (`status`, `running_count`, capacities) and the template
    fixture gained `container_ports` — fixture bugs, not UI ones.
- New tests (8, `redesign.test.tsx`): list pagination controls,
  create-page validation (empty name, below template minimum —
  nothing posts), settings / providers / roles shells (live values,
  config notice, every Edit disabled, no save button), audit
  `parseChangeDetail` + expandable diff view.
- The no-emoji guard test still passes and now also covers the new
  file layout (it scans all of `src/`); it caught one real offender
  during the build — the "→" glyph in admin copy was removed (the
  audit parser still recognises it in data via a unicode escape).

## Screenshot gate

`tools/screenshot/shoot10.mjs` against a fresh local API + the new
dist: **23 routes × 3 widths (1440 / 768 / 390) = 69 captures + the
390 drawer-open capture = 70**, plus a viewport check that the
mobile bottom nav never covers page-end content. Every capture was
read back (key pages full-size, all pages via per-width contact
sheets). Result: **PASS** — consistent design system at all widths,
tables become cards on mobile, no overflow, topbar on one line at
390, drawer shows brand / nav / pool meters. Captures live in
`docs/qa/redesign/`.

Known gate artefact (not a UI bug): the 1440 dashboard capture was
taken in the same second the seed workload was created through the
API, so its stat cards predate the create; the list page and the
later viewport capture show the workload correctly.

## Redeploy (preview)

- Shipped `web/dist` file-by-file with explicit paths to
  `~/scp-preview/web/` on 129.225.123.251; md5 verified identical
  (index `174ef5dc…`, css `2d6de618…`, js `98e97a45…`).
- Restarted **only** `scp-preview`; `scp-tunnel` untouched (both
  active after).
- Verified from the VPS: local index 200 referencing the new
  bundle, `/api/status` ok, public URL
  https://fall-brought-symposium-alien.trycloudflare.com serves
  index 200 and the new JS with the same md5 as the local build.

## Commits (local only, never pushed)

- `55c6033` — redesign source
- `c4a13ac` — ported + new tests (59/59)
- (this report + gate captures committed with it)

## Dropped from the old UI

Nothing. Every feature, message and honest-labelling string from
the old UI is present; three past-due / renewal sentences were kept
verbatim from the old copy. The only structural change is that
inline forms and inline result text became dedicated pages and
toasts — which is what was asked for.
