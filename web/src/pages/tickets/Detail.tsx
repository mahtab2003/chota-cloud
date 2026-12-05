import { useEffect, useState } from 'react'
import { useParams } from 'react-router-dom'
import { api, type TicketInfo } from '../../api'
import { useApp } from '../../app/AppContext'
import { PageHeader } from '../../app/ui'
import TicketThread from './Thread'

/** Ticket detail (redesign): the thread on its own page. The
 * subject comes from a light header fetch; the thread component
 * loads the full record itself. */
export default function TicketDetailPage() {
  const { id } = useParams<{ id: string }>()
  const { account, refresh } = useApp()
  const [ticket, setTicket] = useState<TicketInfo | null>(null)
  useEffect(() => {
    if (id) api.ticket(id).then((r) => setTicket(r.ticket)).catch(() => {})
  }, [id])
  if (!id || !account) return null
  return (
    <>
      <PageHeader
        title={ticket?.subject ?? 'Ticket'}
        crumbs={[{ label: 'Tickets', to: '/tickets' }, { label: ticket?.subject ?? 'Ticket' }]}
      />
      <div className="card">
        <TicketThread ticketId={id} isAdmin={account.role === 'admin'} onChanged={() => refresh()} />
      </div>
    </>
  )
}
