import { StateBadge } from '../../app/ui'

export const TICKET_CATEGORIES: { id: string; label: string }[] = [
  { id: 'general', label: 'General' },
  { id: 'billing', label: 'Billing' },
  { id: 'technical', label: 'Technical' },
  { id: 'suspension_appeal', label: 'Suspension appeal' },
  { id: 'other', label: 'Other' },
]

export function categoryLabel(id: string): string {
  return TICKET_CATEGORIES.find((c) => c.id === id)?.label ?? id
}

export function TicketStatusBadge({ status }: { status: string }) {
  return <StateBadge state={status} label={status.replace(/_/g, ' ')} />
}
