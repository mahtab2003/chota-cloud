import { useEffect, useState } from 'react'
import { Link, useNavigate, useSearchParams } from 'react-router-dom'
import { ArrowLeft } from 'lucide-react'
import { api, type StandingEntry } from '../../api'
import { useApp } from '../../app/AppContext'
import { useToast } from '../../app/Toasts'
import { Field, PageHeader, fmtDate } from '../../app/ui'
import { TICKET_CATEGORIES } from './shared'

/** Create ticket (redesign): its own page. The Standing page's
 * appeal button lands here with ?category=suspension_appeal&
 * standing_entry_id=<id> preselected — the appeal is then filed
 * against that exact entry, as the API requires. */
export default function TicketCreatePage() {
  const [params] = useSearchParams()
  const navigate = useNavigate()
  const { toast } = useToast()
  const { refresh } = useApp()
  const [subject, setSubject] = useState('')
  const [category, setCategory] = useState(params.get('category') ?? 'general')
  const [body, setBody] = useState('')
  const [standingID, setStandingID] = useState<number>(Number(params.get('standing_entry_id') ?? 0))
  const [standing, setStanding] = useState<StandingEntry[]>([])
  const [errors, setErrors] = useState<Record<string, string>>({})
  const [submitErr, setSubmitErr] = useState('')
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    if (category === 'suspension_appeal') {
      api
        .standing()
        .then((r) => setStanding(r.standing.filter((e) => e.kind === 'suspension' || e.kind === 'offence')))
        .catch(() => {})
    }
  }, [category])

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    const errs: Record<string, string> = {}
    if (subject.trim().length < 3) errs.subject = 'Subject needs at least 3 characters.'
    if (!body.trim()) errs.body = 'Write the message — an empty ticket helps nobody.'
    if (category === 'suspension_appeal' && !standingID) errs.standing = 'Choose the standing entry you are appealing.'
    setErrors(errs)
    setSubmitErr('')
    if (Object.keys(errs).length > 0) return
    setBusy(true)
    try {
      const t = await api.createTicket({
        subject: subject.trim(),
        category,
        body,
        standing_entry_id: category === 'suspension_appeal' ? standingID : undefined,
      })
      toast('Ticket opened — support replies land here and in the unread badge.')
      await refresh()
      navigate(`/tickets/${t.id}`)
    } catch (ex) {
      setSubmitErr(ex instanceof Error ? ex.message : 'failed')
    } finally {
      setBusy(false)
    }
  }

  return (
    <>
      <PageHeader
        title="Open a support ticket"
        sub="One topic per ticket keeps threads answerable. Suspension appeals must link the standing entry they appeal — it is preselected when you arrive from the Standing page."
        crumbs={[{ label: 'Tickets', to: '/tickets' }, { label: 'New ticket' }]}
      />
      <form onSubmit={submit} noValidate>
        <div className="card">
          <Field label="Subject" error={errors.subject}>
            <input
              className="input"
              value={subject}
              onChange={(e) => setSubject(e.target.value)}
              required
              minLength={3}
              maxLength={140}
              placeholder="Short summary of the problem"
            />
          </Field>
          <Field label="Category">
            <select className="select" value={category} onChange={(e) => setCategory(e.target.value)}>
              {TICKET_CATEGORIES.map((c) => (
                <option key={c.id} value={c.id}>
                  {c.label}
                </option>
              ))}
            </select>
          </Field>
          {category === 'suspension_appeal' && (
            <Field
              label="Standing entry you are appealing"
              error={errors.standing}
              hint="Only suspension and offence entries can be appealed."
            >
              <select
                className="select"
                value={standingID}
                onChange={(e) => setStandingID(Number(e.target.value))}
                required
              >
                <option value={0}>Choose an entry from your Standing record…</option>
                {standing.map((e) => (
                  <option key={e.id} value={e.id}>
                    #{e.id} · {e.kind} · {e.reason} ({fmtDate(e.created_at)})
                  </option>
                ))}
              </select>
            </Field>
          )}
          <Field label="Message" error={errors.body}>
            <textarea
              className="input"
              rows={6}
              value={body}
              onChange={(e) => setBody(e.target.value)}
              required
              maxLength={5000}
              placeholder="What happened, what you expected, and anything you have already tried."
            />
          </Field>
          {submitErr && (
            <div className="error" role="alert">
              {submitErr}
            </div>
          )}
        </div>
        <div className="action-bar">
          <span className="ab-main">Replies show up on the ticket page — there are no email notifications.</span>
          <Link to="/tickets" className="btn">
            <ArrowLeft size={15} aria-hidden="true" /> Cancel
          </Link>
          <button type="submit" className="btn btn-primary" disabled={busy}>
            {busy ? 'Opening…' : 'Open ticket'}
          </button>
        </div>
      </form>
    </>
  )
}
