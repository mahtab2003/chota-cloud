import { cloneElement, isValidElement, useId, type ReactElement, type ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { AlertTriangle, ChevronRight, Inbox } from 'lucide-react'
import type { LucideIcon } from 'lucide-react'

/** Shared page scaffolding (redesign): headers, breadcrumbs, cards,
 * stat tiles, empty/error/loading states. Every page composes these
 * so the whole panel reads as one product. */

export function PageHeader({
  title,
  sub,
  actions,
  crumbs,
}: {
  title: string
  sub?: string
  actions?: ReactNode
  crumbs?: { label: string; to?: string }[]
}) {
  return (
    <div>
      {crumbs && crumbs.length > 0 && (
        <nav className="crumbs" aria-label="Breadcrumb">
          {crumbs.map((c, i) => (
            <span key={i} style={{ display: 'inline-flex', alignItems: 'center', gap: 7 }}>
              {i > 0 && (
                <span className="sep" aria-hidden="true">
                  <ChevronRight size={13} />
                </span>
              )}
              {c.to ? <Link to={c.to}>{c.label}</Link> : <span className="here">{c.label}</span>}
            </span>
          ))}
        </nav>
      )}
      <div className="page-head">
        <div className="ph-main">
          <h2>{title}</h2>
          {sub && <p className="ph-sub">{sub}</p>}
        </div>
        {actions && <div className="ph-actions">{actions}</div>}
      </div>
    </div>
  )
}

export function Stat({ icon: Icon, label, value, sub }: { icon: LucideIcon; label: string; value: ReactNode; sub?: ReactNode }) {
  return (
    <div className="stat">
      <div className="k">
        <Icon size={14} aria-hidden="true" /> {label}
      </div>
      <div className="v">{value}</div>
      {sub !== undefined && <div className="s">{sub}</div>}
    </div>
  )
}

/** State pill: coloured dot + label, colour from the state class. */
export function StateBadge({ state, label }: { state: string; label?: string }) {
  return (
    <span className={`badge ${state}`}>
      <span className="dot" aria-hidden="true" />
      {label ?? state.replace(/_/g, ' ')}
    </span>
  )
}

export function EmptyState({
  icon: Icon = Inbox,
  title,
  text,
  action,
}: {
  icon?: LucideIcon
  title: string
  text: string
  action?: ReactNode
}) {
  return (
    <div className="empty">
      <span className="empty-icon">
        <Icon size={24} aria-hidden="true" />
      </span>
      <h3>{title}</h3>
      <p>{text}</p>
      {action}
    </div>
  )
}

export function ErrorState({ message, onRetry }: { message: string; onRetry?: () => void }) {
  return (
    <div className="empty" role="alert">
      <span className="empty-icon" style={{ color: 'var(--danger-text)' }}>
        <AlertTriangle size={24} aria-hidden="true" />
      </span>
      <h3>Something went wrong</h3>
      <p>{message}</p>
      {onRetry && (
        <button type="button" className="btn" onClick={onRetry}>
          Try again
        </button>
      )}
    </div>
  )
}

export function LoadingState({ label = 'Loading…' }: { label?: string }) {
  return (
    <div className="state-box" role="status">
      <div className="spinner" aria-hidden="true" />
      {label}
    </div>
  )
}

export function SkeletonRows({ rows = 4 }: { rows?: number }) {
  return (
    <div aria-hidden="true">
      {Array.from({ length: rows }, (_, i) => (
        <div key={i} className="skeleton skel-row" />
      ))}
    </div>
  )
}

/** Form field with label, hint and inline validation error. The
 * control is cloned with a generated id so the label association
 * (and label text) stays exact. */
export function Field({
  label,
  hint,
  error,
  children,
}: {
  label: string
  hint?: string
  error?: string
  children: ReactNode
}) {
  const id = useId()
  const control = isValidElement(children)
    ? cloneElement(children as ReactElement<{ id?: string; 'aria-invalid'?: boolean }>, {
        id,
        'aria-invalid': error ? true : undefined,
      })
    : children
  return (
    <div className="field">
      <label className="field-label" htmlFor={id}>
        {label}
      </label>
      {control}
      {error ? (
        <span className="field-error" role="alert">
          {error}
        </span>
      ) : hint ? (
        <span className="hint">{hint}</span>
      ) : null}
    </div>
  )
}

export function eur(cents: number): string {
  return `€${(cents / 100).toFixed(2)}`
}

export function fmtDate(s?: string): string {
  return s ? new Date(s).toLocaleDateString() : ''
}
export function fmtDateTime(s?: string): string {
  return s ? new Date(s).toLocaleString() : ''
}
