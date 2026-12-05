import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import type { Account, TicketInfo } from './api'
import { AppContext } from './app/AppContext'
import { ToastProvider } from './app/Toasts'
import AdminAuditPage from './pages/admin/Audit'
import AdminConsolePage from './pages/admin/Console'
import LegalPage from './pages/Legal'
import StandingPage from './pages/Standing'
import StatusPage from './pages/Status'
import TicketCreatePage from './pages/tickets/Create'
import TicketDetailPage from './pages/tickets/Detail'
import TicketThread from './pages/tickets/Thread'
import TicketsListPage from './pages/tickets/List'
import { baseApp, renderPage } from './test-utils'

// Phase 8 panel tests, ported to the redesign: tickets are three
// routes (list / new / :id), the appeal flow navigates from Standing
// to the preselected create page, the audit viewer is its own page
// (/admin/audit), and grant confirmations arrive as toasts.

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

function json(body: unknown) {
  return { ok: true, status: 200, json: async () => body } as Response
}

const USER: Account = { id: 'u1', username: 'ticketuser', role: 'user', discord_linked: false, created_at: '2026-12-04T00:00:00Z' }

const TICKET: TicketInfo = {
  id: 't1', owner_username: 'ticketuser', subject: 'Container will not start', category: 'technical',
  status: 'awaiting_user', message_count: 2, unread_count: 1,
  created_at: '2026-12-04T00:00:00Z', updated_at: '2026-12-04T01:00:00Z',
}

describe('Tickets routes (Phase 8)', () => {
  it('lists tickets with unread badges, creates one, and lands on its thread', async () => {
    const calls: { url: string; method?: string; body?: string }[] = []
    let created = false
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      calls.push({ url, method: init?.method, body: init?.body as string })
      if (url === '/api/tickets' && init?.method === 'POST') {
        created = true
        return json({ ...TICKET, id: 't2', subject: 'New problem', status: 'open', unread_count: 0, message_count: 1 })
      }
      if (url.startsWith('/api/tickets?')) return json({ tickets: created ? [TICKET, { ...TICKET, id: 't2', subject: 'New problem', status: 'open', unread_count: 0, message_count: 1 }] : [TICKET], unread_total: 1, total: created ? 2 : 1, page: 1, page_size: 10 })
      if (url === '/api/tickets/t2') return json({ ticket: { ...TICKET, id: 't2', subject: 'New problem', status: 'open' }, messages: [{ id: 9, author_role: 'user', author_username: 'ticketuser', body: 'It broke again', created_at: '2026-12-04T02:00:00Z' }] })
      return { ok: false, status: 404, json: async () => ({}) } as Response
    }))

    render(
      <AppContext.Provider value={baseApp({ account: USER })}>
        <ToastProvider>
          <MemoryRouter initialEntries={['/tickets']}>
            <Routes>
              <Route path="/tickets" element={<TicketsListPage />} />
              <Route path="/tickets/new" element={<TicketCreatePage />} />
              <Route path="/tickets/:id" element={<TicketDetailPage />} />
            </Routes>
          </MemoryRouter>
        </ToastProvider>
      </AppContext.Provider>,
    )
    const page = await screen.findByTestId('tickets-page')
    expect(page.textContent).toContain('Container will not start')
    expect(page.textContent).toContain('1 new')

    fireEvent.click(screen.getByRole('link', { name: 'New ticket' }))
    fireEvent.change(await screen.findByLabelText(/Subject/), { target: { value: 'New problem' } })
    fireEvent.change(screen.getByLabelText(/Message/), { target: { value: 'It broke again' } })
    fireEvent.click(screen.getByRole('button', { name: 'Open ticket' }))

    await waitFor(() => {
      const post = calls.find((c) => c.url === '/api/tickets' && c.method === 'POST')
      expect(post).toBeTruthy()
      expect(JSON.parse(post!.body!).subject).toBe('New problem')
    })
    // Creating navigates to the new ticket's thread page.
    expect(await screen.findByTestId('ticket-thread')).toBeTruthy()
    expect(screen.getByText('It broke again')).toBeTruthy()
  })
})

describe('TicketThread (Phase 8)', () => {
  function stubThread() {
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      if (url === '/api/tickets/t1') {
        return json({
          ticket: TICKET,
          messages: [
            { id: 1, author_role: 'user', author_username: 'ticketuser', body: 'It stays in creating.', created_at: '2026-12-04T00:00:00Z' },
            { id: 2, author_role: 'admin', author_username: 'admin', body: 'We are looking into it.', created_at: '2026-12-04T01:00:00Z' },
          ],
        })
      }
      if (url === '/api/tickets/t1/reply' && init?.method === 'POST') return json({ ticket: TICKET, message: { id: 3, author_role: 'user', body: 'ok', created_at: '2026-12-04T02:00:00Z' } })
      if (url === '/api/tickets/t1/status' && init?.method === 'POST') return json({ ...TICKET, status: 'resolved' })
      return { ok: false, status: 404, json: async () => ({}) } as Response
    }))
  }

  it('renders the thread; users get no Resolve button', async () => {
    stubThread()
    renderPage(<TicketThread ticketId="t1" isAdmin={false} />, { app: { account: USER } })
    const thread = await screen.findByTestId('ticket-thread')
    expect(thread.textContent).toContain('It stays in creating.')
    expect(thread.textContent).toContain('We are looking into it.')
    expect(thread.textContent).toContain('Support')
    expect(screen.queryByRole('button', { name: 'Resolve' })).toBeNull()
    expect(screen.getByRole('button', { name: 'Close ticket' })).toBeTruthy()
  })

  it('staff see Resolve and can resolve', async () => {
    stubThread()
    renderPage(<TicketThread ticketId="t1" isAdmin />, { app: { account: { ...USER, role: 'admin' } } })
    await screen.findByTestId('ticket-thread')
    fireEvent.click(screen.getByRole('button', { name: 'Resolve' }))
    await waitFor(() => expect(screen.getByTestId('ticket-thread')).toBeTruthy())
  })
})

describe('StandingPage appeal (Phase 8)', () => {
  it('navigates to the preselected appeal form and files the linked ticket', async () => {
    const calls: { url: string; method?: string; body?: string }[] = []
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      calls.push({ url, method: init?.method, body: init?.body as string })
      if (url === '/api/standing') {
        return json({
          standing: [{ id: 7, kind: 'suspension', reason: 'level 1: limit probing', created_at: '2026-12-04T00:00:00Z' }],
          active_suspension: null,
        })
      }
      if (url === '/api/tickets' && init?.method === 'POST') return json({ ...TICKET, id: 't9', category: 'suspension_appeal', standing_entry_id: 7 })
      if (url === '/api/tickets/t9') return json({ ticket: { ...TICKET, id: 't9', category: 'suspension_appeal' }, messages: [] })
      return { ok: false, status: 404, json: async () => ({}) } as Response
    }))
    render(
      <AppContext.Provider value={baseApp({ account: USER })}>
        <ToastProvider>
          <MemoryRouter initialEntries={['/standing']}>
            <Routes>
              <Route path="/standing" element={<StandingPage />} />
              <Route path="/tickets/new" element={<TicketCreatePage />} />
              <Route path="/tickets/:id" element={<TicketDetailPage />} />
            </Routes>
          </MemoryRouter>
        </ToastProvider>
      </AppContext.Provider>,
    )
    fireEvent.click(await screen.findByRole('link', { name: 'Appeal this entry' }))
    // The create page arrives preselected: appeal category + the entry.
    const category = (await screen.findByLabelText(/Category/)) as HTMLSelectElement
    expect(category.value).toBe('suspension_appeal')
    const entry = screen.getByLabelText(/Standing entry/) as HTMLSelectElement
    expect(entry.value).toBe('7')
    fireEvent.change(screen.getByLabelText(/Subject/), { target: { value: 'Please review' } })
    fireEvent.change(screen.getByLabelText(/Message/), { target: { value: 'I was testing limits by accident.' } })
    fireEvent.click(screen.getByRole('button', { name: 'Open ticket' }))
    await waitFor(() => {
      const post = calls.find((c) => c.url === '/api/tickets' && c.method === 'POST')
      expect(post).toBeTruthy()
      const body = JSON.parse(post!.body!)
      expect(body.category).toBe('suspension_appeal')
      expect(body.standing_entry_id).toBe(7)
    })
  })
})

describe('AdminConsolePage (Phase 8)', () => {
  const STATS = {
    accounts: 3, admins: 1, suspended_accounts: 1, open_tickets: 2,
    workloads_by_kind: { game: 1, container: 2, vm: 0 }, workloads_by_state: { running: 2, stopped: 1 },
    nodes_total: 2, nodes_online: 1, ledger_totals: { credits: 10, tokens: 42, funds: 750 }, ledger_entries: 9,
  }
  const ROW = {
    id: 'u1', username: 'ticketuser', role: 'user', tier: 'plus', discord_linked: true,
    pool: { total_cpu_percent: 150, total_ram_mb: 1536, total_disk_mb: 15360, used_cpu_percent: 50, used_ram_mb: 512, used_disk_mb: 2048, free_cpu_percent: 100, free_ram_mb: 1024, free_disk_mb: 13312, discord_bonus_ram_mb: 0 },
    balances: { credits: 3, tokens: 42, funds: 750 }, suspended: true, suspension_level: 1,
    workloads: 2, open_tickets: 1, created_at: '2026-12-04T00:00:00Z',
  }

  function stubAdmin(calls: { url: string; body?: string }[]) {
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      calls.push({ url, body: init?.body as string })
      if (url.startsWith('/api/admin/overview')) return json({ stats: STATS, accounts: [ROW], total: 1, page: 1, page_size: 10 })
      if (url === '/api/admin/ledger/grant' && init?.method === 'POST') return json({ entry: { id: 5, currency: 'tokens', amount: 500, reason: 'helping hand', created_at: '2026-12-04T00:00:00Z' }, idempotent_replay: false })
      if (url.startsWith('/api/admin/audit')) return json({ audit: [{ id: 3, account_id: 'u1', username: 'ticketuser', actor_id: 'a1', action: 'ticket.created', detail: 'general: hi', created_at: '2026-12-04T00:00:00Z' }] })
      if (url === '/api/admin/accounts/u1/lift' && init?.method === 'POST') return json(USER)
      return { ok: false, status: 404, json: async () => ({}) } as Response
    }))
  }

  it('renders stats and account rows with pool + balances', async () => {
    stubAdmin([])
    renderPage(<AdminConsolePage />)
    const page = await screen.findByTestId('admin-page')
    expect(page.textContent).toContain('ticketuser')
    expect(page.textContent).toContain('50/150% CPU')
    expect(page.textContent).toContain('suspended L1')
    expect(page.textContent).toContain('Restore')
  })

  it('posts a grant from the Grants tab', async () => {
    const calls: { url: string; body?: string }[] = []
    stubAdmin(calls)
    renderPage(<AdminConsolePage />)
    await screen.findByTestId('admin-page')
    fireEvent.click(screen.getByRole('tab', { name: 'Grants' }))
    fireEvent.change(screen.getByLabelText(/Username/), { target: { value: 'ticketuser' } })
    fireEvent.change(screen.getByLabelText(/Reason/), { target: { value: 'helping hand' } })
    fireEvent.click(screen.getByRole('button', { name: 'Post grant' }))
    await waitFor(() => {
      const post = calls.find((c) => c.url === '/api/admin/ledger/grant')
      expect(post).toBeTruthy()
      const body = JSON.parse(post!.body!)
      expect(body.username).toBe('ticketuser')
      expect(body.currency).toBe('tokens')
      expect(body.amount).toBe(500)
    })
    expect(await screen.findByText(/Granted 500 tokens to ticketuser/)).toBeTruthy()
  })
})

describe('AdminAuditPage (Phase 8)', () => {
  it('loads the audit viewer with joined usernames', async () => {
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.startsWith('/api/admin/audit')) {
        return json({ audit: [{ id: 3, account_id: 'u1', username: 'ticketuser', actor_id: 'a1', action: 'ticket.created', detail: 'general: hi', created_at: '2026-12-04T00:00:00Z' }] })
      }
      return { ok: false, status: 404, json: async () => ({}) } as Response
    }))
    renderPage(<AdminAuditPage />)
    expect(await screen.findByText('ticket.created')).toBeTruthy()
    expect(screen.getAllByText('ticketuser').length).toBeGreaterThan(0)
  })
})

describe('StatusPage + LegalPage (Phase 8)', () => {
  it('renders aggregate status', async () => {
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url === '/api/status') {
        return json({ status: 'ok', time: '2026-12-04T00:00:00Z', nodes_total: 2, nodes_online: 1, nodes_by_driver: { proxmox: 1, agent: 1 }, workloads_total: 4, workloads_running: 3, workloads_by_state: { running: 3, stopped: 1 } })
      }
      return { ok: false, status: 404, json: async () => ({}) } as Response
    }))
    renderPage(<StatusPage />)
    const page = await screen.findByTestId('status-page')
    expect(page.textContent).toContain('Operational')
    expect(page.textContent).toContain('1/2')
    expect(page.textContent).toContain('aggregate service health only')
  })

  it('terms state the implemented figures and carry the template note', () => {
    renderPage(<LegalPage doc="terms" />)
    const page = screen.getByTestId('legal-terms')
    expect(page.textContent).toContain('Template text')
    expect(page.textContent).toContain('1 core CPU (100%), 1 GB RAM and 10 GB disk')
    expect(page.textContent).toContain('500-Token server boost')
    expect(page.textContent).toContain('There are no surveys on this platform')
  })
})
