// Design2 gate, remainder: the 390px admin routes + FAB/drawer/
// overlap checks that shoot11.mjs crashed before reaching (its
// workloads-page selector predates the testid added in this pass).
// Usage: node shoot11-rest.mjs <baseURL> <outDir>
import { chromium } from 'playwright-core'
import { mkdirSync } from 'node:fs'

const base = process.argv[2] || 'http://localhost:18081'
const out = process.argv[3] || '../../docs/qa/design2'
mkdirSync(out, { recursive: true })

const exe = process.env.CHROME_EXE || `${process.env.HOME}/workspace/tools/chrome-headless-shell-linux64/chrome-headless-shell`
const browser = await chromium.launch({ executablePath: exe, args: ['--no-sandbox'] })
let failures = 0

async function shot(page, route, name, w, waitSel) {
  await page.goto(`${base}${route}`, { waitUntil: 'networkidle' })
  if (waitSel) await page.waitForSelector(waitSel, { timeout: 15000 }).catch(() => {})
  await page.waitForTimeout(350)
  await page.screenshot({ path: `${out}/${name}-${w}.png`, fullPage: true })
  console.log(`captured ${name} ${w}px`)
}

// user session for FAB + drawer checks
let page = await browser.newPage({ viewport: { width: 390, height: 900 } })
await page.goto(`${base}/register`, { waitUntil: 'networkidle' })
await page.fill('input[autocomplete="username"]', 'qa11rest')
await page.fill('input[autocomplete="new-password"]', 'password-123').catch(async () => {
  await page.fill('input[autocomplete="current-password"]', 'password-123')
})
await page.click('button.btn-primary')
await page.waitForSelector('.stat-grid', { timeout: 15000 })
await page.evaluate(async () => {
  const token = localStorage.getItem('scp_token')
  const headers = { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` }
  await fetch('/api/workloads', {
    method: 'POST', headers,
    body: JSON.stringify({ name: 'gate-box', kind: 'container', cpu_percent: 25, ram_mb: 256, disk_mb: 1024 }),
  })
})

await page.goto(`${base}/workloads`, { waitUntil: 'networkidle' })
await page.waitForSelector('[data-testid="workloads-page"]', { timeout: 15000 })
const fab = await page.evaluate(() => {
  const el = document.querySelector('.fab')
  if (!el) return { found: false }
  const r = el.getBoundingClientRect()
  const nav = document.querySelector('.bottom-nav')?.getBoundingClientRect()
  return { found: true, visible: r.width > 0 && r.bottom <= (nav ? nav.top + 1 : innerHeight), bottom: r.bottom, navTop: nav?.top }
})
console.log(`FAB check: ${JSON.stringify(fab)}`)
if (!fab.found || !fab.visible) { failures++; console.log('FAB CHECK FAILED') }
await page.screenshot({ path: `${out}/fab-390.png` })
console.log('captured fab 390px')

await page.goto(`${base}/`, { waitUntil: 'networkidle' })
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

await page.goto(`${base}/workloads`, { waitUntil: 'networkidle' })
await page.waitForSelector('[data-testid="workloads-page"]', { timeout: 15000 })
const overlap = await page.evaluate(() => {
  window.scrollTo(0, document.body.scrollHeight)
  const nav = document.querySelector('.bottom-nav')?.getBoundingClientRect()
  const content = document.querySelector('.content')?.getBoundingClientRect()
  return { navTop: nav?.top, contentBottom: content?.bottom, vh: innerHeight }
})
console.log(`bottom-nav overlap check: ${JSON.stringify(overlap)}`)
await page.close()

// admin at 390
page = await browser.newPage({ viewport: { width: 390, height: 900 } })
await page.goto(`${base}/login`, { waitUntil: 'networkidle' })
await page.fill('input[autocomplete="username"]', 'admin')
await page.fill('input[autocomplete="current-password"]', 'admin-dev-password')
await page.click('button.btn-primary')
await page.waitForSelector('.stat-grid', { timeout: 15000 })
await shot(page, '/admin', 'admin', 390, '[data-testid="admin-page"]')
await shot(page, '/admin/audit', 'admin-audit', 390, '[data-testid="admin-audit-page"]')
await shot(page, '/admin/nodes', 'admin-nodes', 390, '.page-head')
await shot(page, '/admin/settings', 'admin-settings', 390, '[data-testid="admin-settings-page"]')
await shot(page, '/admin/providers', 'admin-providers', 390, '[data-testid="admin-providers-page"]')
await shot(page, '/admin/roles', 'admin-roles', 390, '[data-testid="admin-roles-page"]')
await shot(page, '/admin/templates', 'admin-templates', 390, '.page-head')
await shot(page, '/admin/store-items', 'admin-store-items', 390, '.page-head')
await shot(page, '/admin/fraud', 'admin-fraud', 390, '.page-head')
await page.close()

await browser.close()
console.log(failures === 0 ? 'DESIGN2_REST_DONE' : `DESIGN2_REST_DONE_WITH_${failures}_FAILURES`)
