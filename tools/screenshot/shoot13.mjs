// Altare pass screenshot gate: EVERY route at 1440 / 768 / 390 in
// BOTH themes (dark + light), PLUS the create wizard at each step
// (desktop), the size preset cards (desktop + mobile), the mobile
// summary sheet, and a 390px capture proving the bottom bar has
// exactly 5 tabs. Altare-fidelity checks are programmatic: the
// --accent token per theme, the wizard summary rail, the list
// meters band, and the 5-tab count are asserted, not eyeballed.
// Usage: node shoot13.mjs <baseURL> <outDir>
// Expects a fresh API (admin seed admin / admin-dev-password).
import { chromium } from 'playwright-core'
import { mkdirSync } from 'node:fs'

const base = process.argv[2] || 'http://localhost:18081'
const out = process.argv[3] || '../../docs/qa/altare'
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

// Altare fidelity: the accent token must be the Altare orange in
// both themes (blue retired).
async function assertAccent(page, theme, where) {
  const accent = await page.evaluate(() =>
    getComputedStyle(document.documentElement).getPropertyValue('--accent').trim(),
  )
  const want = theme === 'dark' ? '#ff7a18' : '#e05e00'
  if (accent !== want) {
    failures++
    console.log(`ACCENT MISMATCH at ${where}: expected ${want}, got ${accent}`)
  }
}

for (const theme of ['dark', 'light']) {
  for (const w of [1440, 768, 390]) {
    // ---- public pages (signed out) ----
    let { ctx, page } = await themedPage(theme, w)
    await shot(page, '/login', 'login', theme, w, 'form')
    await assertTheme(page, theme, `login ${w}`)
    await assertAccent(page, theme, `login ${w}`)
    await shot(page, '/register', 'register', theme, w, 'form')
    await shot(page, '/status', 'status', theme, w, '[data-testid="status-page"]')
    await shot(page, '/terms', 'terms', theme, w, '[data-testid="legal-terms"]')
    await shot(page, '/privacy', 'privacy', theme, w, '.legal-doc')
    await shot(page, '/aup', 'aup', theme, w, '.legal-doc')
    await ctx.close()

    // ---- regular user, seeded with a workload + a ticket ----
    ;({ ctx, page } = await themedPage(theme, w))
    const uname = `qa13${theme === 'dark' ? 'd' : 'l'}${w}`
    await page.goto(`${base}/register`, { waitUntil: 'networkidle' })
    await page.fill('input[autocomplete="username"]', uname)
    await page.fill('input[autocomplete="new-password"]', 'password-123').catch(async () => {
      await page.fill('input[autocomplete="current-password"]', 'password-123')
    })
    await page.click('button.btn-primary')
    await page.waitForSelector('.stat-grid', { timeout: 15000 })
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

    await shot(page, '/', 'dashboard', theme, w, '.stat-grid')
    await shot(page, '/workloads', 'workloads', theme, w, '[data-testid="workloads-page"]')
    // Altare fidelity: the apps list leads with the package meters band.
    const band = await page.evaluate(() => !!document.querySelector('[data-testid="pool-band"]'))
    if (!band) {
      failures++
      console.log(`POOL BAND MISSING on workloads list (${theme} ${w})`)
    }
    await shot(page, '/workloads/new', 'workload-create', theme, w, '[data-testid="wizard-summary"]')
    // Altare fidelity: the sticky summary rail exists on the wizard.
    const rail = await page.evaluate(() => !!document.querySelector('[data-testid="wizard-summary"]'))
    if (!rail) {
      failures++
      console.log(`SUMMARY RAIL MISSING on wizard (${theme} ${w})`)
    }
    await shot(page, `/workloads/${ids.workload}`, 'workload-detail', theme, w, '.tabs')
    // Altare Part B fidelity: the Limits section renders on the detail page.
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
      // category rail filter
      await page.click('button.wz-cat:text("Games")')
      await page.waitForTimeout(250)
      await page.screenshot({ path: `${out}/wizard-step1-games-${theme}-${w}.png`, fullPage: true })
      shots++
      console.log(`captured wizard-step1-games ${theme} ${w}px`)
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
      // Bottom bar: exactly 5 tabs (programmatic proof + capture).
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

      // FAB visible on the workloads list, above the tab bar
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

      // Wizard on mobile: summary sheet expanded + size cards.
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

      // drawer open (glass overlay in both themes)
      await page.goto(`${base}/`, { waitUntil: 'networkidle' })
      await page.waitForSelector('.stat-grid', { timeout: 15000 })
      await page.click('button[aria-label="Open menu"]')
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
    await page.waitForSelector('.stat-grid', { timeout: 15000 })
    await shot(page, '/admin', 'admin', theme, w, '[data-testid="admin-page"]')
    await shot(page, '/admin/audit', 'admin-audit', theme, w, '[data-testid="admin-audit-page"]')
    await shot(page, '/admin/nodes', 'admin-nodes', theme, w, '.page-head')
    await shot(page, '/admin/settings', 'admin-settings', theme, w, '[data-testid="admin-settings-page"]')
    await shot(page, '/admin/providers', 'admin-providers', theme, w, '[data-testid="admin-providers-page"]')
    await shot(page, '/admin/roles', 'admin-roles', theme, w, '[data-testid="admin-roles-page"]')
    await shot(page, '/admin/templates', 'admin-templates', theme, w, '.page-head')
    await shot(page, '/admin/store-items', 'admin-store-items', theme, w, '.page-head')
    await shot(page, '/admin/fraud', 'admin-fraud', theme, w, '.page-head')
    await ctx.close()
  }
}

await browser.close()
console.log(`shots=${shots} failures=${failures}`)
console.log(failures === 0 ? 'ALTARE_SHOTS_DONE' : `ALTARE_SHOTS_DONE_WITH_${failures}_FAILURES`)
