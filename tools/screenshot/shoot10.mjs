// Redesign screenshot gate: EVERY route at 1440 / 768 / 390,
// plus the offcanvas drawer open at 390. HashRouter URLs.
// Usage: node shoot10.mjs <baseURL> <outDir>
// Expects a fresh API (admin seed admin / admin-dev-password).
import { chromium } from 'playwright-core'
import { mkdirSync } from 'node:fs'

const base = process.argv[2] || 'http://localhost:18081'
const out = process.argv[3] || '../../docs/qa/redesign'
mkdirSync(out, { recursive: true })

const exe = process.env.CHROME_EXE || `${process.env.HOME}/workspace/tools/chrome-headless-shell-linux64/chrome-headless-shell`
const browser = await chromium.launch({ executablePath: exe, args: ['--no-sandbox'] })

async function shot(page, route, name, w, waitSel) {
  await page.goto(`${base}/#${route}`, { waitUntil: 'networkidle' })
  if (waitSel) await page.waitForSelector(waitSel, { timeout: 15000 }).catch(() => {})
  await page.waitForTimeout(350)
  await page.screenshot({ path: `${out}/${name}-${w}.png`, fullPage: true })
  console.log(`captured ${name} ${w}px`)
}

for (const w of [1440, 768, 390]) {
  // ---- public pages (signed out) ----
  let page = await browser.newPage({ viewport: { width: w, height: 900 } })
  await shot(page, '/login', 'login', w, 'form')
  await shot(page, '/status', 'status', w, '[data-testid="status-page"]')
  await shot(page, '/terms', 'terms', w, '[data-testid="legal-terms"]')
  await page.close()

  // ---- regular user, seeded with a workload + a ticket ----
  page = await browser.newPage({ viewport: { width: w, height: 900 } })
  await page.goto(`${base}/#/register`, { waitUntil: 'networkidle' })
  await page.fill('input[autocomplete="username"]', `qa10x${w}`)
  await page.fill('input[autocomplete="new-password"]', 'password-123').catch(async () => {
    await page.fill('input[autocomplete="current-password"]', 'password-123')
  })
  await page.click('button.btn-primary')
  await page.waitForSelector('.stat-grid', { timeout: 15000 })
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
  console.log(`seeded user qa10x${w}: workload ${ids.workload}, ticket ${ids.ticket}`)

  await shot(page, '/', 'dashboard', w, '.stat-grid')
  await shot(page, '/workloads', 'workloads', w, '[data-testid="workloads-page"]')
  await shot(page, '/workloads/new', 'workload-create', w, 'form')
  await shot(page, `/workloads/${ids.workload}`, 'workload-detail', w, '.detail-grid')
  await shot(page, '/wallet', 'wallet', w, '[data-testid="funds-topup"]')
  await shot(page, '/membership', 'membership', w, '[data-testid="membership-current"]')
  await shot(page, '/store', 'store', w, '.store-grid')
  await shot(page, '/claims', 'claims', w, '[data-testid="claim-daily"]')
  await shot(page, '/standing', 'standing', w, '.page-head')
  await shot(page, '/activity', 'activity', w, '.page-head')
  await shot(page, '/tickets', 'tickets', w, '[data-testid="tickets-page"]')
  await shot(page, '/tickets/new', 'ticket-create', w, 'form')
  await shot(page, `/tickets/${ids.ticket}`, 'ticket-detail', w, '[data-testid="ticket-thread"]')
  await shot(page, '/no-such-page', 'notfound', w, '.empty')

  if (w === 390) {
    await page.goto(`${base}/#/`, { waitUntil: 'networkidle' })
    await page.waitForSelector('.stat-grid', { timeout: 15000 })
    await page.click('button[aria-label="Open menu"]')
    await page.waitForSelector('[role="dialog"][aria-label="Navigation menu"]', { timeout: 15000 })
    await page.waitForSelector('.offcanvas [data-testid="pool-meters"]', { state: 'visible', timeout: 15000 })
    await page.waitForTimeout(500)
    await page.screenshot({ path: `${out}/drawer-open-390.png` })
    console.log('captured drawer-open 390px')
    await page.keyboard.press('Escape')
    await page.waitForSelector('[role="dialog"][aria-label="Navigation menu"]', { state: 'detached', timeout: 15000 })
    console.log('drawer Escape-close verified')
  }
  await page.close()

  // ---- admin ----
  page = await browser.newPage({ viewport: { width: w, height: 900 } })
  await page.goto(`${base}/#/login`, { waitUntil: 'networkidle' })
  await page.fill('input[autocomplete="username"]', 'admin')
  await page.fill('input[autocomplete="current-password"]', 'admin-dev-password')
  await page.click('button.btn-primary')
  await page.waitForSelector('.stat-grid', { timeout: 15000 })
  await shot(page, '/admin', 'admin', w, '[data-testid="admin-page"]')
  await shot(page, '/admin/audit', 'admin-audit', w, '[data-testid="admin-audit-page"]')
  await shot(page, '/admin/nodes', 'admin-nodes', w, '.page-head')
  await shot(page, '/admin/settings', 'admin-settings', w, '[data-testid="admin-settings-page"]')
  await shot(page, '/admin/providers', 'admin-providers', w, '[data-testid="admin-providers-page"]')
  await shot(page, '/admin/roles', 'admin-roles', w, '[data-testid="admin-roles-page"]')
  await page.close()
}

await browser.close()
console.log('REDESIGN_SHOTS_DONE')
