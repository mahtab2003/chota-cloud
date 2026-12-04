// Phase 7 screenshot gate: Wallet Funds top-up + payment history,
// paid workload cards, and the paid snapshots section at
// 1440 / 768 / 390 px against the real stack.
// Usage: node shoot7.mjs <baseURL> <outDir>
// Expects a fresh API. Per width it registers a QA user through the
// real UI, then seeds money state through the REAL flows: a EUR 10
// top-up completed via the provider's signed webhook (HMAC computed
// here with the DEV secret — the provider is the FAKE one), a paid
// dedicated container (EUR 2/month), a free container, and a paid
// snapshot on it. Expected Funds afterwards: 1000 - 200 - 50 = 750.
import { chromium } from 'playwright-core'
import { createHmac } from 'node:crypto'
import { mkdirSync } from 'node:fs'

const base = process.argv[2] || 'http://localhost:18083'
const out = process.argv[3] || '../../docs/qa'
mkdirSync(out, { recursive: true })

const SECRET = 'dev-claim-secret-change-me' // dev-claim-secret (FakePaymentProvider default)
const sign = (ref, payload) => createHmac('sha256', SECRET).update(ref + '|').update(payload).digest('hex')

async function api(path, { method = 'GET', token, body } = {}) {
  const res = await fetch(base + path, {
    method,
    headers: { 'Content-Type': 'application/json', ...(token ? { Authorization: `Bearer ${token}` } : {}) },
    body: body !== undefined ? JSON.stringify(body) : undefined,
  })
  const data = await res.json().catch(() => ({}))
  if (!res.ok) throw new Error(`${method} ${path} -> ${res.status}: ${JSON.stringify(data)}`)
  return data
}

const exe = process.env.CHROME_EXE || `${process.env.HOME}/workspace/tools/chrome-headless-shell-linux64/chrome-headless-shell`
const browser = await chromium.launch({ executablePath: exe, args: ['--no-sandbox'] })

for (const w of [1440, 768, 390]) {
  const page = await browser.newPage({ viewport: { width: w, height: 900 } })
  await page.goto(base, { waitUntil: 'networkidle' })
  const user = `qa7x${w}`
  await page.fill('input[autocomplete="username"]', user)
  await page.fill('input[autocomplete="current-password"]', 'password-123')
  await page.click('button.btn-primary')
  await page.waitForSelector('.stat-grid', { timeout: 15000 })
  const token = await page.evaluate(() => localStorage.getItem('scp_token'))

  // Real top-up flow: checkout -> signed provider webhook -> Funds.
  const top = await api('/api/wallet/topup', { method: 'POST', token, body: { amount_cents: 1000 } })
  const ref = top.payment.provider_ref
  const payload = JSON.stringify({ payment_id: `pay_qa7_${w}`, status: 'paid' })
  await api('/api/providers/fake-pay/webhook', { method: 'POST', body: { ref, payload, signature: sign(ref, payload) } })

  // A paid dedicated container (EUR 2/month) + a free container with
  // a paid snapshot (EUR 0.50/month).
  await api('/api/workloads', {
    method: 'POST', token,
    body: { name: 'qa7-dedicated', kind: 'container', cpu_percent: 100, ram_mb: 1024, disk_mb: 10240, paid: true },
  })
  const free = await api('/api/workloads', {
    method: 'POST', token,
    body: { name: 'qa7-free-ct', kind: 'container', cpu_percent: 50, ram_mb: 512, disk_mb: 5120 },
  })
  await api(`/api/workloads/${free.id}/snapshots`, {
    method: 'POST', token,
    body: { name: 'before-upgrade', idempotency_key: `qa7-snap-${w}` },
  })

  await page.reload({ waitUntil: 'networkidle' })
  await page.waitForSelector('.stat-grid', { timeout: 15000 })

  const nav = (label) => (w <= 639 ? `.bottom-nav button:has-text("${label}")` : `.nav-item:has-text("${label}")`)

  await page.click(nav('Wallet'))
  await page.waitForSelector('[data-testid="funds-topup"]', { timeout: 15000 })
  await page.waitForSelector('[data-testid="payments-list"]', { timeout: 15000 })
  await page.waitForSelector('.stat .v:text-is("€7.50")', { timeout: 15000 })
  await page.waitForTimeout(400)
  await page.screenshot({ path: `${out}/wallet-p7-${w}.png`, fullPage: true })
  console.log(`captured wallet-p7 ${w}px`)

  await page.click(nav('Workloads'))
  await page.waitForSelector('[data-testid="paid-badge"]', { timeout: 15000 })
  await page.waitForSelector('[data-testid="snapshots-section"]', { timeout: 15000 })
  await page.waitForSelector('text=before-upgrade', { timeout: 15000 })
  await page.waitForTimeout(400)
  await page.screenshot({ path: `${out}/workloads-p7-${w}.png`, fullPage: true })
  console.log(`captured workloads-p7 ${w}px`)

  await page.close()
}
await browser.close()
console.log('PHASE7_SHOTS_DONE')
