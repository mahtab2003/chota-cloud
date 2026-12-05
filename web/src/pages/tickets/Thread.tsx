import { useCallback, useEffect, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { api, type TicketInfo, type TicketMessage } from '../../api'
import { useApp } from '../../app/AppContext'
import { useToast } from '../../app/Toasts'
import { LoadingState, fmtDateTime } from '../../app/ui'
import { TicketStatusBadge, categoryLabel } from './shared'

/** One ticket thread: messages, reply box, status actions. Shared
 * by the user ticket detail page and the admin queue detail.
 * Status rules mirror the API: owners may close/reopen; staff may
 * set any status. Replying/status changes are real API updates —
 * this is the ticket system's modify surface. */
export default function TicketThread({
  ticketId,
  isAdmin,
  onChanged,
}: {
  ticketId: string
  isAdmin: boolean
  onChanged?: () => void
}) {
  const { refresh } = useApp()
  const { toast } = useToast()
  const navigate = useNavigate()
  const [ticket, setTicket] = useState<TicketInfo | null>(null)
  const [messages, setMessages] = useState<TicketMessage[]>([])
  const [draft, setDraft] = useState('')
  const [busy, setBusy] = useState(false)
  const [confirmDelete, setConfirmDelete] = useState(false)

  const load = useCallback(() => {
    api
      .ticket(ticketId)
      .then((r) => {
        setTicket(r.ticket)
        setMessages(r.messages)
      })
      .catch(() => {})
  }, [ticketId])
  useEffect(load, [load])

  if (!ticket) return <LoadingState label="Loading ticket…" />

  const act = async (fn: () => Promise<unknown>, ok: string) => {
    setBusy(true)
    try {
      await fn()
      toast(ok)
      load()
      onChanged?.()
      await refresh()
    } catch (ex) {
      toast(ex instanceof Error ? ex.message : 'failed', 'error')
    } finally {
      setBusy(false)
    }
  }

  return (
    <div data-testid="ticket-thread">
      <div style={{ display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' }}>
        <TicketStatusBadge status={ticket.status} />
        <span className="badge">{categoryLabel(ticket.category)}</span>
        <span className="badge">priority: {ticket.priority ?? 'normal'}</span>
        <span className="sub">
          {ticket.owner_username && <>by {ticket.owner_username} · </>}
          opened {fmtDateTime(ticket.created_at)}
          {ticket.standing_entry_id ? <> · appeals standing entry #{ticket.standing_entry_id}</> : null}
        </span>
      </div>
      {isAdmin && (
        <div className="row-actions" style={{ marginTop: 10 }} data-testid="ticket-staff-tools">
          <label className="sub" style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
            Priority
            <select
              className="select"
              style={{ width: 'auto', minHeight: 32, padding: '3px 26px 3px 9px' }}
              value={ticket.priority ?? 'normal'}
              disabled={busy}
              aria-label="Ticket priority"
              onChange={(e) => act(() => api.ticketPriority(ticketId, e.target.value), `Priority set to ${e.target.value}.`)}
            >
              {['low', 'normal', 'high', 'urgent'].map((p) => (
                <option key={p} value={p}>
                  {p}
                </option>
              ))}
            </select>
          </label>
          {confirmDelete ? (
            <>
              <button
                type="button"
                className="btn btn-sm btn-danger"
                disabled={busy}
                onClick={async () => {
                  setBusy(true)
                  try {
                    await api.adminDeleteTicket(ticketId)
                    toast('Ticket deleted.', 'info')
                    onChanged?.()
                    await refresh()
                    navigate('/tickets')
                  } catch (ex) {
                    toast(ex instanceof Error ? ex.message : 'delete failed', 'error')
                    setConfirmDelete(false)
                  } finally {
                    setBusy(false)
                  }
                }}
              >
                Confirm delete ticket
              </button>
              <button type="button" className="btn btn-sm" disabled={busy} onClick={() => setConfirmDelete(false)}>
                Cancel
              </button>
            </>
          ) : (
            <button type="button" className="btn btn-sm btn-danger" disabled={busy} onClick={() => setConfirmDelete(true)}>
              Delete ticket
            </button>
          )}
        </div>
      )}
      <div style={{ marginTop: 14 }}>
        {messages.map((m) => (
          <div key={m.id} className={`msg ${m.author_role === 'admin' ? 'msg-staff' : ''}`}>
            <div className="msg-head">
              <b>{m.author_role === 'admin' ? 'Support' : (m.author_username ?? 'You')}</b>
              <span className="sub">{fmtDateTime(m.created_at)}</span>
            </div>
            <p style={{ whiteSpace: 'pre-wrap', margin: 0 }}>{m.body}</p>
          </div>
        ))}
      </div>
      {ticket.status !== 'closed' ? (
        <form
          onSubmit={(e) => {
            e.preventDefault()
            if (!draft.trim()) return
            act(async () => {
              await api.replyTicket(ticketId, draft)
              setDraft('')
            }, 'Reply sent.')
          }}
        >
          <label className="field">
            <span className="field-label">Reply</span>
            <textarea className="input" rows={3} value={draft} onChange={(e) => setDraft(e.target.value)} required />
          </label>
          <div className="row-actions">
            <button className="btn btn-primary btn-sm" type="submit" disabled={busy}>
              Send reply
            </button>
            {isAdmin && ticket.status !== 'resolved' && (
              <button
                className="btn btn-sm"
                type="button"
                disabled={busy}
                onClick={() => act(() => api.ticketStatus(ticketId, 'resolved'), 'Ticket resolved.')}
              >
                Resolve
              </button>
            )}
            <button
              className="btn btn-sm"
              type="button"
              disabled={busy}
              onClick={() => act(() => api.ticketStatus(ticketId, 'closed'), 'Ticket closed.')}
            >
              Close ticket
            </button>
          </div>
        </form>
      ) : (
        <div className="row-actions">
          <span className="sub">This ticket is closed.</span>
          <button
            className="btn btn-sm"
            type="button"
            disabled={busy}
            onClick={() => act(() => api.ticketStatus(ticketId, 'open'), 'Ticket reopened.')}
          >
            Reopen
          </button>
        </div>
      )}
    </div>
  )
}
