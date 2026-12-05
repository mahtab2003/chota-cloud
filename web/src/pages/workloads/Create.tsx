import { useEffect, useMemo, useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { ArrowLeft, Banknote, Boxes, Container, Gamepad2, Server } from 'lucide-react'
import { api, paidPriceCents, type TemplateInfo, type VMTemplateInfo } from '../../api'
import { useApp } from '../../app/AppContext'
import { useToast } from '../../app/Toasts'
import { Field, PageHeader, eur } from '../../app/ui'

const KINDS = [
  { id: 'game', label: 'Game / app', icon: Gamepad2, blurb: 'Docker template or custom app' },
  { id: 'container', label: 'Container (LXC)', icon: Container, blurb: 'Lightweight Linux container' },
  { id: 'vm', label: 'VM (KVM, 2×)', icon: Server, blurb: 'Full virtual machine, reserves 2×' },
] as const

/** Create workload (redesign): its own page, sectioned form —
 * basics, template, engine, size, billing — with inline validation
 * and a sticky summary bar. All create semantics (pool check, VM 2×
 * reserve, template minimums, paid Funds charge) are the API's; the
 * form mirrors them so mistakes are caught before submit. */
export default function WorkloadCreatePage() {
  const { pool, balances, suspension, refresh } = useApp()
  const { toast } = useToast()
  const navigate = useNavigate()

  const [name, setName] = useState('')
  const [kind, setKind] = useState<string>('container')
  const [driver, setDriver] = useState('auto')
  const [cpu, setCpu] = useState(25)
  const [ram, setRam] = useState(256)
  const [disk, setDisk] = useState(1024)
  const [paid, setPaid] = useState(false)
  const [busy, setBusy] = useState(false)
  const [submitErr, setSubmitErr] = useState('')
  const [touched, setTouched] = useState(false)

  const [templates, setTemplates] = useState<TemplateInfo[]>([])
  const [templateId, setTemplateId] = useState('')
  useEffect(() => {
    api.templates().then((r) => setTemplates(r.templates)).catch(() => {})
  }, [])
  const template = templates.find((t) => t.id === templateId)
  const pickTemplate = (id: string) => {
    setTemplateId(id)
    const t = templates.find((x) => x.id === id)
    if (t) {
      setCpu(t.default_cpu_percent)
      setRam(t.default_ram_mb)
      setDisk(t.default_disk_mb)
    }
  }

  const [vmTemplates, setVMTemplates] = useState<VMTemplateInfo[]>([])
  const [vmTemplateId, setVMTemplateId] = useState('')
  const [ciUser, setCIUser] = useState('')
  const [ciPassword, setCIPassword] = useState('')
  const [sshKeys, setSSHKeys] = useState('')
  useEffect(() => {
    api.vmTemplates().then((r) => setVMTemplates(r.vm_templates)).catch(() => {})
  }, [])
  const vmTemplate = vmTemplates.find((t) => t.id === vmTemplateId)
  const pickVMTemplate = (id: string) => {
    setVMTemplateId(id)
    const t = vmTemplates.find((x) => x.id === id)
    if (t) {
      setCpu(t.default_cpu_percent)
      setRam(t.default_ram_mb)
      setDisk(t.default_disk_mb)
    }
  }

  const paidPrice = paidPriceCents(cpu, ram)
  const fundsBalance = balances.funds ?? 0
  const paidAffordable = fundsBalance >= paidPrice
  const paidStorageOK = disk <= 102400

  const errors = useMemo(() => {
    const e: Record<string, string> = {}
    if (!name.trim()) e.name = 'Give the workload a name.'
    if (!(cpu > 0)) e.cpu = 'CPU must be above 0.'
    if (!(ram > 0)) e.ram = 'RAM must be above 0.'
    if (!(disk > 0)) e.disk = 'Disk must be above 0.'
    if (kind === 'game' && template) {
      if (cpu < template.min_cpu_percent) e.cpu = `Template minimum is ${template.min_cpu_percent}% CPU.`
      if (ram < template.min_ram_mb) e.ram = `Template minimum is ${template.min_ram_mb} MB RAM.`
      if (disk < template.min_disk_mb) e.disk = `Template minimum is ${template.min_disk_mb} MB disk.`
    }
    if (kind === 'vm' && vmTemplate) {
      if (cpu < vmTemplate.min_cpu_percent) e.cpu = `Template minimum is ${vmTemplate.min_cpu_percent}% CPU.`
      if (ram < vmTemplate.min_ram_mb) e.ram = `Template minimum is ${vmTemplate.min_ram_mb} MB RAM.`
      if (disk < vmTemplate.disk_mb) e.disk = `A clone cannot shrink below the template disk (${vmTemplate.disk_mb} MB).`
    }
    if (paid && !paidStorageOK) e.disk = 'Paid workloads include at most 100 GB (102400 MB) of storage.'
    return e
  }, [name, cpu, ram, disk, kind, template, vmTemplate, paid, paidStorageOK])
  const valid = Object.keys(errors).length === 0
  const show = (k: string) => (touched ? errors[k] : undefined)

  const poolCost = kind === 'vm' && !paid ? { cpu: cpu * 2, ram: ram * 2, disk: disk * 2 } : { cpu, ram, disk }

  const submit = async () => {
    setTouched(true)
    setSubmitErr('')
    if (!valid) return
    setBusy(true)
    try {
      const w = await api.createWorkload({
        name: name.trim(),
        kind,
        cpu_percent: cpu,
        ram_mb: ram,
        disk_mb: disk,
        driver: driver !== 'auto' ? driver : undefined,
        template_id: kind === 'game' && templateId ? templateId : kind === 'vm' && vmTemplateId ? vmTemplateId : undefined,
        ci_user: kind === 'vm' && ciUser ? ciUser : undefined,
        ci_password: kind === 'vm' && ciPassword ? ciPassword : undefined,
        ssh_keys: kind === 'vm' && sshKeys ? sshKeys : undefined,
        paid: paid || undefined,
      })
      toast(`Workload “${w.name}” created${w.state === 'queued' ? ' — it is in the start queue' : ''}.`)
      await refresh()
      navigate(`/workloads/${w.id}`)
    } catch (ex) {
      setSubmitErr(ex instanceof Error ? ex.message : 'create failed')
    } finally {
      setBusy(false)
    }
  }

  return (
    <>
      <PageHeader
        title="Create workload"
        sub="Checked against your pool before anything is provisioned. VMs reserve at 2× — on a starter pool a small VM can use the whole pool."
        crumbs={[{ label: 'Workloads', to: '/workloads' }, { label: 'Create' }]}
      />

      <div className="card">
        <div className="section">
          <h4 className="section-title">
            <Boxes size={16} aria-hidden="true" /> Basics
          </h4>
          <div className="form-grid" style={{ marginTop: 12 }}>
            <Field label="Name" error={show('name')}>
              <input
                className="input"
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder="my-server"
              />
            </Field>
            <Field label="Kind">
              <select className="select" value={kind} onChange={(e) => setKind(e.target.value)}>
                <option value="game">Game / app</option>
                <option value="container">Container (LXC)</option>
                <option value="vm">VM (KVM, 2×)</option>
              </select>
            </Field>
          </div>
          <div className="row-actions" style={{ marginTop: 12 }} role="radiogroup" aria-label="Workload kind">
            {KINDS.map((k) => (
              <button
                key={k.id}
                type="button"
                className={`chip ${kind === k.id ? 'active' : ''}`}
                aria-pressed={kind === k.id}
                onClick={() => setKind(k.id)}
              >
                <k.icon size={15} aria-hidden="true" /> {k.label}
              </button>
            ))}
          </div>
          <p className="sub" style={{ marginTop: 8 }}>
            {KINDS.find((k) => k.id === kind)?.blurb}. You can change the kind above; the sections below adapt.
          </p>
        </div>

        {kind === 'game' && (
          <div className="section">
            <h4 className="section-title">Template & engine</h4>
            <div className="form-grid" style={{ marginTop: 12 }}>
              <Field label="Template">
                <select
                  className="select"
                  value={templateId}
                  onChange={(e) => pickTemplate(e.target.value)}
                  data-testid="template-picker"
                >
                  <option value="">No template — custom size</option>
                  {templates.map((t) => (
                    <option key={t.id} value={t.id}>
                      {t.name}
                    </option>
                  ))}
                </select>
              </Field>
              <Field label="Engine">
                <select className="select" value={driver} onChange={(e) => setDriver(e.target.value)}>
                  <option value="auto">Auto — Docker agent when a node is online, otherwise Mock</option>
                  <option value="mock">Mock driver (dev)</option>
                  <option value="agent">Docker agent (needs an online node)</option>
                </select>
              </Field>
            </div>
            {template && (
              <p className="sub" style={{ marginTop: 10 }}>
                {template.description} Image <b>{template.image}</b> · container port(s) {(template.container_ports ?? []).join(', ')}{' '}
                (host ports are allocated for you) · minimum {template.min_cpu_percent}% CPU · {template.min_ram_mb} MB RAM ·{' '}
                {template.min_disk_mb} MB disk. Sizes below were set to the template defaults.
              </p>
            )}
          </div>
        )}

        {kind === 'container' && (
          <div className="section">
            <h4 className="section-title">Engine</h4>
            <div className="form-grid" style={{ marginTop: 12 }}>
              <Field label="Engine">
                <select className="select" value={driver} onChange={(e) => setDriver(e.target.value)}>
                  <option value="auto">Auto — Proxmox LXC when a node is online, otherwise Mock</option>
                  <option value="mock">Mock driver (dev)</option>
                  <option value="proxmox">Proxmox LXC (needs an online node)</option>
                </select>
              </Field>
            </div>
          </div>
        )}

        {kind === 'vm' && (
          <div className="section">
            <h4 className="section-title">VM template, engine & cloud-init</h4>
            <div className="form-grid" style={{ marginTop: 12 }}>
              <Field label="VM template">
                <select
                  className="select"
                  value={vmTemplateId}
                  onChange={(e) => pickVMTemplate(e.target.value)}
                  data-testid="vm-template-picker"
                >
                  <option value="">No template — direct create</option>
                  {vmTemplates.map((t) => (
                    <option key={t.id} value={t.id}>
                      {t.name}
                    </option>
                  ))}
                </select>
              </Field>
              <Field label="Engine">
                <select className="select" value={driver} onChange={(e) => setDriver(e.target.value)}>
                  <option value="auto">Auto — Proxmox KVM when a node is online, otherwise Mock</option>
                  <option value="mock">Mock driver (dev)</option>
                  <option value="proxmox">Proxmox KVM (needs an online node)</option>
                </select>
              </Field>
              <Field label="Cloud-init user">
                <input className="input" value={ciUser} onChange={(e) => setCIUser(e.target.value)} placeholder="debian" />
              </Field>
              <Field label="Cloud-init password" hint="Write-only: passed to the node at creation, never stored or shown again.">
                <input
                  className="input"
                  type="password"
                  value={ciPassword}
                  onChange={(e) => setCIPassword(e.target.value)}
                  placeholder="write-only, never stored"
                />
              </Field>
              <Field label="SSH public keys">
                <textarea className="input" value={sshKeys} onChange={(e) => setSSHKeys(e.target.value)} placeholder="ssh-ed25519 AAAA…" rows={2} />
              </Field>
            </div>
            {vmTemplate && (
              <p className="sub" style={{ marginTop: 10 }}>
                {vmTemplate.description} Cloned on the node from template VMID <b>{vmTemplate.template_vmid}</b> · template disk{' '}
                {vmTemplate.disk_mb} MB (a clone can grow, not shrink) · minimum {vmTemplate.min_cpu_percent}% CPU ·{' '}
                {vmTemplate.min_ram_mb} MB RAM · {vmTemplate.min_disk_mb} MB disk. Sizes below were set to the template
                defaults; the pool reserves them at 2×, the VM itself gets exactly what you pick.
              </p>
            )}
          </div>
        )}

        <div className="section">
          <h4 className="section-title">Size</h4>
          <div className="form-grid" style={{ marginTop: 12 }}>
            <Field label="CPU %" error={show('cpu')}>
              <input
                className="input"
                type="number"
                min={template?.min_cpu_percent ?? vmTemplate?.min_cpu_percent ?? 1}
                value={cpu}
                onChange={(e) => setCpu(Number(e.target.value))}
              />
            </Field>
            <Field label="RAM MB" error={show('ram')}>
              <input
                className="input"
                type="number"
                min={template?.min_ram_mb ?? vmTemplate?.min_ram_mb ?? 1}
                value={ram}
                onChange={(e) => setRam(Number(e.target.value))}
              />
            </Field>
            <Field label="Disk MB" error={show('disk')}>
              <input
                className="input"
                type="number"
                min={template?.min_disk_mb ?? vmTemplate?.min_disk_mb ?? 1}
                value={disk}
                onChange={(e) => setDisk(Number(e.target.value))}
              />
            </Field>
          </div>
          {pool && !paid && (
            <p className="sub" style={{ marginTop: 10 }}>
              Pool after this create: {Math.max(0, pool.free_cpu_percent - poolCost.cpu)}% CPU ·{' '}
              {Math.max(0, pool.free_ram_mb - poolCost.ram)} MB RAM · {Math.max(0, pool.free_disk_mb - poolCost.disk)} MB
              disk free{kind === 'vm' ? ' (VM reserves 2×)' : ''}. If it does not fit, the create is refused — nothing
              is provisioned.
            </p>
          )}
        </div>

        <div className="section">
          <h4 className="section-title">
            <Banknote size={16} aria-hidden="true" /> Billing
          </h4>
          <label style={{ display: 'flex', gap: 10, alignItems: 'flex-start', marginTop: 10, cursor: 'pointer' }}>
            <input
              type="checkbox"
              className="check"
              checked={paid}
              onChange={(e) => setPaid(e.target.checked)}
              data-testid="paid-toggle"
              aria-label="Paid dedicated workload"
              style={{ marginTop: 2 }}
            />
            <span>
              <b>Paid dedicated (Funds, monthly)</b>
              <span className="sub" style={{ display: 'block' }}>
                Billed from Funds instead of the pool — no Runtime burn, never queued, parked, cut or suspended.
              </span>
            </span>
          </label>
          {paid && (
            <p className="sub" style={{ marginTop: 10 }} data-testid="paid-price">
              <b>{eur(paidPrice)} / month</b> from Funds — €1 per CPU thread + €1 per GB RAM, from €2/month, 100 GB
              storage included. Paid workloads use <b>no pool, no Runtime</b> and are never queued, parked by the idle
              policy, cut or suspended. First month is charged on creation; renewals are charged monthly — if a renewal
              can't be paid the workload stops and is deleted 3 days later. Your Funds balance is{' '}
              <b>{eur(fundsBalance)}</b>.
              {!paidStorageOK && (
                <>
                  {' '}
                  <b>Disk is above the included 100 GB — lower it to at most 102400 MB.</b>
                </>
              )}
              {paidStorageOK && !paidAffordable && (
                <>
                  {' '}
                  <b>Not enough Funds for the first month — top up Funds on the Wallet page first.</b>
                </>
              )}
            </p>
          )}
        </div>
      </div>

      {submitErr && (
        <div className="error" role="alert">
          {submitErr}
        </div>
      )}
      {suspension && (
        <p className="sub">Creation is blocked while the account is suspended.</p>
      )}
      <div className="action-bar">
        <span className="ab-main">
          {paid ? (
            <>
              Paid dedicated · <b>{eur(paidPrice)} / month</b> from Funds (balance {eur(fundsBalance)})
            </>
          ) : (
            <>
              Free tier · reserves <b>{poolCost.cpu}% CPU · {poolCost.ram} MB RAM · {poolCost.disk} MB disk</b> from
              your pool
            </>
          )}
        </span>
        <Link to="/workloads" className="btn">
          <ArrowLeft size={15} aria-hidden="true" /> Cancel
        </Link>
        <button
          type="button"
          className="btn btn-primary"
          disabled={!!suspension || busy || (paid && (!paidAffordable || !paidStorageOK))}
          onClick={submit}
        >
          {busy ? 'Creating…' : paid ? `Create paid — ${eur(paidPrice)} / month` : 'Create workload'}
        </button>
      </div>
    </>
  )
}
