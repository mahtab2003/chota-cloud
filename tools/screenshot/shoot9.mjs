// Icon pass + mobile offcanvas gate: at 390px capture the
// dashboard with the drawer CLOSED (hamburger + bottom nav with
// lucide icons), then the offcanvas drawer OPEN (full sidebar:
// brand, nav, pool meters, wallet summary), then verify Escape
// closes it. At 1440/768 capture the dashboard so the sidebar's
// lucide icons can be read back at desktop/tablet widths.
// Usage: node shoot9.mjs <baseURL> <outDir>
// Expects a fresh API.
import { chromium } from 'playwright-core'
import { mkdirSync } from 'node:fs'

const base = process.argv[2] || 'http://localhost:18081'
const out = process.argv[3] || '../../docs/qa'
mkdirSync(out, { recursive: true })

const exe = process.env.CHROME_EXE || `${process.env.HOME}/workspace/tools/chrome-headless-shell-linux64/chrome-headless-shell`
const browser = await chromium.launch({ executablePath: exe, args: ['--no-sandbox'] })

for (const w of [1440, 768, 390]) {
  const page = await browser.newPage({ viewport: { width: w, height: 900 } })
  await page.goto(base, { waitUntil: 'networkidle' })
  await page.fill('input[autocomplete="username"]', `qa9x${w}`)
  await page.fill('input[autocomplete="current-password"]', 'password-123')
  await page.click('button.btn-primary')
  await page.waitForSelector('.stat-grid', { timeout: 15000 })
  await page.waitForTimeout(400)
  await page.screenshot({ path: `${out}/dashboard-p9-${w}.png`, fullPage: true })
  console.log(`captured dashboard-p9 ${w}px`)

  if (w === 390) {
    // Drawer closed state is the dashboard capture above (hamburger
    // in the topbar, bottom nav at the foot). Open the drawer.
    await page.click('button[aria-label="Open menu"]')
    await page.waitForSelector('[role="dialog"][aria-label="Menu"]', { timeout: 15000 })
    // The drawer's own copy of the pool meters must be visible.
    await page.waitForSelector('.offcanvas [data-testid="pool-meters"]', { state: 'visible', timeout: 15000 })
    await page.waitForTimeout(500) // let the slide-in animation settle
    await page.screenshot({ path: `${out}/offcanvas-open-390.png` })
    console.log('captured offcanvas-open 390px')
    // Escape closes it.
    await page.keyboard.press('Escape')
    await page.waitForSelector('[role="dialog"][aria-label="Menu"]', { state: 'detached', timeout: 15000 })
    // Backdrop tap closes it too.
    await page.click('button[aria-label="Open menu"]')
    await page.waitForSelector('[role="dialog"][aria-label="Menu"]', { timeout: 15000 })
    await page.click('[data-testid="drawer-backdrop"]', { position: { x: 350, y: 300 } })
    await page.waitForSelector('[role="dialog"][aria-label="Menu"]', { state: 'detached', timeout: 15000 })
    await page.waitForTimeout(300)
    await page.screenshot({ path: `${out}/offcanvas-closed-390.png` })
    console.log('captured offcanvas-closed 390px (Escape + backdrop close verified)')
  }
  await page.close()
}
await browser.close()
console.log('PHASE9_SHOTS_DONE')
