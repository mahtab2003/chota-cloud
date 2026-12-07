// Design5 screenshot gate: the full route x width x theme
// capture set PLUS the machine checks of the fix pass, re-run
// against the ChotaCloud design-token config (heat #fa5d19,
// config radii 12/8, config surfaces/accents):
//  (a) CONTRAST assertions — WCAG ratios computed from the live
//      CSS variables in BOTH themes; text pairs must be >= 4.5:1,
//      the primary-button pair >= 3:1, meter tracks >= 2:1 against
//      the surfaces they render on. The table is printed.
//  (b) GRID assertions on the dashboard at 1440 + 390 in both
//      themes: same-row cards share top and height (+/-2px), the
//      banner spans exactly the grid width (+/-2px), the document
//      never overflows horizontally, no widget's content overflows
//      its card, widget actions sit pinned at the card bottom.
//  (c) SIDEBAR assertions at 1440x900 (user AND admin): the
//      footer links are fully inside the viewport (never clipped).
//  (d) BADGE assertions: the stopped badge renders the neutral
//      token pair, not the amber one.
//  (e) ROW-ACTION assertions: every button in a workloads table
//      row shares one height (32px desktop).
// Usage: node shoot15.mjs <baseURL> <outDir>
// Expects a fresh API (admin seed admin / admin-dev-password).
import { chromium } from 'playwright-core'
import { mkdirSync } from 'node:fs'

const base = process.argv[2] || 'http://localhost:18081'
const out = process.argv[3] || '../../docs/qa/design5'
mkdirSync(out, { recursive: true })

const exe = process.env.CHROME_EXE || `${process.env.HOME}/workspace/tools/chrome-headless-shell-linux64/chrome-headless-shell`
const browser = await chromium.launch({ executablePath: exe, args: ['--no-sandbox'] })

let failures = 0
let shots = 0
async function shot(page, route, name, theme, w, waitSel) {
  await page.goto(`${base}${route}`, { waitUntil: 'networkidle' })
  if (waitSel) await page.waitForSelector(waitSel, { timeout: 15000 }).catch(() => {})
  await page.waitForTimeout(350)
  await page.screenshot({ path: `${out}/${name}-${theme}-${w}.png`, fullPage: true })
  shots++
  console.log(`captured ${name} ${theme} ${w}px`)
}

async function themedPage(theme, w) {
  const ctx = await browser.newContext({ viewport: { width: w, height: 900 } })
  await ctx.addInitScript((t) => {
    try {
      localStorage.setItem('scp_theme', t)
    } catch {}
  }, theme)
  const page = await ctx.newPage()
  return { ctx, page }
}

async function assertTheme(page, theme, where) {
  const got = await page.evaluate(() => document.documentElement.dataset.theme)
  if (got !== theme) {
    failures++
    console.log(`THEME MISMATCH at ${where}: expected ${theme}, got ${got}`)
  }
}

async function assertAccent(page, theme, where) {
  const accent = await page.evaluate(() =>
    getComputedStyle(document.documentElement).getPropertyValue('--accent').trim(),
  )
  const want = '#fa5d19'
  if (accent !== want) {
    failures++
    console.log(`ACCENT MISMATCH at ${where}: expected ${want}, got ${accent}`)
  }
}

/* ---------- (a) contrast ---------- */
function parseColor(s) {
  s = (s || '').trim()
  let m = s.match(/^#([0-9a-f]{3,8})$/i)
  if (m) {
    let h = m[1]
    if (h.length === 3) h = h.split('').map((c) => c + c).join('')
    return [parseInt(h.slice(0, 2), 16), parseInt(h.slice(2, 4), 16), parseInt(h.slice(4, 6), 16), h.length === 8 ? parseInt(h.slice(6, 8), 16) / 255 : 1]
  }
  m = s.match(/^rgba?\(([^)]+)\)$/)
  if (m) {
    const p = m[1].split(',').map((x) => parseFloat(x))
    return [p[0], p[1], p[2], p.length > 3 ? p[3] : 1]
  }
  return null
}
function blendC(fg, bg) {
  const a = fg[3]
  return [0, 1, 2].map((i) => fg[i] * a + bg[i] * (1 - a)).concat([1])
}
function lumC(c) {
  const f = (v) => {
    v /= 255
    return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4)
  }
  return 0.2126 * f(c[0]) + 0.7152 * f(c[1]) + 0.0722 * f(c[2])
}
function ratioOf(fgS, bgS, overS) {
  let fg = parseColor(fgS)
  let bg = parseColor(bgS)
  if (!fg || !bg) return null
  if (overS) {
    const over = parseColor(overS)
    if (!over) return null
    bg = blendC(bg, over)
  }
  if (fg[3] < 1) fg = blendC(fg, bg)
  const l1 = lumC(fg)
  const l2 = lumC(bg)
  return (Math.max(l1, l2) + 0.05) / (Math.min(l1, l2) + 0.05)
}
const CONTRAST_PAIRS = [
  ['text on bg', '--text', '--bg', null, 4.5],
  ['text on glass', '--text', '--glass', null, 4.5],
  ['text-2 on glass', '--text-2', '--glass', null, 4.5],
  ['text-2 on glass-2', '--text-2', '--glass-2', null, 4.5],
  ['muted on bg', '--muted', '--bg', null, 4.5],
  ['muted on glass', '--muted', '--glass', null, 4.5],
  ['muted on glass-2', '--muted', '--glass-2', null, 4.5],
  ['muted on glass-bar', '--muted', '--glass-bar', null, 4.5],
  ['faint on glass-bar', '--faint', '--glass-bar', null, 4.5],
  ['faint on glass', '--faint', '--glass', null, 4.5],
  ['faint on glass-2', '--faint', '--glass-2', null, 4.5],
  ['link on bg', '--link', '--bg', null, 4.5],
  ['link on glass', '--link', '--glass', null, 4.5],
  ['accent-strong (heat text) on glass', '--accent-strong', '--glass', null, 4.5],
  ['ok-text on ok-dim/glass', '--ok-text', '--ok-dim', '--glass', 4.5],
  ['warn-text on warn-dim/glass', '--warn-text', '--warn-dim', '--glass', 4.5],
  ['danger-text on danger-dim/glass', '--danger-text', '--danger-dim', '--glass', 4.5],
  ['info-text on info-dim/glass', '--info-text', '--info-dim', '--glass', 4.5],
  ['violet-text on violet-dim/glass', '--violet-text', '--violet-dim', '--glass', 4.5],
  ['neutral-text on neutral-dim/glass', '--neutral-text', '--neutral-dim', '--glass', 4.5],
  ['chip-active text on chip-active bg/glass-2', '--chip-active-text', '--chip-active-bg', '--glass-2', 4.5],
  ['on-accent on accent (primary btn)', '--on-accent', '--accent', null, 3.0],
  ['track on glass', '--track', '--glass', null, 2.0],
  ['track on glass-2', '--track', '--glass-2', null, 2.0],
]
const TOKEN_NAMES = [...new Set(CONTRAST_PAIRS.flatMap((p) => [p[1], p[2], p[3]]).filter(Boolean))]
async function assertContrast(page, theme) {
  const vars = await page.evaluate((names) => {
    const cs = getComputedStyle(document.documentElement)
    const o = {}
    for (const n of names) o[n] = cs.getPropertyValue(n).trim()
    return o
  }, TOKEN_NAMES)
  console.log(`--- CONTRAST TABLE (${theme}) ---`)
  for (const [label, fg, bg, over, th] of CONTRAST_PAIRS) {
    const r = ratioOf(vars[fg], vars[bg], over ? vars[over] : null)
    const ok = r !== null && r >= th
    if (!ok) failures++
    console.log(`contrast ${theme} | ${label} | ${r === null ? 'n/a' : r.toFixed(2)} | need ${th} | ${ok ? 'OK' : 'FAIL'}`)
  }
}

/* ---------- (b) dashboard grid ---------- */
async function assertGrid(page, theme, w) {
  const g = await page.evaluate(() => {
    const R = (el) => {
      const b = el.getBoundingClientRect()
      return { x: b.x, y: b.y, w: b.width, h: b.height, bottom: b.bottom, right: b.right }
    }
    const grid = document.querySelector('.dash-grid')
    const banner = document.querySelector('[data-testid="banner-dashboard"]')
    const cards = Array.from(grid.children).map((c) => ({
      label: c.getAttribute('aria-label') || c.className,
      ...R(c),
      overY: c.scrollHeight - c.clientHeight,
      overX: c.scrollWidth - c.clientWidth,
      actionGap: (() => {
        const a = c.querySelector('.w-action')
        if (!a) return null
        return R(c).bottom - R(a).bottom
      })(),
    }))
    const rows = []
    for (const c of cards) {
      const row = rows.find((rw) => Math.abs(rw[0].y - c.y) <= 2)
      if (row) row.push(c)
      else rows.push([c])
    }
    return {
      grid: R(grid),
      banner: banner ? R(banner) : null,
      cards,
      rows: rows.map((rw) => ({
        n: rw.length,
        topSpread: Math.max(...rw.map((c) => c.y)) - Math.min(...rw.map((c) => c.y)),
        heightSpread: Math.max(...rw.map((c) => c.h)) - Math.min(...rw.map((c) => c.h)),
        labels: rw.map((c) => c.label),
      })),
      docOverflow: document.documentElement.scrollWidth - innerWidth,
    }
  })
  const tag = `grid ${theme} ${w}`
  console.log(`${tag}: rows=${JSON.stringify(g.rows)} bannerW=${g.banner?.w} gridW=${g.grid.w} docOverflow=${g.docOverflow}`)
  for (const row of g.rows) {
    if (row.topSpread > 2 || row.heightSpread > 2) {
      failures++
      console.log(`GRID FAIL ${tag}: row ${row.labels.join('/')} topSpread=${row.topSpread} heightSpread=${row.heightSpread}`)
    }
  }
  if (!g.banner || Math.abs(g.banner.w - g.grid.w) > 2 || Math.abs(g.banner.x - g.grid.x) > 2) {
    failures++
    console.log(`GRID FAIL ${tag}: banner != grid width`)
  }
  if (g.docOverflow > 1) {
    failures++
    console.log(`GRID FAIL ${tag}: horizontal document overflow ${g.docOverflow}px`)
  }
  for (const c of g.cards) {
    if (c.overY > 2 || c.overX > 2) {
      failures++
      console.log(`GRID FAIL ${tag}: widget "${c.label}" content overflows card (y=${c.overY} x=${c.overX})`)
    }
    if (c.actionGap !== null && (c.actionGap < 0 || c.actionGap > 30)) {
      failures++
      console.log(`GRID FAIL ${tag}: widget "${c.label}" action not pinned to bottom (gap=${c.actionGap})`)
    }
  }
  if (w === 1440) {
    const byLabel = Object.fromEntries(g.cards.map((c) => [c.label, c]))
    const gap = 20
    const expect8 = ((g.grid.w + gap) * 8) / 12 - gap
    const pkg = byLabel['Package & resources']
    if (!pkg || Math.abs(pkg.w - expect8) > 3) {
      failures++
      console.log(`GRID FAIL ${tag}: Package width ${pkg?.w} != 8-col span ${expect8}`)
    }
    const d = byLabel['Discord']
    const r = byLabel['Recent workloads']
    if (!d || !r || Math.abs(d.w - r.w) > 2 || Math.abs(d.x - g.grid.x) > 2) {
      failures++
      console.log(`GRID FAIL ${tag}: final row spans differ (Discord ${d?.w}@${d?.x}, Recent ${r?.w}@${r?.x})`)
    }
  }
}

/* ---------- (c) sidebar footer ---------- */
async function assertSidebar(page, theme, who) {
  const s = await page.evaluate(() => {
    const f = document.querySelector('.sidebar .footer-links')
    const p = document.querySelector('.sidebar .pool-box')
    if (!f) return null
    const fr = f.getBoundingClientRect()
    const pr = p ? p.getBoundingClientRect() : null
    return { footerBottom: fr.bottom, footerTop: fr.top, poolBottom: pr?.bottom ?? null, vh: innerHeight }
  })
  console.log(`sidebar ${theme} ${who}: ${JSON.stringify(s)}`)
  if (!s || s.footerBottom > s.vh + 1 || s.footerTop < 0 || (s.poolBottom !== null && s.poolBottom > s.footerTop + 1)) {
    failures++
    console.log(`SIDEBAR FAIL ${theme} ${who}: footer not fully visible / order broken`)
  }
}

for (const theme of ['dark', 'light']) {
  for (const w of [1440, 768, 390]) {
    // ---- public pages (signed out) ----
    let { ctx, page } = await themedPage(theme, w)
    await shot(page, '/login', 'login', theme, w, 'form')
    await assertTheme(page, theme, `login ${w}`)
    await assertAccent(page, theme, `login ${w}`)
    const loginBrand = await page.evaluate(() => document.querySelector('.auth-card .brand')?.textContent?.trim() || '')
    if (!loginBrand.includes('ChotaCloud')) {
      failures++
      console.log(`BRAND FAIL at login (${theme} ${w}): "${loginBrand}"`)
    }
    await shot(page, '/register', 'register', theme, w, 'form')
    await shot(page, '/status', 'status', theme, w, '[data-testid="status-page"]')
    await shot(page, '/terms', 'terms', theme, w, '[data-testid="legal-terms"]')
    await shot(page, '/privacy', 'privacy', theme, w, '.legal-doc')
    await shot(page, '/aup', 'aup', theme, w, '.legal-doc')
    await ctx.close()

    // ---- regular user, seeded with a workload + a ticket ----
    ;({ ctx, page } = await themedPage(theme, w))
    const uname = `qa16${theme === 'dark' ? 'd' : 'l'}${w}`
    await page.goto(`${base}/register`, { waitUntil: 'networkidle' })
    await page.fill('input[autocomplete="username"]', uname)
    await page.fill('input[autocomplete="new-password"]', 'password-123').catch(async () => {
      await page.fill('input[autocomplete="current-password"]', 'password-123')
    })
    await page.click('button.btn-primary')
    await page.waitForSelector('.dash-grid', { timeout: 15000 })
    await assertTheme(page, theme, `dashboard ${w}`)
    const ids = await page.evaluate(async () => {
      const token = localStorage.getItem('scp_token')
      const headers = { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` }
      const wl = await fetch('/api/workloads', {
        method: 'POST', headers,
        body: JSON.stringify({ name: 'gate-box', kind: 'container', cpu_percent: 25, ram_mb: 256, disk_mb: 1024 }),
      }).then((r) => r.json())
      const tk = await fetch('/api/tickets', {
        method: 'POST', headers,
        body: JSON.stringify({ subject: 'Gate ticket', category: 'general', body: 'Screenshot gate ticket body.' }),
      }).then((r) => r.json())
      return { workload: wl.id, ticket: tk.id }
    })
    console.log(`seeded user ${uname}: workload ${ids.workload}, ticket ${ids.ticket}`)

    if (w === 1440) {
      await assertContrast(page, theme)
      await assertSidebar(page, theme, 'user')
    }
    await shot(page, '/', 'dashboard', theme, w, '.dash-grid')
    const dashBtnRadius = await page.evaluate(() => {
      const b = document.querySelector('.btn-primary')
      return b ? parseFloat(getComputedStyle(b).borderTopLeftRadius) : -1
    })
    if (w === 1440 || w === 390) {
      await page.goto(`${base}/`, { waitUntil: 'networkidle' })
      await page.waitForSelector('.dash-grid', { timeout: 15000 })
      await page.waitForTimeout(350)
      await assertGrid(page, theme, w)
    }
    await shot(page, '/workloads', 'workloads', theme, w, '[data-testid="workloads-page"]')
    const band = await page.evaluate(() => !!document.querySelector('[data-testid="pool-band"]'))
    if (!band) {
      failures++
      console.log(`POOL BAND MISSING on workloads list (${theme} ${w})`)
    }
    // Fix pass: the banner on the workloads page spans the same
    // width as the content blocks below it.
    const bw = await page.evaluate(() => {
      const b = document.querySelector('[data-testid="banner-start"]')
      const bandEl = document.querySelector('[data-testid="pool-band"]')
      if (!b || !bandEl) return null
      const br = b.getBoundingClientRect()
      const pr = bandEl.getBoundingClientRect()
      return { dw: Math.abs(br.width - pr.width), dx: Math.abs(br.x - pr.x) }
    })
    if (bw && (bw.dw > 2 || bw.dx > 2)) {
      failures++
      console.log(`BANNER WIDTH FAIL on workloads (${theme} ${w}): ${JSON.stringify(bw)}`)
    }
    if (w === 1440) {
      // (d) badge palette + (e) row-action spec on the seeded row.
      const badge = await page.evaluate(() => {
        const el = document.querySelector('.badge.stopped')
        if (!el) return null
        const cs = getComputedStyle(el)
        const root = getComputedStyle(document.documentElement)
        return {
          color: cs.color,
          neutralText: root.getPropertyValue('--neutral-text').trim(),
          warnText: root.getPropertyValue('--warn-text').trim(),
        }
      })
      console.log(`badge check (${theme}): ${JSON.stringify(badge)}`)
      if (badge) {
        const pc = parseColor(badge.color)
        const pn = parseColor(badge.neutralText)
        const pw = parseColor(badge.warnText)
        const same = (a, b) => a && b && a.slice(0, 3).every((v, i) => Math.abs(v - b[i]) <= 2)
        if (!same(pc, pn) || same(pc, pw)) {
          failures++
          console.log(`BADGE FAIL (${theme}): stopped badge is not the neutral pair`)
        }
      }
      const rowBtns = await page.evaluate(() => {
        const btns = Array.from(document.querySelectorAll('.table .row-actions .btn'))
        return btns.map((b) => Math.round(b.getBoundingClientRect().height))
      })
      console.log(`row-action heights (${theme}): ${JSON.stringify(rowBtns)}`)
      if (rowBtns.length > 0 && (Math.max(...rowBtns) - Math.min(...rowBtns) > 1 || rowBtns[0] !== 32)) {
        failures++
        console.log(`ROW ACTION FAIL (${theme}): heights not uniformly 32px`)
      }
    }
    await shot(page, '/workloads/new', 'workload-create', theme, w, '[data-testid="wizard-summary"]')
    const rail = await page.evaluate(() => !!document.querySelector('[data-testid="wizard-summary"]'))
    if (!rail) {
      failures++
      console.log(`SUMMARY RAIL MISSING on wizard (${theme} ${w})`)
    }
    await shot(page, `/workloads/${ids.workload}`, 'workload-detail', theme, w, '.tabs')
    const limits = await page.evaluate(() => !!document.querySelector('[data-testid="limits-section"]'))
    if (!limits) {
      failures++
      console.log(`LIMITS SECTION MISSING on workload detail (${theme} ${w})`)
    }
    await page.click('button[role="tab"]:nth-of-type(3)')
    await page.waitForTimeout(300)
    await page.screenshot({ path: `${out}/workload-detail-data-${theme}-${w}.png`, fullPage: true })
    shots++
    console.log(`captured workload-detail-data ${theme} ${w}px`)
    await shot(page, '/wallet', 'wallet', theme, w, '[data-testid="funds-topup"]')
    await shot(page, '/membership', 'membership', theme, w, '[data-testid="membership-current"]')
    await shot(page, '/store', 'store', theme, w, '.store-grid')
    await shot(page, '/claims', 'claims', theme, w, '[data-testid="claim-daily"]')
    await shot(page, '/standing', 'standing', theme, w, '.page-head')
    await shot(page, '/activity', 'activity', theme, w, '.page-head')
    await shot(page, '/settings', 'settings', theme, w, '[data-testid="theme-control"]')
    const chrome = await page.evaluate(() => {
      const card = document.querySelector('.card')
      const btn = document.querySelector('.btn-primary')
      const r = (el) => (el ? parseFloat(getComputedStyle(el).borderTopLeftRadius) : -1)
      return {
        menuBtn: !!document.querySelector('.menu-btn'),
        themeToggle: !!document.querySelector('[data-testid="theme-toggle"]'),
        cardRadius: r(card),
        btnRadius: r(btn),
        themeControl: !!document.querySelector('[data-testid="theme-control"]'),
        brand: document.querySelector('.brand')?.textContent?.trim() || '',
      }
    })
    const effBtnRadius = chrome.btnRadius >= 0 ? chrome.btnRadius : dashBtnRadius
    console.log(`chrome check (${theme} ${w}): ${JSON.stringify({ ...chrome, btnRadius: effBtnRadius })}`)
    if (chrome.menuBtn || chrome.themeToggle || !chrome.themeControl || chrome.cardRadius < 11 || chrome.cardRadius > 13 || effBtnRadius < 7 || effBtnRadius > 9 || !chrome.brand.includes('ChotaCloud')) {
      failures++
      console.log('CHROME CHECK FAILED')
    }
    await shot(page, '/tickets', 'tickets', theme, w, '[data-testid="tickets-page"]')
    await shot(page, '/tickets/new', 'ticket-create', theme, w, 'form')
    await shot(page, `/tickets/${ids.ticket}`, 'ticket-detail', theme, w, '[data-testid="ticket-thread"]')
    await shot(page, '/no-such-page', 'notfound', theme, w, '.empty')

    // ---- wizard steps (desktop widths; mobile gets its own pass) ----
    if (w === 1440) {
      await page.goto(`${base}/workloads/new`, { waitUntil: 'networkidle' })
      await page.waitForSelector('[data-testid="wizard-summary"]', { timeout: 15000 })
      await page.waitForTimeout(400)
      await page.screenshot({ path: `${out}/wizard-step1-software-${theme}-${w}.png`, fullPage: true })
      shots++
      console.log(`captured wizard-step1-software ${theme} ${w}px`)
      await page.click('button.wz-cat:text("Games")')
      await page.waitForTimeout(250)
      await page.screenshot({ path: `${out}/wizard-step1-games-${theme}-${w}.png`, fullPage: true })
      shots++
      console.log(`captured wizard-step1-games ${theme} ${w}px`)
      await page.click('button.wz-cat:text("Sandboxes")')
      await page.waitForSelector('[data-testid="software-card-os:os-debian-13"]', { timeout: 15000 }).catch(() => {})
      await page.waitForTimeout(250)
      const osCards = await page.evaluate(() => document.querySelectorAll('[data-testid^="software-card-os:"]').length)
      console.log(`wizard OS cards (${theme}): ${osCards}`)
      if (osCards < 9) { failures++; console.log('OS CARDS CHECK FAILED') }
      await page.screenshot({ path: `${out}/wizard-step1-sandboxes-${theme}-${w}.png`, fullPage: true })
      shots++
      console.log(`captured wizard-step1-sandboxes ${theme} ${w}px`)
      await page.click('button.wz-cat:text("Games")')
      await page.waitForTimeout(200)
      await page.click('[data-testid="software-card-game:minecraft-paper"]')
      await page.click('button:text("Continue")')
      await page.waitForSelector('[data-testid^="node-card-"]', { timeout: 15000 }).catch(() => {})
      await page.waitForTimeout(300)
      await page.screenshot({ path: `${out}/wizard-step2-region-${theme}-${w}.png`, fullPage: true })
      shots++
      console.log(`captured wizard-step2-region ${theme} ${w}px`)
      await page.click('button:text("Continue")')
      await page.waitForSelector('[data-testid="size-card-balanced"]', { timeout: 15000 })
      await page.waitForTimeout(300)
      await page.screenshot({ path: `${out}/wizard-step3-sizes-${theme}-${w}.png`, fullPage: true })
      shots++
      console.log(`captured wizard-step3-sizes ${theme} ${w}px`)
      await page.click('[data-testid="size-card-custom"]')
      await page.waitForTimeout(250)
      await page.screenshot({ path: `${out}/wizard-step3-custom-${theme}-${w}.png`, fullPage: true })
      shots++
      console.log(`captured wizard-step3-custom ${theme} ${w}px`)
      await page.click('button:text("Continue")')
      await page.waitForTimeout(300)
      await page.fill('.wizard-main input.input >> nth=0', 'gate-server')
      await page.waitForTimeout(200)
      await page.screenshot({ path: `${out}/wizard-step4-review-${theme}-${w}.png`, fullPage: true })
      shots++
      console.log(`captured wizard-step4-review ${theme} ${w}px`)
    }

    if (w === 390) {
      await page.goto(`${base}/workloads`, { waitUntil: 'networkidle' })
      await page.waitForSelector('[data-testid="workloads-page"]', { timeout: 15000 })
      const tabs = await page.evaluate(() => {
        const nav = document.querySelector('[data-testid="bottom-nav"]')
        if (!nav) return { count: -1, labels: [] }
        return { count: nav.children.length, labels: Array.from(nav.children).map((c) => c.textContent.trim()) }
      })
      console.log(`bottom-nav check (${theme}): ${JSON.stringify(tabs)}`)
      if (tabs.count !== 5 || tabs.labels.join(',') !== 'Home,Workloads,Claims,Wallet,Menu') {
        failures++
        console.log('BOTTOM NAV CHECK FAILED')
      }
      await page.screenshot({ path: `${out}/bottom-nav-${theme}-390.png` })
      shots++
      console.log(`captured bottom-nav ${theme} 390px`)

      const fab = await page.evaluate(() => {
        const el = document.querySelector('.fab')
        if (!el) return { found: false }
        const r = el.getBoundingClientRect()
        const nav = document.querySelector('.bottom-nav')?.getBoundingClientRect()
        return { found: true, visible: r.width > 0 && r.bottom <= (nav ? nav.top + 1 : innerHeight), bottom: r.bottom, navTop: nav?.top }
      })
      console.log(`FAB check (${theme}): ${JSON.stringify(fab)}`)
      if (!fab.found || !fab.visible) { failures++; console.log('FAB CHECK FAILED') }
      await page.screenshot({ path: `${out}/fab-${theme}-390.png` })
      shots++
      console.log(`captured fab ${theme} 390px`)

      const dedup = await page.evaluate(() => {
        const head = document.querySelector('.page-head .btn-primary')
        return { headDisplay: head ? getComputedStyle(head).display : 'missing' }
      })
      console.log(`mobile dedup check (${theme}): ${JSON.stringify(dedup)}`)
      if (dedup.headDisplay !== 'none') { failures++; console.log('MOBILE DEDUP CHECK FAILED') }

      await page.goto(`${base}/workloads/new`, { waitUntil: 'networkidle' })
      await page.waitForSelector('[data-testid="wizard-summary"]', { timeout: 15000 })
      await page.click('[data-testid="software-card-game:minecraft-paper"]')
      await page.click('.ws-toggle')
      await page.waitForTimeout(300)
      await page.screenshot({ path: `${out}/wizard-summary-sheet-${theme}-390.png`, fullPage: true })
      shots++
      console.log(`captured wizard-summary-sheet ${theme} 390px`)
      await page.click('button:text("Continue")')
      await page.waitForTimeout(250)
      await page.click('button:text("Continue")')
      await page.waitForSelector('[data-testid="size-card-balanced"]', { timeout: 15000 })
      await page.waitForTimeout(300)
      await page.screenshot({ path: `${out}/wizard-step3-sizes-${theme}-390.png`, fullPage: true })
      shots++
      console.log(`captured wizard-step3-sizes ${theme} 390px`)

      await page.goto(`${base}/`, { waitUntil: 'networkidle' })
      await page.waitForSelector('.dash-grid', { timeout: 15000 })
      await page.click('button[aria-label="Menu"]')
      await page.waitForSelector('[role="dialog"][aria-label="Navigation menu"]', { timeout: 15000 })
      await page.waitForSelector('.offcanvas [data-testid="pool-meters"]', { state: 'visible', timeout: 15000 })
      await page.waitForTimeout(500)
      await page.screenshot({ path: `${out}/drawer-open-${theme}-390.png` })
      shots++
      console.log(`captured drawer-open ${theme} 390px`)
      await page.keyboard.press('Escape')
      await page.waitForSelector('[role="dialog"][aria-label="Navigation menu"]', { state: 'detached', timeout: 15000 })
      console.log(`drawer Escape-close verified (${theme})`)
    }
    await ctx.close()

    // ---- admin ----
    ;({ ctx, page } = await themedPage(theme, w))
    await page.goto(`${base}/login`, { waitUntil: 'networkidle' })
    await page.fill('input[autocomplete="username"]', 'admin')
    await page.fill('input[autocomplete="current-password"]', 'admin-dev-password')
    await page.click('button.btn-primary')
    await page.waitForSelector('.dash-grid', { timeout: 15000 })
    if (w === 1440) await assertSidebar(page, theme, 'admin')
    await shot(page, '/admin', 'admin', theme, w, '[data-testid="admin-page"]')
    await shot(page, '/admin/audit', 'admin-audit', theme, w, '[data-testid="admin-audit-page"]')
    await shot(page, '/admin/nodes', 'admin-nodes', theme, w, '.page-head')
    await shot(page, '/admin/settings', 'admin-settings', theme, w, '[data-testid="admin-settings-page"]')
    await shot(page, '/admin/providers', 'admin-providers', theme, w, '[data-testid="admin-providers-page"]')
    await shot(page, '/admin/roles', 'admin-roles', theme, w, '[data-testid="admin-roles-page"]')
    await shot(page, '/admin/templates', 'admin-templates', theme, w, '.page-head')
    if (w === 1440) {
      await page.click('button[role="tab"]:text("Sandbox OS templates")')
      await page.waitForTimeout(400)
      const osRows = await page.evaluate(() => document.querySelectorAll('tbody tr').length)
      console.log(`admin OS templates rows (${theme}): ${osRows}`)
      if (osRows < 9) { failures++; console.log('ADMIN OS TAB CHECK FAILED') }
      await page.screenshot({ path: `${out}/admin-templates-os-${theme}-${w}.png`, fullPage: true })
      shots++
      console.log(`captured admin-templates-os ${theme} ${w}px`)
    }
    await shot(page, '/admin/store-items', 'admin-store-items', theme, w, '.page-head')
    await shot(page, '/admin/fraud', 'admin-fraud', theme, w, '.page-head')
    await ctx.close()
  }
}

// "system" mode resolves from the OS preference pre-paint.
{
  const ctx = await browser.newContext({ viewport: { width: 390, height: 900 }, colorScheme: 'light' })
  await ctx.addInitScript(() => {
    try {
      localStorage.setItem('scp_theme', 'system')
    } catch {}
  })
  const page = await ctx.newPage()
  await page.goto(`${base}/login`, { waitUntil: 'networkidle' })
  await page.waitForTimeout(300)
  const resolved = await page.evaluate(() => document.documentElement.dataset.theme)
  console.log(`system-mode check: OS light -> data-theme=${resolved}`)
  if (resolved !== 'light') { failures++; console.log('SYSTEM MODE CHECK FAILED') }
  await page.screenshot({ path: `${out}/system-mode-light-390.png`, fullPage: true })
  shots++
  await ctx.close()
}

await browser.close()
console.log(`shots=${shots} failures=${failures}`)
console.log(failures === 0 ? 'DESIGN5_SHOTS_DONE' : `DESIGN5_SHOTS_DONE_WITH_${failures}_FAILURES`)
