// Screenshot gate: dashboard at 1440 / 768 / 390 px against the real stack.
// Usage: node shoot.mjs <baseURL> <outDir>
// Expects a fresh API: registers a QA user through the real UI, creates a
// workload via the API, then captures the dashboard + workloads pages.
import { chromium } from 'playwright-core'
import { mkdirSync } from 'node:fs'

const base = process.argv[2] || 'http://localhost:18081'
const out = process.argv[3] || '../../docs/qa'
mkdirSync(out, { recursive: true })

const exe = process.env.CHROME_EXE || `${process.env.HOME}/workspace/tools/chrome-headless-shell-linux64/chrome-headless-shell`
const browser = await chromium.launch({ executablePath: exe, args: ['--no-sandbox'] })
const widths = [1440, 768, 390]
for (const w of widths) {
  const page = await browser.newPage({ viewport: { width: w, height: 900 } })
  await page.goto(base, { waitUntil: 'networkidle' })
  // Register through the real UI (fresh DB per run).
  await page.fill('input[autocomplete="username"]', `qa${w}x`)
  await page.fill('input[autocomplete="current-password"]', 'password-123')
  await page.click('button.btn-primary')
  // Dashboard content is visible at every width; the sidebar pool meters
  // are (correctly) hidden under 640px where the bottom nav replaces them.
  await page.waitForSelector('.stat-grid', { timeout: 15000 })
  if (w > 639) await page.waitForSelector('[data-testid="pool-meters"]', { state: 'visible', timeout: 15000 })
  await page.screenshot({ path: `${out}/dashboard-${w}.png`, fullPage: true })
  // Workloads page. Phase 3: switch the create form to Game/app so the
  // template picker is visible in the capture.
  const navLabel = w <= 639 ? '.bottom-nav button:has-text("Workloads")' : '.nav-item:has-text("Workloads")'
  await page.click(navLabel)
  await page.waitForSelector('.form-grid select', { timeout: 15000 })
  await page.locator('.form-grid select').first().selectOption('game')
  await page.waitForSelector('[data-testid="template-picker"]', { timeout: 15000 })
  await page.locator('[data-testid="template-picker"]').selectOption('minecraft-paper')
  await page.waitForTimeout(600)
  await page.screenshot({ path: `${out}/workloads-${w}.png`, fullPage: true })
  // Phase 4: switch the create form to VM (KVM) so the VM template
  // picker + cloud-init fields are visible in their own capture.
  await page.locator('.form-grid select').first().selectOption('vm')
  await page.waitForSelector('[data-testid="vm-template-picker"]', { timeout: 15000 })
  await page.locator('[data-testid="vm-template-picker"]').selectOption('debian-13')
  await page.waitForTimeout(600)
  await page.screenshot({ path: `${out}/workloads-vm-${w}.png`, fullPage: true })
  // Phase 5: create a game workload + one backup through the real API
  // (page context, QA user's own token), then capture the workloads
  // page with the backups section and the Wallet Runtime card.
  await page.evaluate(async () => {
    const token = localStorage.getItem('scp_token')
    const headers = { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` }
    const wl = await (
      await fetch('/api/workloads', {
        method: 'POST',
        headers,
        // driver 'mock' explicitly: the seeded agent node is only
        // heartbeated (no real agent process behind its endpoint),
        // so an auto-routed create would fail — the panel offers the
        // same explicit Mock choice.
        body: JSON.stringify({ name: 'qa-backup-game', kind: 'game', cpu_percent: 25, ram_mb: 256, disk_mb: 1024, driver: 'mock' }),
      })
    ).json()
    await fetch(`/api/workloads/${wl.id}/backups`, {
      method: 'POST',
      headers,
      body: JSON.stringify({ name: 'before-upgrade' }),
    })
  })
  await page.goto(base, { waitUntil: 'networkidle' })
  await page.waitForSelector('.stat-grid', { timeout: 15000 })
  await page.click(navLabel)
  await page.waitForSelector('[data-testid="backups-section"]', { timeout: 15000 })
  await page.waitForSelector('text=before-upgrade', { timeout: 15000 })
  await page.waitForTimeout(400)
  await page.screenshot({ path: `${out}/workloads-p5-${w}.png`, fullPage: true })
  const walletLabel = w <= 639 ? '.bottom-nav button:has-text("Wallet")' : '.nav-item:has-text("Wallet")'
  await page.click(walletLabel)
  await page.waitForSelector('[data-testid="runtime-card"]', { timeout: 15000 })
  await page.waitForTimeout(400)
  await page.screenshot({ path: `${out}/wallet-${w}.png`, fullPage: true })
  // Return to the workloads page: the admin re-login below lands
  // wherever the app left off, and its flow expects Workloads.
  await page.click(navLabel)
  await page.waitForSelector('.form-grid select', { timeout: 15000 })
  // Phase 2: admin Nodes page. Log out, log in as the seeded admin,
  // capture the fleet view (nodes are registered via the API beforehand).
  await page.click('button:has-text("Log out")')
  await page.waitForSelector('input[autocomplete="username"]', { timeout: 15000 })
  await page.click('button:has-text("I already have an account")')
  await page.fill('input[autocomplete="username"]', 'admin')
  await page.fill('input[autocomplete="current-password"]', 'admin-dev-password')
  await page.click('button.btn-primary')
  // NB: after re-login the app restores the previous page (Workloads),
  // so there is no dashboard .stat-grid to wait for — wait for the
  // admin-only Nodes nav entry instead.
  const nodesLabel = w <= 639 ? '.bottom-nav button:has-text("Nodes")' : '.nav-item:has-text("Nodes")'
  await page.waitForSelector(nodesLabel, { timeout: 15000 })
  await page.click(nodesLabel)
  await page.waitForSelector('[data-testid="node-card"]', { timeout: 15000 })
  await page.waitForTimeout(400)
  await page.screenshot({ path: `${out}/nodes-${w}.png`, fullPage: true })
  await page.close()
  console.log(`captured ${w}px`)
}
await browser.close()
console.log('SCREENSHOTS_DONE')
