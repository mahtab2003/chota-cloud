// Screenshot gate: dashboard at 1440 / 768 / 390 px against the real stack.
// Usage: node shoot.mjs <baseURL> <outDir>
// Expects a fresh API: registers a QA user through the real UI, creates a
// workload via the API, then captures the dashboard + workloads pages.
import { chromium } from 'playwright-core'
import { mkdirSync } from 'node:fs'

const base = process.argv[2] || 'http://localhost:18081'
const out = process.argv[3] || '../../docs/qa'
mkdirSync(out, { recursive: true })

const browser = await chromium.launch()
const widths = [1440, 768, 390]
for (const w of widths) {
  const page = await browser.newPage({ viewport: { width: w, height: 900 } })
  await page.goto(base, { waitUntil: 'networkidle' })
  // Register through the real UI (fresh DB per run).
  await page.fill('input[autocomplete="username"]', 'qauser')
  await page.fill('input[autocomplete="current-password"]', 'password-123')
  await page.click('button.btn-primary')
  await page.waitForSelector('[data-testid="pool-meters"]', { timeout: 15000 })
  await page.screenshot({ path: `${out}/dashboard-${w}.png`, fullPage: true })
  // Workloads page.
  const navLabel = w <= 639 ? '.bottom-nav button:has-text("Workloads")' : '.nav-item:has-text("Workloads")'
  await page.click(navLabel)
  await page.waitForTimeout(600)
  await page.screenshot({ path: `${out}/workloads-${w}.png`, fullPage: true })
  await page.close()
  console.log(`captured ${w}px`)
}
await browser.close()
console.log('SCREENSHOTS_DONE')
