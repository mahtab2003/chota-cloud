import { useCallback, useEffect, useState } from 'react'
import { api, type ConfigEntryInfo } from '../../api'
import { useToast } from '../../app/Toasts'
import { EmptyState, LoadingState, PageHeader, fmtDateTime } from '../../app/ui'
import { SlidersHorizontal } from 'lucide-react'

/** Platform settings (hardening): the entry-list editor over the
 * real configuration API (GET/PUT /api/admin/config). Entries are
 * grouped by key prefix; each row edits inline and saves through
 * the API — validation errors come back from the server and are
 * shown on the row. Source (default vs admin-set) and the last
 * update are shown per entry. */
const GROUP_ORDER = [
  'pool', 'tier', 'rewards', 'membership', 'store', 'funds', 'paid', 'snapshot',
  'runtime', 'limbo', 'backups', 'claims', 'fraud', 'offence', 'suspension',
  'invite', 'boost', 'conversion',
]

function groupOf(key: string): string {
  return key.split('.')[0] || 'other'
}

function ConfigRow({ entry, onSaved }: { entry: ConfigEntryInfo; onSaved: (e: ConfigEntryInfo) => void }) {
  const { toast } = useToast()
  const [draft, setDraft] = useState(entry.value)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  useEffect(() => setDraft(entry.value), [entry.value])
  const dirty = draft !== entry.value

  const save = async () => {
    setBusy(true)
    setError('')
    try {
      const saved = await api.setConfig(entry.key, draft)
      onSaved(saved)
      toast(`${entry.key} saved.`)
    } catch (ex) {
      setError(ex instanceof Error ? ex.message : 'save failed')
    } finally {
      setBusy(false)
    }
  }

  return (
    <tr>
      <td data-label="Entry" className="cell-main">
        <b className="mono">{entry.key}</b>
        <span className="sub" style={{ display: 'block' }}>
          {entry.description}
        </span>
        <span className="sub" style={{ display: 'block' }}>
          kind {entry.kind} · default {entry.default}
          {entry.kind === 'int' && entry.min !== undefined && entry.max !== undefined
            ? ` · range ${entry.min}–${entry.max}`
            : ''}
        </span>
      </td>
      <td data-label="Value">
        <input
          className="input"
          style={{ minWidth: 130 }}
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          aria-label={`Value for ${entry.key}`}
        />
        {error && (
          <span className="field-error" role="alert" style={{ display: 'block', marginTop: 4 }}>
            {error}
          </span>
        )}
      </td>
      <td data-label="Source" className="sub">
        source: {entry.source}
        {entry.updated_by && (
          <>
            <br />
            by {entry.updated_by}
            {entry.updated_at ? ` · ${fmtDateTime(entry.updated_at)}` : ''}
          </>
        )}
      </td>
      <td data-label="Save">
        <button type="button" className="btn btn-sm btn-primary" disabled={busy || !dirty} onClick={save}>
          Save
        </button>
      </td>
    </tr>
  )
}

export default function AdminSettingsPage() {
  const [entries, setEntries] = useState<ConfigEntryInfo[] | null>(null)
  const [err, setErr] = useState('')
  const load = useCallback(() => {
    api
      .adminConfig()
      .then((r) => setEntries(r.config))
      .catch((ex) => setErr(ex instanceof Error ? ex.message : 'failed to load configuration'))
  }, [])
  useEffect(load, [load])

  if (!entries) {
    if (err) return <p className="sub" role="alert">{err}</p>
    return <LoadingState label="Loading settings…" />
  }

  const groups = new Map<string, ConfigEntryInfo[]>()
  for (const e of entries) {
    const g = groupOf(e.key)
    groups.set(g, [...(groups.get(g) ?? []), e])
  }
  const orderedGroups = [
    ...GROUP_ORDER.filter((g) => groups.has(g)),
    ...[...groups.keys()].filter((g) => !GROUP_ORDER.includes(g)).sort(),
  ]

  return (
    <div data-testid="admin-settings-page">
      <PageHeader
        title="Platform settings"
        sub="Every platform figure is a configuration entry, edited here and enforced by the API. Changes are written as entry updates and recorded in the audit log with before/after values."
      />
      {entries.length === 0 ? (
        <EmptyState icon={SlidersHorizontal} title="No configuration entries" text="The configuration API returned no entries." />
      ) : (
        orderedGroups.map((g) => (
          <div className="card" key={g}>
            <div className="card-head">
              <div className="ch-main">
                <h3 style={{ textTransform: 'capitalize' }}>{g}</h3>
                <p className="sub">{groups.get(g)!.length} entr{groups.get(g)!.length === 1 ? 'y' : 'ies'} in the {g} group.</p>
              </div>
            </div>
            <div className="table-wrap table-plain">
              <table className="table">
                <thead>
                  <tr>
                    <th>Entry</th>
                    <th>Value</th>
                    <th>Source</th>
                    <th aria-label="Save" />
                  </tr>
                </thead>
                <tbody>
                  {groups.get(g)!.map((e) => (
                    <ConfigRow
                      key={e.key}
                      entry={e}
                      onSaved={(saved) => setEntries((prev) => (prev ?? []).map((x) => (x.key === saved.key ? saved : x)))}
                    />
                  ))}
                </tbody>
              </table>
            </div>
          </div>
        ))
      )}
    </div>
  )
}
