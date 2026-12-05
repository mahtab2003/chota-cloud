import { useCallback, useEffect, useState } from 'react'
import { Plug } from 'lucide-react'
import { api, type LinkProviderInfo } from '../../api'
import { useToast } from '../../app/Toasts'
import { EmptyState, LoadingState, PageHeader } from '../../app/ui'

interface ProviderForm {
  id: string
  name: string
  type: string
  payout_tokens: number
  daily_cap: number
  enabled: boolean
  secret: string
  config: string
}

const EMPTY_FORM: ProviderForm = {
  id: '', name: '', type: 'fake', payout_tokens: 1, daily_cap: 0, enabled: true, secret: '', config: '',
}

function formOf(p: LinkProviderInfo): ProviderForm {
  return {
    id: p.id, name: p.name, type: p.type, payout_tokens: p.payout_tokens,
    daily_cap: p.daily_cap, enabled: p.enabled, secret: '', config: p.config ?? '',
  }
}

/** Providers (hardening): full CRUD over the sponsored-link
 * provider entries (GET/POST/PUT/DELETE /api/admin/providers).
 * The provider secret is write-only — the API never returns it —
 * so the edit form's secret field starts blank and blank means
 * "keep the existing secret". Delete is guarded server-side when
 * a provider has minted links; that error is surfaced here. */
export default function AdminProvidersPage() {
  const { toast } = useToast()
  const [providers, setProviders] = useState<LinkProviderInfo[] | null>(null)
  const [createForm, setCreateForm] = useState<ProviderForm>(EMPTY_FORM)
  const [createError, setCreateError] = useState('')
  const [editingId, setEditingId] = useState<string | null>(null)
  const [editForm, setEditForm] = useState<ProviderForm>(EMPTY_FORM)
  const [editError, setEditError] = useState('')
  const [confirmDeleteId, setConfirmDeleteId] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  const load = useCallback(() => {
    api.adminProviders().then((r) => setProviders(r.providers)).catch(() => setProviders([]))
  }, [])
  useEffect(load, [load])

  if (!providers) return <LoadingState label="Loading providers…" />

  const fields = (
    form: ProviderForm,
    set: (f: ProviderForm) => void,
    idDisabled: boolean,
    secretHint: string,
  ) => (
    <div className="form-grid">
      <label className="field">
        <span className="field-label">Provider id</span>
        <input className="input" value={form.id} disabled={idDisabled} onChange={(e) => set({ ...form, id: e.target.value })} required />
      </label>
      <label className="field">
        <span className="field-label">Name</span>
        <input className="input" value={form.name} onChange={(e) => set({ ...form, name: e.target.value })} required />
      </label>
      <label className="field">
        <span className="field-label">Type</span>
        <select className="select" value={form.type} onChange={(e) => set({ ...form, type: e.target.value })}>
          <option value="fake">fake</option>
          <option value="signed">signed</option>
        </select>
      </label>
      <label className="field">
        <span className="field-label">Payout (tokens)</span>
        <input className="input" type="number" min={0} value={form.payout_tokens} onChange={(e) => set({ ...form, payout_tokens: Number(e.target.value) })} />
      </label>
      <label className="field">
        <span className="field-label">Daily cap (0 = platform fallback)</span>
        <input className="input" type="number" min={0} value={form.daily_cap} onChange={(e) => set({ ...form, daily_cap: Number(e.target.value) })} />
      </label>
      <label className="field">
        <span className="field-label">Secret</span>
        <input
          className="input"
          type="password"
          value={form.secret}
          onChange={(e) => set({ ...form, secret: e.target.value })}
          placeholder={secretHint}
          autoComplete="new-password"
        />
        <span className="hint">{secretHint}</span>
      </label>
      <label className="field">
        <span className="field-label">Config note</span>
        <input className="input" value={form.config} onChange={(e) => set({ ...form, config: e.target.value })} />
      </label>
      <label className="field" style={{ flexDirection: 'row', alignItems: 'center', gap: 8 }}>
        <input
          type="checkbox"
          className="check switch"
          checked={form.enabled}
          onChange={(e) => set({ ...form, enabled: e.target.checked })}
          aria-label="Enabled"
        />
        <span className="field-label" style={{ margin: 0 }}>Enabled</span>
      </label>
    </div>
  )

  const create = async (e: React.FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setCreateError('')
    try {
      await api.createProvider(createForm)
      toast(`Provider ${createForm.id} created.`)
      setCreateForm(EMPTY_FORM)
      load()
    } catch (ex) {
      setCreateError(ex instanceof Error ? ex.message : 'create failed')
    } finally {
      setBusy(false)
    }
  }

  const saveEdit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!editingId) return
    setBusy(true)
    setEditError('')
    try {
      await api.updateProvider(editingId, editForm)
      toast(`Provider ${editingId} saved.`)
      setEditingId(null)
      load()
    } catch (ex) {
      setEditError(ex instanceof Error ? ex.message : 'save failed')
    } finally {
      setBusy(false)
    }
  }

  const toggleEnabled = async (p: LinkProviderInfo) => {
    setBusy(true)
    try {
      await api.updateProvider(p.id, { ...formOf(p), enabled: !p.enabled })
      toast(`${p.name} ${p.enabled ? 'disabled' : 'enabled'}.`)
      load()
    } catch (ex) {
      toast(ex instanceof Error ? ex.message : 'update failed', 'error')
    } finally {
      setBusy(false)
    }
  }

  const del = async (p: LinkProviderInfo) => {
    setBusy(true)
    try {
      await api.deleteProvider(p.id)
      toast(`Provider ${p.id} deleted.`, 'info')
      setConfirmDeleteId(null)
      load()
    } catch (ex) {
      toast(ex instanceof Error ? ex.message : 'delete failed', 'error')
      setConfirmDeleteId(null)
    } finally {
      setBusy(false)
    }
  }

  return (
    <div data-testid="admin-providers-page">
      <PageHeader
        title="Providers"
        sub="Sponsored-link providers the platform earns through — the only link network shape supported. No surveys, ever. Secrets are write-only: they are never read back, and leaving the secret field blank on edit keeps the stored one."
      />

      <div className="card">
        <div className="card-head">
          <div className="ch-main">
            <h3>Link providers</h3>
            <p className="sub">{providers.length} provider(s) registered.</p>
          </div>
        </div>
        {providers.length === 0 ? (
          <EmptyState icon={Plug} title="No providers" text="Create the first sponsored-link provider below." />
        ) : (
          <div className="table-wrap table-plain">
            <table className="table">
              <thead>
                <tr>
                  <th>Provider</th>
                  <th>Type</th>
                  <th>Payout</th>
                  <th>Daily cap</th>
                  <th>State</th>
                  <th>Actions</th>
                </tr>
              </thead>
              <tbody>
                {providers.map((p) => (
                  <tr key={p.id}>
                    <td data-label="Provider" className="cell-main">
                      <b>{p.name}</b> <span className="mono sub">{p.id}</span>
                      {p.config && (
                        <span className="sub" style={{ display: 'block' }}>{p.config}</span>
                      )}
                    </td>
                    <td data-label="Type">{p.type}</td>
                    <td data-label="Payout">{p.payout_tokens} token(s)</td>
                    <td data-label="Daily cap">{p.daily_cap > 0 ? p.daily_cap : 'platform fallback'}</td>
                    <td data-label="State">
                      <span className={`badge ${p.enabled ? 'running' : 'stopped'}`}>
                        <span className="dot" aria-hidden="true" />
                        {p.enabled ? 'enabled' : 'disabled'}
                      </span>
                    </td>
                    <td data-label="Actions">
                      <div className="row-actions">
                        <button
                          type="button"
                          className="btn btn-sm"
                          disabled={busy}
                          onClick={() => {
                            setEditingId(p.id)
                            setEditForm(formOf(p))
                            setEditError('')
                          }}
                        >
                          Edit
                        </button>
                        <button type="button" className="btn btn-sm" disabled={busy} onClick={() => toggleEnabled(p)}>
                          {p.enabled ? 'Disable' : 'Enable'}
                        </button>
                        {confirmDeleteId === p.id ? (
                          <>
                            <button type="button" className="btn btn-sm btn-danger" disabled={busy} onClick={() => del(p)}>
                              Confirm delete
                            </button>
                            <button type="button" className="btn btn-sm" disabled={busy} onClick={() => setConfirmDeleteId(null)}>
                              Cancel
                            </button>
                          </>
                        ) : (
                          <button type="button" className="btn btn-sm btn-danger" disabled={busy} onClick={() => setConfirmDeleteId(p.id)}>
                            Delete
                          </button>
                        )}
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>

      {editingId && (
        <div className="card">
          <div className="card-head">
            <div className="ch-main">
              <h3>Edit provider — {editingId}</h3>
              <p className="sub">The secret is never shown. Leave it blank to keep the existing secret.</p>
            </div>
          </div>
          <form onSubmit={saveEdit}>
            {fields(editForm, setEditForm, true, 'Leave blank to keep the existing secret')}
            {editError && (
              <p className="field-error" role="alert" style={{ marginTop: 10 }}>{editError}</p>
            )}
            <div className="row-actions" style={{ marginTop: 12 }}>
              <button className="btn btn-primary" type="submit" disabled={busy}>
                Save provider
              </button>
              <button className="btn" type="button" disabled={busy} onClick={() => setEditingId(null)}>
                Cancel
              </button>
            </div>
          </form>
        </div>
      )}

      <div className="card">
        <div className="card-head">
          <div className="ch-main">
            <h3>New provider</h3>
            <p className="sub">A disabled signed provider can be prepared here and enabled once its callback secret is set.</p>
          </div>
        </div>
        <form onSubmit={create}>
          {fields(createForm, setCreateForm, false, 'Stored write-only; never displayed again')}
          {createError && (
            <p className="field-error" role="alert" style={{ marginTop: 10 }}>{createError}</p>
          )}
          <div className="row-actions" style={{ marginTop: 12 }}>
            <button className="btn btn-primary" type="submit" disabled={busy}>
              Create provider
            </button>
          </div>
        </form>
      </div>
    </div>
  )
}
