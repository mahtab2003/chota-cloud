import { useCallback, useEffect, useState } from 'react'
import { LayoutTemplate } from 'lucide-react'
import { api, type OSTemplateInfo, type TemplateInfo, type VMTemplateInfo } from '../../api'
import { useToast } from '../../app/Toasts'
import { EmptyState, LoadingState, PageHeader } from '../../app/ui'

/** Templates (hardening): full CRUD over both template catalogues
 * (game/app templates and VM templates) via /api/admin/templates
 * and /api/admin/vm-templates. Disabled templates stay listed
 * here but leave the public catalogue. Deletes are guarded
 * server-side when a template is in use; the error is surfaced. */

const EMPTY_GAME: TemplateInfo = {
  id: '', name: '', description: '', image: '', container_ports: [], env: {},
  min_cpu_percent: 25, min_ram_mb: 512, min_disk_mb: 1024,
  default_cpu_percent: 50, default_ram_mb: 1024, default_disk_mb: 5120, enabled: true,
}
const EMPTY_VM: VMTemplateInfo = {
  id: '', name: '', description: '', os_type: 'linux', template_vmid: 9000, disk_mb: 10240,
  min_cpu_percent: 25, min_ram_mb: 512, min_disk_mb: 10240,
  default_cpu_percent: 50, default_ram_mb: 1024, default_disk_mb: 10240, enabled: true,
}
const EMPTY_OS: OSTemplateInfo = {
  id: '', name: '', description: '', family: 'debian', lxc_template: '', docker_image: '',
  min_cpu_percent: 25, min_ram_mb: 512, min_disk_mb: 2048,
  default_cpu_percent: 50, default_ram_mb: 512, default_disk_mb: 4096, enabled: true,
}

function NumField({ label, value, onChange }: { label: string; value: number; onChange: (n: number) => void }) {
  return (
    <label className="field">
      <span className="field-label">{label}</span>
      <input className="input" type="number" value={value} onChange={(e) => onChange(Number(e.target.value))} />
    </label>
  )
}

export default function AdminTemplatesPage() {
  const { toast } = useToast()
  const [tab, setTab] = useState<'game' | 'vm' | 'os'>('game')
  const [games, setGames] = useState<TemplateInfo[] | null>(null)
  const [vms, setVms] = useState<VMTemplateInfo[] | null>(null)
  const [oses, setOses] = useState<OSTemplateInfo[] | null>(null)
  const [gameForm, setGameForm] = useState<TemplateInfo | null>(null)
  const [gamePorts, setGamePorts] = useState('')
  const [gameEnv, setGameEnv] = useState('{}')
  const [vmForm, setVmForm] = useState<VMTemplateInfo | null>(null)
  const [osForm, setOsForm] = useState<OSTemplateInfo | null>(null)
  const [formError, setFormError] = useState('')
  const [confirmDelete, setConfirmDelete] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  const load = useCallback(() => {
    api.adminTemplates().then((r) => setGames(r.templates)).catch(() => setGames([]))
    api.adminVMTemplates().then((r) => setVms(r.vm_templates)).catch(() => setVms([]))
    api.adminOSTemplates().then((r) => setOses(r.os_templates)).catch(() => setOses([]))
  }, [])
  useEffect(load, [load])

  if (!games || !vms || !oses) return <LoadingState label="Loading templates…" />

  const openGame = (t: TemplateInfo | 'new') => {
    setFormError('')
    const f = t === 'new' ? EMPTY_GAME : t
    setGameForm({ ...f, enabled: f.enabled ?? true })
    setGamePorts((f.container_ports ?? []).join(', '))
    setGameEnv(JSON.stringify(f.env ?? {}, null, 2))
    setVmForm(null)
    setOsForm(null)
  }
  const openVm = (t: VMTemplateInfo | 'new') => {
    setFormError('')
    const f = t === 'new' ? EMPTY_VM : t
    setVmForm({ ...f, enabled: f.enabled ?? true })
    setGameForm(null)
    setOsForm(null)
  }
  const openOs = (t: OSTemplateInfo | 'new') => {
    setFormError('')
    const f = t === 'new' ? EMPTY_OS : t
    setOsForm({ ...f, enabled: f.enabled ?? true })
    setGameForm(null)
    setVmForm(null)
  }

  const saveGame = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!gameForm) return
    let env: Record<string, string>
    try {
      env = JSON.parse(gameEnv || '{}')
    } catch {
      setFormError('Env must be a JSON object, e.g. {"KEY": "value"}.')
      return
    }
    const body: TemplateInfo = {
      ...gameForm,
      container_ports: gamePorts.split(',').map((s) => Number(s.trim())).filter((n) => Number.isFinite(n) && n > 0),
      env,
    }
    setBusy(true)
    setFormError('')
    try {
      const exists = games.some((g) => g.id === body.id)
      if (exists) await api.updateTemplate(body.id, body)
      else await api.createTemplate(body)
      toast(`Game template ${body.id} saved.`)
      setGameForm(null)
      load()
    } catch (ex) {
      setFormError(ex instanceof Error ? ex.message : 'save failed')
    } finally {
      setBusy(false)
    }
  }

  const saveVm = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!vmForm) return
    setBusy(true)
    setFormError('')
    try {
      const exists = vms.some((v) => v.id === vmForm.id)
      if (exists) await api.updateVMTemplate(vmForm.id, vmForm)
      else await api.createVMTemplate(vmForm)
      toast(`VM template ${vmForm.id} saved.`)
      setVmForm(null)
      load()
    } catch (ex) {
      setFormError(ex instanceof Error ? ex.message : 'save failed')
    } finally {
      setBusy(false)
    }
  }

  const saveOs = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!osForm) return
    setBusy(true)
    setFormError('')
    try {
      const exists = oses.some((v) => v.id === osForm.id)
      if (exists) await api.updateOSTemplate(osForm.id, osForm)
      else await api.createOSTemplate(osForm)
      toast(`OS template ${osForm.id} saved.`)
      setOsForm(null)
      load()
    } catch (ex) {
      setFormError(ex instanceof Error ? ex.message : 'save failed')
    } finally {
      setBusy(false)
    }
  }

  const del = async (kind: 'game' | 'vm' | 'os', id: string) => {
    setBusy(true)
    try {
      if (kind === 'game') await api.deleteTemplate(id)
      else if (kind === 'os') await api.deleteOSTemplate(id)
      else await api.deleteVMTemplate(id)
      toast(`Template ${id} deleted.`, 'info')
      setConfirmDelete(null)
      load()
    } catch (ex) {
      toast(ex instanceof Error ? ex.message : 'delete failed', 'error')
      setConfirmDelete(null)
    } finally {
      setBusy(false)
    }
  }

  const deleteCell = (kind: 'game' | 'vm' | 'os', id: string) =>
    confirmDelete === `${kind}:${id}` ? (
      <>
        <button type="button" className="btn btn-sm btn-danger" disabled={busy} onClick={() => del(kind, id)}>
          Confirm delete
        </button>
        <button type="button" className="btn btn-sm" disabled={busy} onClick={() => setConfirmDelete(null)}>
          Cancel
        </button>
      </>
    ) : (
      <button type="button" className="btn btn-sm btn-danger" disabled={busy} onClick={() => setConfirmDelete(`${kind}:${id}`)}>
        Delete
      </button>
    )

  return (
    <div data-testid="admin-templates-page">
      <PageHeader
        title="Templates"
        sub="The workload catalogues: game/app templates (image, ports, env, size bounds), VM templates (Proxmox template VMID, OS, size bounds) and sandbox OS templates (LXC vztmpl + Docker image refs, size bounds). Disabled entries stay here but leave the create-page pickers."
      />
      <div className="tabs" role="tablist" aria-label="Template kinds">
        {(
          [
            ['game', 'Game / app templates'],
            ['vm', 'VM templates'],
            ['os', 'Sandbox OS templates'],
          ] as const
        ).map(([t, label]) => (
          <button key={t} role="tab" aria-selected={tab === t} type="button" className="btn btn-sm" onClick={() => setTab(t)}>
            {label}
          </button>
        ))}
        <span className="spacer" />
        <button
          type="button"
          className="btn btn-sm btn-primary"
          onClick={() => (tab === 'game' ? openGame('new') : tab === 'os' ? openOs('new') : openVm('new'))}
        >
          New {tab === 'game' ? 'game' : tab === 'os' ? 'OS' : 'VM'} template
        </button>
      </div>

      {tab === 'game' && (
        <div className="card">
          {games.length === 0 ? (
            <EmptyState icon={LayoutTemplate} title="No game templates" text="Create the first game/app template." />
          ) : (
            <div className="table-wrap table-plain">
              <table className="table">
                <thead>
                  <tr>
                    <th>Template</th>
                    <th>Image</th>
                    <th>Defaults</th>
                    <th>State</th>
                    <th>Actions</th>
                  </tr>
                </thead>
                <tbody>
                  {games.map((t) => (
                    <tr key={t.id}>
                      <td data-label="Template" className="cell-main">
                        <b>{t.name}</b> <span className="mono sub">{t.id}</span>
                        <span className="sub" style={{ display: 'block' }}>{t.description}</span>
                      </td>
                      <td data-label="Image" className="mono">{t.image}</td>
                      <td data-label="Defaults">
                        {t.default_cpu_percent}% CPU · {t.default_ram_mb} MB · {t.default_disk_mb} MB
                      </td>
                      <td data-label="State">{t.enabled === false ? 'disabled' : 'enabled'}</td>
                      <td data-label="Actions">
                        <div className="row-actions">
                          <button type="button" className="btn btn-sm" disabled={busy} onClick={() => openGame(t)}>
                            Edit
                          </button>
                          {deleteCell('game', t.id)}
                        </div>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>
      )}

      {tab === 'vm' && (
        <div className="card">
          {vms.length === 0 ? (
            <EmptyState icon={LayoutTemplate} title="No VM templates" text="Create the first VM template." />
          ) : (
            <div className="table-wrap table-plain">
              <table className="table">
                <thead>
                  <tr>
                    <th>Template</th>
                    <th>OS</th>
                    <th>Template VMID</th>
                    <th>Defaults</th>
                    <th>State</th>
                    <th>Actions</th>
                  </tr>
                </thead>
                <tbody>
                  {vms.map((t) => (
                    <tr key={t.id}>
                      <td data-label="Template" className="cell-main">
                        <b>{t.name}</b> <span className="mono sub">{t.id}</span>
                        <span className="sub" style={{ display: 'block' }}>{t.description}</span>
                      </td>
                      <td data-label="OS">{t.os_type}</td>
                      <td data-label="Template VMID">{t.template_vmid}</td>
                      <td data-label="Defaults">
                        {t.default_cpu_percent}% CPU · {t.default_ram_mb} MB · {t.default_disk_mb} MB
                      </td>
                      <td data-label="State">{t.enabled === false ? 'disabled' : 'enabled'}</td>
                      <td data-label="Actions">
                        <div className="row-actions">
                          <button type="button" className="btn btn-sm" disabled={busy} onClick={() => openVm(t)}>
                            Edit
                          </button>
                          {deleteCell('vm', t.id)}
                        </div>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>
      )}

      {tab === 'os' && (
        <div className="card">
          {oses.length === 0 ? (
            <EmptyState icon={LayoutTemplate} title="No OS templates" text="Create the first sandbox OS template." />
          ) : (
            <div className="table-wrap table-plain">
              <table className="table">
                <thead>
                  <tr>
                    <th>Template</th>
                    <th>LXC template</th>
                    <th>Docker image</th>
                    <th>Defaults</th>
                    <th>State</th>
                    <th>Actions</th>
                  </tr>
                </thead>
                <tbody>
                  {oses.map((t) => (
                    <tr key={t.id}>
                      <td data-label="Template" className="cell-main">
                        <b>{t.name}</b> <span className="mono sub">{t.id}</span>
                        <span className="sub" style={{ display: 'block' }}>{t.description}</span>
                      </td>
                      <td data-label="LXC template" className="mono">{t.lxc_template}</td>
                      <td data-label="Docker image" className="mono">{t.docker_image}</td>
                      <td data-label="Defaults">
                        {t.default_cpu_percent}% CPU · {t.default_ram_mb} MB · {t.default_disk_mb} MB
                      </td>
                      <td data-label="State">{t.enabled === false ? 'disabled' : 'enabled'}</td>
                      <td data-label="Actions">
                        <div className="row-actions">
                          <button type="button" className="btn btn-sm" disabled={busy} onClick={() => openOs(t)}>
                            Edit
                          </button>
                          {deleteCell('os', t.id)}
                        </div>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>
      )}

      {gameForm && (
        <div className="card">
          <div className="card-head">
            <div className="ch-main">
              <h3>Game template — {gameForm.id || 'new'}</h3>
            </div>
          </div>
          <form onSubmit={saveGame}>
            <div className="form-grid">
              <label className="field">
                <span className="field-label">Template id</span>
                <input className="input" value={gameForm.id} onChange={(e) => setGameForm({ ...gameForm, id: e.target.value })} required />
              </label>
              <label className="field">
                <span className="field-label">Name</span>
                <input className="input" value={gameForm.name} onChange={(e) => setGameForm({ ...gameForm, name: e.target.value })} required />
              </label>
              <label className="field">
                <span className="field-label">Description</span>
                <input className="input" value={gameForm.description} onChange={(e) => setGameForm({ ...gameForm, description: e.target.value })} />
              </label>
              <label className="field">
                <span className="field-label">Image</span>
                <input className="input" value={gameForm.image} onChange={(e) => setGameForm({ ...gameForm, image: e.target.value })} required />
              </label>
              <label className="field">
                <span className="field-label">Container ports (comma separated)</span>
                <input className="input" value={gamePorts} onChange={(e) => setGamePorts(e.target.value)} />
              </label>
              <NumField label="Min CPU %" value={gameForm.min_cpu_percent} onChange={(n) => setGameForm({ ...gameForm, min_cpu_percent: n })} />
              <NumField label="Min RAM MB" value={gameForm.min_ram_mb} onChange={(n) => setGameForm({ ...gameForm, min_ram_mb: n })} />
              <NumField label="Min disk MB" value={gameForm.min_disk_mb} onChange={(n) => setGameForm({ ...gameForm, min_disk_mb: n })} />
              <NumField label="Default CPU %" value={gameForm.default_cpu_percent} onChange={(n) => setGameForm({ ...gameForm, default_cpu_percent: n })} />
              <NumField label="Default RAM MB" value={gameForm.default_ram_mb} onChange={(n) => setGameForm({ ...gameForm, default_ram_mb: n })} />
              <NumField label="Default disk MB" value={gameForm.default_disk_mb} onChange={(n) => setGameForm({ ...gameForm, default_disk_mb: n })} />
              <label className="field" style={{ flexDirection: 'row', alignItems: 'center', gap: 8 }}>
                <input type="checkbox" className="check switch" checked={gameForm.enabled ?? true} onChange={(e) => setGameForm({ ...gameForm, enabled: e.target.checked })} aria-label="Game template enabled" />
                <span className="field-label" style={{ margin: 0 }}>Enabled</span>
              </label>
            </div>
            <label className="field" style={{ marginTop: 12 }}>
              <span className="field-label">Env (JSON object)</span>
              <textarea className="input" rows={4} value={gameEnv} onChange={(e) => setGameEnv(e.target.value)} />
            </label>
            {formError && (
              <p className="field-error" role="alert" style={{ marginTop: 10 }}>{formError}</p>
            )}
            <div className="row-actions" style={{ marginTop: 12 }}>
              <button className="btn btn-primary" type="submit" disabled={busy}>Save game template</button>
              <button className="btn" type="button" disabled={busy} onClick={() => setGameForm(null)}>Cancel</button>
            </div>
          </form>
        </div>
      )}

      {vmForm && (
        <div className="card">
          <div className="card-head">
            <div className="ch-main">
              <h3>VM template — {vmForm.id || 'new'}</h3>
            </div>
          </div>
          <form onSubmit={saveVm}>
            <div className="form-grid">
              <label className="field">
                <span className="field-label">Template id</span>
                <input className="input" value={vmForm.id} onChange={(e) => setVmForm({ ...vmForm, id: e.target.value })} required />
              </label>
              <label className="field">
                <span className="field-label">Name</span>
                <input className="input" value={vmForm.name} onChange={(e) => setVmForm({ ...vmForm, name: e.target.value })} required />
              </label>
              <label className="field">
                <span className="field-label">Description</span>
                <input className="input" value={vmForm.description} onChange={(e) => setVmForm({ ...vmForm, description: e.target.value })} />
              </label>
              <label className="field">
                <span className="field-label">OS type</span>
                <input className="input" value={vmForm.os_type} onChange={(e) => setVmForm({ ...vmForm, os_type: e.target.value })} required />
              </label>
              <NumField label="Template VMID" value={vmForm.template_vmid} onChange={(n) => setVmForm({ ...vmForm, template_vmid: n })} />
              <NumField label="Disk MB" value={vmForm.disk_mb} onChange={(n) => setVmForm({ ...vmForm, disk_mb: n })} />
              <NumField label="Min CPU %" value={vmForm.min_cpu_percent} onChange={(n) => setVmForm({ ...vmForm, min_cpu_percent: n })} />
              <NumField label="Min RAM MB" value={vmForm.min_ram_mb} onChange={(n) => setVmForm({ ...vmForm, min_ram_mb: n })} />
              <NumField label="Min disk MB" value={vmForm.min_disk_mb} onChange={(n) => setVmForm({ ...vmForm, min_disk_mb: n })} />
              <NumField label="Default CPU %" value={vmForm.default_cpu_percent} onChange={(n) => setVmForm({ ...vmForm, default_cpu_percent: n })} />
              <NumField label="Default RAM MB" value={vmForm.default_ram_mb} onChange={(n) => setVmForm({ ...vmForm, default_ram_mb: n })} />
              <NumField label="Default disk MB" value={vmForm.default_disk_mb} onChange={(n) => setVmForm({ ...vmForm, default_disk_mb: n })} />
              <label className="field" style={{ flexDirection: 'row', alignItems: 'center', gap: 8 }}>
                <input type="checkbox" className="check switch" checked={vmForm.enabled ?? true} onChange={(e) => setVmForm({ ...vmForm, enabled: e.target.checked })} aria-label="VM template enabled" />
                <span className="field-label" style={{ margin: 0 }}>Enabled</span>
              </label>
            </div>
            {formError && (
              <p className="field-error" role="alert" style={{ marginTop: 10 }}>{formError}</p>
            )}
            <div className="row-actions" style={{ marginTop: 12 }}>
              <button className="btn btn-primary" type="submit" disabled={busy}>Save VM template</button>
              <button className="btn" type="button" disabled={busy} onClick={() => setVmForm(null)}>Cancel</button>
            </div>
          </form>
        </div>
      )}

      {osForm && (
        <div className="card">
          <div className="card-head">
            <div className="ch-main">
              <h3>OS template — {osForm.id || 'new'}</h3>
            </div>
          </div>
          <form onSubmit={saveOs}>
            <div className="form-grid">
              <label className="field">
                <span className="field-label">Template id</span>
                <input className="input" value={osForm.id} onChange={(e) => setOsForm({ ...osForm, id: e.target.value })} required />
              </label>
              <label className="field">
                <span className="field-label">Name</span>
                <input className="input" value={osForm.name} onChange={(e) => setOsForm({ ...osForm, name: e.target.value })} required />
              </label>
              <label className="field">
                <span className="field-label">Description</span>
                <input className="input" value={osForm.description} onChange={(e) => setOsForm({ ...osForm, description: e.target.value })} />
              </label>
              <label className="field">
                <span className="field-label">Family</span>
                <input className="input" value={osForm.family} onChange={(e) => setOsForm({ ...osForm, family: e.target.value })} />
              </label>
              <label className="field">
                <span className="field-label">LXC template (Proxmox vztmpl ref)</span>
                <input className="input" value={osForm.lxc_template} onChange={(e) => setOsForm({ ...osForm, lxc_template: e.target.value })} required />
              </label>
              <label className="field">
                <span className="field-label">Docker image ref</span>
                <input className="input" value={osForm.docker_image} onChange={(e) => setOsForm({ ...osForm, docker_image: e.target.value })} required />
              </label>
              <NumField label="Min CPU %" value={osForm.min_cpu_percent} onChange={(n) => setOsForm({ ...osForm, min_cpu_percent: n })} />
              <NumField label="Min RAM MB" value={osForm.min_ram_mb} onChange={(n) => setOsForm({ ...osForm, min_ram_mb: n })} />
              <NumField label="Min disk MB" value={osForm.min_disk_mb} onChange={(n) => setOsForm({ ...osForm, min_disk_mb: n })} />
              <NumField label="Default CPU %" value={osForm.default_cpu_percent} onChange={(n) => setOsForm({ ...osForm, default_cpu_percent: n })} />
              <NumField label="Default RAM MB" value={osForm.default_ram_mb} onChange={(n) => setOsForm({ ...osForm, default_ram_mb: n })} />
              <NumField label="Default disk MB" value={osForm.default_disk_mb} onChange={(n) => setOsForm({ ...osForm, default_disk_mb: n })} />
              <label className="field" style={{ flexDirection: 'row', alignItems: 'center', gap: 8 }}>
                <input type="checkbox" className="check switch" checked={osForm.enabled ?? true} onChange={(e) => setOsForm({ ...osForm, enabled: e.target.checked })} aria-label="OS template enabled" />
                <span className="field-label" style={{ margin: 0 }}>Enabled</span>
              </label>
            </div>
            {formError && (
              <p className="field-error" role="alert" style={{ marginTop: 10 }}>{formError}</p>
            )}
            <div className="row-actions" style={{ marginTop: 12 }}>
              <button className="btn btn-primary" type="submit" disabled={busy}>Save OS template</button>
              <button className="btn" type="button" disabled={busy} onClick={() => setOsForm(null)}>Cancel</button>
            </div>
          </form>
        </div>
      )}
    </div>
  )
}
