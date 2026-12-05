import { useCallback, useEffect, useState } from 'react'
import { KeyRound } from 'lucide-react'
import { api, type RoleInfo } from '../../api'
import { useToast } from '../../app/Toasts'
import { EmptyState, LoadingState, PageHeader } from '../../app/ui'

/** Roles & permissions (hardening): full CRUD over the role
 * entries (GET/POST/PUT/DELETE /api/admin/roles). The capability
 * catalogue comes from the same response; editing a role is a
 * description field plus the capability matrix (one checkbox per
 * capability). Builtin roles and roles in use cannot be deleted —
 * the API's guard error is surfaced, not hidden. Membership tiers
 * (free/plus/premium) are plan entries, not roles; they live in
 * Platform settings. */
export default function AdminRolesPage() {
  const { toast } = useToast()
  const [roles, setRoles] = useState<RoleInfo[] | null>(null)
  const [capabilities, setCapabilities] = useState<string[]>([])
  const [editing, setEditing] = useState<string | null>(null) // role name, 'new', or null
  const [formName, setFormName] = useState('')
  const [formDesc, setFormDesc] = useState('')
  const [formCaps, setFormCaps] = useState<string[]>([])
  const [formError, setFormError] = useState('')
  const [confirmDelete, setConfirmDelete] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  const load = useCallback(() => {
    api
      .adminRoles()
      .then((r) => {
        setRoles(r.roles)
        setCapabilities(r.capabilities)
      })
      .catch(() => setRoles([]))
  }, [])
  useEffect(load, [load])

  if (!roles) return <LoadingState label="Loading roles…" />

  const openEditor = (role: RoleInfo | 'new') => {
    setFormError('')
    if (role === 'new') {
      setEditing('new')
      setFormName('')
      setFormDesc('')
      setFormCaps(['panel.use'])
    } else {
      setEditing(role.name)
      setFormName(role.name)
      setFormDesc(role.description)
      setFormCaps(role.caps)
    }
  }

  const toggleCap = (cap: string) =>
    setFormCaps((prev) => (prev.includes(cap) ? prev.filter((c) => c !== cap) : [...prev, cap]))

  const save = async (e: React.FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setFormError('')
    try {
      if (editing === 'new') {
        await api.createRole({ name: formName, description: formDesc, caps: formCaps })
        toast(`Role ${formName} created.`)
      } else if (editing) {
        await api.updateRole(editing, { description: formDesc, caps: formCaps })
        toast(`Role ${editing} saved.`)
      }
      setEditing(null)
      load()
    } catch (ex) {
      setFormError(ex instanceof Error ? ex.message : 'save failed')
    } finally {
      setBusy(false)
    }
  }

  const del = async (role: RoleInfo) => {
    setBusy(true)
    try {
      await api.deleteRole(role.name)
      toast(`Role ${role.name} deleted.`, 'info')
      setConfirmDelete(null)
      load()
    } catch (ex) {
      toast(ex instanceof Error ? ex.message : 'delete failed', 'error')
      setConfirmDelete(null)
    } finally {
      setBusy(false)
    }
  }

  return (
    <div data-testid="admin-roles-page">
      <PageHeader
        title="Roles & permissions"
        sub="Everything in the platform is role-based. Roles are entries: create them, edit their description and capabilities, and every change is audit-logged. An account's role decides what the API lets it do."
        actions={
          <button type="button" className="btn btn-primary" onClick={() => openEditor('new')}>
            New role
          </button>
        }
      />

      <div className="card">
        <div className="card-head">
          <div className="ch-main">
            <h3>Roles</h3>
            <p className="sub">{roles.length} role(s). Builtin roles cannot be deleted; neither can a role that accounts still use.</p>
          </div>
        </div>
        {roles.length === 0 ? (
          <EmptyState icon={KeyRound} title="No roles" text="The roles API returned no roles." />
        ) : (
          <div className="table-wrap table-plain">
            <table className="table">
              <thead>
                <tr>
                  <th>Role</th>
                  <th>Description</th>
                  <th>Capabilities</th>
                  <th>Actions</th>
                </tr>
              </thead>
              <tbody>
                {roles.map((r) => (
                  <tr key={r.name}>
                    <td data-label="Role" className="cell-main">
                      <b>{r.name}</b>
                      {r.builtin && (
                        <>
                          {' '}
                          <span className="badge">builtin</span>
                        </>
                      )}
                    </td>
                    <td data-label="Description">{r.description}</td>
                    <td data-label="Capabilities">{r.caps.length} of {capabilities.length}</td>
                    <td data-label="Actions">
                      <div className="row-actions">
                        <button type="button" className="btn btn-sm" disabled={busy} onClick={() => openEditor(r)}>
                          Edit
                        </button>
                        {confirmDelete === r.name ? (
                          <>
                            <button type="button" className="btn btn-sm btn-danger" disabled={busy} onClick={() => del(r)}>
                              Confirm delete
                            </button>
                            <button type="button" className="btn btn-sm" disabled={busy} onClick={() => setConfirmDelete(null)}>
                              Cancel
                            </button>
                          </>
                        ) : (
                          <button type="button" className="btn btn-sm btn-danger" disabled={busy} onClick={() => setConfirmDelete(r.name)}>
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

      {editing && (
        <div className="card">
          <div className="card-head">
            <div className="ch-main">
              <h3>{editing === 'new' ? 'New role' : `Edit role — ${editing}`}</h3>
              <p className="sub">Tick the capabilities this role grants. Changes take effect on the API immediately and are audit-logged.</p>
            </div>
          </div>
          <form onSubmit={save}>
            <div className="form-grid">
              <label className="field">
                <span className="field-label">Role name</span>
                <input className="input" value={formName} disabled={editing !== 'new'} onChange={(e) => setFormName(e.target.value)} required />
              </label>
              <label className="field">
                <span className="field-label">Description</span>
                <input className="input" value={formDesc} onChange={(e) => setFormDesc(e.target.value)} />
              </label>
            </div>
            <div className="table-wrap table-plain" style={{ marginTop: 14 }}>
              <table className="table">
                <thead>
                  <tr>
                    <th>Capability</th>
                    <th>Granted</th>
                  </tr>
                </thead>
                <tbody>
                  {capabilities.map((cap) => (
                    <tr key={cap}>
                      <td data-label="Capability" className="cell-main mono">{cap}</td>
                      <td data-label="Granted">
                        <input
                          type="checkbox"
                          className="check"
                          checked={formCaps.includes(cap)}
                          onChange={() => toggleCap(cap)}
                          aria-label={`${cap} for ${editing === 'new' ? formName || 'new role' : editing}`}
                        />
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            {formError && (
              <p className="field-error" role="alert" style={{ marginTop: 10 }}>{formError}</p>
            )}
            <div className="row-actions" style={{ marginTop: 12 }}>
              <button className="btn btn-primary" type="submit" disabled={busy}>
                {editing === 'new' ? 'Create role' : 'Save role'}
              </button>
              <button className="btn" type="button" disabled={busy} onClick={() => setEditing(null)}>
                Cancel
              </button>
            </div>
          </form>
        </div>
      )}

      <div className="card">
        <div className="card-head">
          <div className="ch-main">
            <h3>Permissions matrix</h3>
            <p className="sub">Read across: which capabilities each role holds today. Edit a role above to change its row.</p>
          </div>
        </div>
        <div className="table-wrap table-plain">
          <table className="table">
            <thead>
              <tr>
                <th>Capability</th>
                {roles.map((r) => (
                  <th key={r.name}>{r.name}</th>
                ))}
              </tr>
            </thead>
            <tbody>
              {capabilities.map((cap) => (
                <tr key={cap}>
                  <td data-label="Capability" className="cell-main mono">{cap}</td>
                  {roles.map((r) => (
                    <td key={r.name} data-label={r.name}>
                      <input
                        type="checkbox"
                        className="check"
                        checked={r.caps.includes(cap)}
                        disabled
                        aria-label={`${cap} — ${r.name}`}
                      />
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  )
}
