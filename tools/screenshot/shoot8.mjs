// Phase 8 screenshot gate: support tickets (list + thread), the
// admin console (overview + audit viewer), the public status page
// and the Terms page at 1440 / 768 / 390 px against the real stack.
// Usage: node shoot8.mjs <baseURL> <outDir>
// Expects a fresh API (seeded dev admin admin/admin-dev-password).
// Per width it registers a QA user through the real UI, seeds a
// ticket + staff reply through the real API, then captures the new
// screens. Status and Terms are captured through the PUBLIC
// (logged-out) path, exactly as a visitor would reach them.
import { chromium } from 'playwright-core'
import { mkdirSync } from 'node:fs'

const base = process.argv[2] || 'http://localhost:18084'
const out = process.argv[3] || '../../docs/qa'
mkdirSync(out, { recursive: true })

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
  const user = `qa8x${w}`
  await page.fill('input[autocomplete="username"]', user)
  await page.fill('input[autocomplete="current-password"]', 'password-123')
  await page.click('button.btn-primary')
  await page.waitForSelector('.stat-grid', { timeout: 15000 })
  const token = await page.evaluate(() => localStorage.getItem('scp_token'))

  // Seed a ticket + a staff reply through the real API.
  const tk = await api('/api/tickets', {
    method: 'POST', token,
    body: { subject: 'Container stuck in creating', category: 'technical', body: 'My container has been in "creating" for an hour. Please take a look.' },
  })
  const adminLogin = await api('/api/auth/login', { method: 'POST', body: { username: 'admin', password: 'admin-dev-password' } })
  await api(`/api/tickets/${tk.id}/reply`, {
    method: 'POST', token: adminLogin.token,
    body: { body: 'Thanks for reporting — we restarted the node agent and your container is provisioning again.' },
  })

  await page.reload({ waitUntil: 'networkidle' })
  await page.waitForSelector('.stat-grid', { timeout: 15000 })

  const nav = (label) => (w <= 639 ? `.bottom-nav button:has-text("${label}")` : `.nav-item:has-text("${label}")`)

  // Tickets list (with the unread badge on the staff reply).
  await page.click(nav('Tickets'))
  await page.waitForSelector('[data-testid="tickets-page"]', { timeout: 15000 })
  await page.waitForSelector('text=Container stuck in creating', { timeout: 15000 })
  await page.waitForTimeout(400)
  await page.screenshot({ path: `${out}/tickets-p8-${w}.png`, fullPage: true })
  console.log(`captured tickets-p8 ${w}px`)

  // Ticket thread.
  await page.locator('button.btn-sm:text-is("Open")').first().click()
  await page.waitForSelector('[data-testid="ticket-thread"]', { timeout: 15000 })
  await page.waitForSelector('text=we restarted the node agent', { timeout: 15000 })
  await page.waitForTimeout(400)
  await page.screenshot({ path: `${out}/ticket-thread-p8-${w}.png`, fullPage: true })
  console.log(`captured ticket-thread-p8 ${w}px`)

  // Admin console: log out, log in as admin, open Admin, then Audit.
  await page.click('button:has-text("Log out")')
  await page.waitForSelector('.auth-card', { timeout: 15000 })
  await page.click('button:has-text("I already have an account")')
  await page.fill('input[autocomplete="username"]', 'admin')
  await page.fill('input[autocomplete="current-password"]', 'admin-dev-password')
  await page.click('button.btn-primary')
  // The SPA keeps the last-visited page across logout/login, so the
  // dashboard's .stat-grid is NOT what appears — wait for the Admin
  // nav entry (only rendered for the admin role) instead.
  await page.waitForSelector(w <= 639 ? '.bottom-nav button:has-text("Admin")' : '.nav-item:has-text("Admin")', { timeout: 15000 })
  await page.click(nav('Admin'))
  await page.waitForSelector('[data-testid="admin-page"]', { timeout: 15000 })
  await page.waitForSelector(`text=${user}`, { timeout: 15000 })
  await page.waitForTimeout(400)
  await page.screenshot({ path: `${out}/admin-p8-${w}.png`, fullPage: true })
  console.log(`captured admin-p8 ${w}px`)

  await page.click('button[role="tab"]:has-text("Audit log")')
  await page.waitForSelector('text=ticket.created', { timeout: 15000 })
  await page.waitForTimeout(400)
  await page.screenshot({ path: `${out}/admin-audit-p8-${w}.png`, fullPage: true })
  console.log(`captured admin-audit-p8 ${w}px`)

  // Public pages (logged out): status, then terms.
  await page.click('button:has-text("Log out")')
  await page.waitForSelector('.auth-card', { timeout: 15000 })
  await page.click('button:has-text("Service status")')
  await page.waitForSelector('[data-testid="status-page"]', { timeout: 15000 })
  await page.waitForTimeout(400)
  await page.screenshot({ path: `${out}/status-p8-${w}.png`, fullPage: true })
  console.log(`captured status-p8 ${w}px`)

  await page.click('button:has-text("Back to sign in")')
  await page.waitForSelector('.auth-card', { timeout: 15000 })
  await page.click('button:has-text("Terms")')
  await page.waitForSelector('[data-testid="legal-terms"]', { timeout: 15000 })
  await page.waitForTimeout(400)
  await page.screenshot({ path: `${out}/terms-p8-${w}.png`, fullPage: true })
  console.log(`captured terms-p8 ${w}px`)

  await page.close()
}
await browser.close()
console.log('PHASE8_SHOTS_DONE')
