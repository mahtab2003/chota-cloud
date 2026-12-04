// Phase 5 states capture: queued / parked / runtime-held workload
// cards. The gate procedure (see PHASE5-REPORT.md) seeds a dedicated
// DB through the real API, then adjusts three rows' lifecycle state
// directly in SQLite (visual seeding only — the transitions
// themselves are covered by fake-clock Go tests), restarts the
// server, and this script captures the Workloads page as the seeded
// user at 1440 / 768 / 390 px.
// Usage: node shoot5-states.mjs <baseURL> <outDir>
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
  await page.click('button:has-text("I already have an account")')
  await page.fill('input[autocomplete="username"]', 'qa5states')
  await page.fill('input[autocomplete="current-password"]', 'password-123')
  await page.click('button.btn-primary')
  await page.waitForSelector('.stat-grid', { timeout: 15000 })
  const navLabel = w <= 639 ? '.bottom-nav button:has-text("Workloads")' : '.nav-item:has-text("Workloads")'
  await page.click(navLabel)
  await page.waitForSelector('[data-testid="queue-line"]', { timeout: 15000 })
  await page.waitForSelector('text=parked by the idle policy', { timeout: 15000 })
  await page.waitForSelector('text=Held — Runtime is empty', { timeout: 15000 })
  await page.waitForTimeout(400)
  await page.screenshot({ path: `${out}/workloads-states-${w}.png`, fullPage: true })
  await page.close()
  console.log(`captured states ${w}px`)
}
await browser.close()
console.log('STATES_DONE')
