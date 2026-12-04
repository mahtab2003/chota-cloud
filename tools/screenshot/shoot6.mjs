// Phase 6 screenshot gate: Membership / Resource Store / Claim
// Centre pages at 1440 / 768 / 390 px against the real stack.
// Usage: node shoot6.mjs <baseURL> <outDir>
// Expects a fresh API. Per width it registers a QA user through the
// real UI, then seeds economy state through the real API (admin
// grants, a Plus token purchase, a daily claim) so the captures show
// the pages in their "active" states, not empty shells.
import { chromium } from 'playwright-core'
import { mkdirSync } from 'node:fs'

const base = process.argv[2] || 'http://localhost:18082'
const out = process.argv[3] || '../../docs/qa'
mkdirSync(out, { recursive: true })

const exe = process.env.CHROME_EXE || `${process.env.HOME}/workspace/tools/chrome-headless-shell-linux64/chrome-headless-shell`
const browser = await chromium.launch({ executablePath: exe, args: ['--no-sandbox'] })

for (const w of [1440, 768, 390]) {
  const page = await browser.newPage({ viewport: { width: w, height: 900 } })
  await page.goto(base, { waitUntil: 'networkidle' })
  const user = `qa6x${w}`
  await page.fill('input[autocomplete="username"]', user)
  await page.fill('input[autocomplete="current-password"]', 'password-123')
  await page.click('button.btn-primary')
  await page.waitForSelector('.stat-grid', { timeout: 15000 })

  // Seed: admin grants, Plus purchase, daily claim — all real API.
  await page.evaluate(async (user) => {
    const token = localStorage.getItem('scp_token')
    const H = (t) => ({ 'Content-Type': 'application/json', Authorization: `Bearer ${t}` })
    const admin = await (await fetch('/api/auth/login', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ username: 'admin', password: 'admin-dev-password' }),
    })).json()
    for (const [currency, amount] of [['tokens', 100], ['credits', 500]]) {
      await fetch('/api/admin/ledger/grant', {
        method: 'POST', headers: H(admin.token),
        body: JSON.stringify({ username: user, currency, amount, reason: 'phase6 qa seed', idempotency_key: `qa6-${currency}-${user}` }),
      })
    }
    await fetch('/api/membership/buy', {
      method: 'POST', headers: H(token),
      body: JSON.stringify({ tier: 'plus', auto_renew: true, idempotency_key: `qa6-mem-${user}` }),
    })
    await fetch('/api/store/buy', {
      method: 'POST', headers: H(token),
      body: JSON.stringify({ item_id: 'ram-512', idempotency_key: `qa6-store-${user}` }),
    })
    await fetch('/api/claims/daily', { method: 'POST', headers: H(token) })
  }, user)
  await page.reload({ waitUntil: 'networkidle' })
  await page.waitForSelector('.stat-grid', { timeout: 15000 })

  const nav = (label) => (w <= 639 ? `.bottom-nav button:has-text("${label}")` : `.nav-item:has-text("${label}")`)

  await page.click(nav('Membership'))
  await page.waitForSelector('[data-testid="membership-current"]', { timeout: 15000 })
  await page.waitForSelector('text=Current plan — plus', { timeout: 15000 })
  await page.waitForTimeout(400)
  await page.screenshot({ path: `${out}/membership-${w}.png`, fullPage: true })
  console.log(`captured membership ${w}px`)

  await page.click(nav('Store'))
  await page.waitForSelector('[data-testid="store-cpu-50"]', { timeout: 15000 })
  await page.waitForSelector('text=Purchase history', { timeout: 15000 })
  await page.waitForTimeout(400)
  await page.screenshot({ path: `${out}/store-${w}.png`, fullPage: true })
  console.log(`captured store ${w}px`)

  await page.click(nav('Claim Centre'))
  await page.waitForSelector('[data-testid="claim-daily"]', { timeout: 15000 })
  await page.waitForSelector('text=Claimed for today', { timeout: 15000 })
  await page.waitForTimeout(400)
  await page.screenshot({ path: `${out}/claims-${w}.png`, fullPage: true })
  console.log(`captured claims ${w}px`)

  await page.close()
}
await browser.close()
console.log('PHASE6_SHOTS_DONE')
