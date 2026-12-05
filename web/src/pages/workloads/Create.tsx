import { useEffect, useMemo, useState, type ComponentType } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import {
  ArrowLeft, ArrowRight, Banknote, Check, ChevronDown, Code2, Container, Cpu, Database,
  Gamepad2, HardDrive, MapPin, MemoryStick, Server, Sparkles,
} from 'lucide-react'
import { api, paidPriceCents, type OSTemplateInfo, type PlatformInfo, type TemplateInfo, type VMTemplateInfo } from '../../api'
import { useApp } from '../../app/AppContext'
import { useToast } from '../../app/Toasts'
import { Field, PageHeader, eur } from '../../app/ui'

/* Altare-style create wizard (Altare pass): four steps — software
 * cards behind a category rail, region & node cards, size preset
 * cards (or custom sliders/steppers), name & review — with a sticky
 * summary rail that shows the selection AND the pool impact before
 * anything is created. The wizard only mirrors the rules: the API
 * re-validates template minimums, strict caps, pool, node pinning
 * and Funds server-side on every create. */

export interface SizePreset {
  name: string
  cpu: number
  ram: number
  disk: number
}

/** Preset size cards derived from the template defaults and the
 * per-kind strict caps: Starter = the defaults, Balanced and
 * Performance scale them, Max = the cap itself. Duplicates (when a
 * cap clips a scaled preset onto an earlier one) are dropped. */
export function computePresets(
  base: { cpu: number; ram: number; disk: number },
  caps: { cpu: number; ram: number; disk: number },
): SizePreset[] {
  const clamp = (v: number, cap: number) => Math.max(1, Math.min(v, cap))
  const mk = (name: string, m: number): SizePreset => ({
    name,
    cpu: clamp(Math.round(base.cpu * m), caps.cpu),
    ram: clamp(Math.round(base.ram * m), caps.ram),
    disk: clamp(Math.round(base.disk * m), caps.disk),
  })
  const out: SizePreset[] = []
  for (const p of [mk('Starter', 1), mk('Balanced', 2), mk('Performance', 4), { name: 'Max', cpu: caps.cpu, ram: caps.ram, disk: caps.disk }]) {
    if (!out.some((q) => q.cpu === p.cpu && q.ram === p.ram && q.disk === p.disk)) out.push(p)
  }
  return out
}

function deriveCategory(id: string): string {
  if (id.startsWith('minecraft')) return 'games'
  if (/postgres|mysql|mariadb|mongo|redis/.test(id)) return 'databases'
  return 'languages'
}

interface SoftwareItem {
  key: string
  kind: 'game' | 'container' | 'vm'
  templateId: string
  name: string
  blurb: string
  detail: string
  category: string
  icon: ComponentType<{ size?: number | string; 'aria-hidden'?: boolean | 'true' | 'false' }>
  mins: { cpu: number; ram: number; disk: number }
  defaults: { cpu: number; ram: number; disk: number }
}

const CATEGORIES = [
  { id: 'all', label: 'All' },
  { id: 'games', label: 'Games' },
  { id: 'languages', label: 'Languages & Apps' },
  { id: 'databases', label: 'Databases' },
  { id: 'sandboxes', label: 'Sandboxes' },
  { id: 'machines', label: 'Machines' },
  { id: 'custom', label: 'Custom' },
] as const

const STEPS = ['Software', 'Region & Node', 'Resources', 'Name & Review'] as const

const HARD_CAPS = { cpu: 1000, ram: 65536, disk: 102400 }

export default function WorkloadCreatePage() {
  const { pool, balances, suspension, refresh, workloads } = useApp()
  const { toast } = useToast()
  const navigate = useNavigate()

  const [step, setStep] = useState(1)
  // Deep-linkable category rail (Design4 quick-create widget):
  // /workloads/new?cat=sandboxes opens the wizard on that rail.
  const [category, setCategory] = useState<string>(() => {
    const cat = new URLSearchParams(window.location.search).get('cat') ?? 'all'
    return CATEGORIES.some((c) => c.id === cat) ? cat : 'all'
  })
  const [itemKey, setItemKey] = useState('')
  const [nodeChoice, setNodeChoice] = useState('auto') // auto | mock | node id
  const [name, setName] = useState('')
  const [cpu, setCpu] = useState(25)
  const [ram, setRam] = useState(256)
  const [disk, setDisk] = useState(1024)
  const [sizeMode, setSizeMode] = useState<'preset' | 'custom'>('preset')
  const [paid, setPaid] = useState(false)
  const [busy, setBusy] = useState(false)
  const [submitErr, setSubmitErr] = useState('')
  const [touched, setTouched] = useState(false)
  const [sheetOpen, setSheetOpen] = useState(false)

  const [ciUser, setCIUser] = useState('')
  const [ciPassword, setCIPassword] = useState('')
  const [sshKeys, setSSHKeys] = useState('')

  const [templates, setTemplates] = useState<TemplateInfo[]>([])
  const [vmTemplates, setVMTemplates] = useState<VMTemplateInfo[]>([])
  const [osTemplates, setOSTemplates] = useState<OSTemplateInfo[]>([])
  const [platform, setPlatform] = useState<PlatformInfo | null>(null)
  useEffect(() => {
    api.templates().then((r) => setTemplates(r.templates)).catch(() => {})
    api.vmTemplates().then((r) => setVMTemplates(r.vm_templates)).catch(() => {})
    api.osTemplates().then((r) => setOSTemplates(r.os_templates)).catch(() => {})
    api.platform().then(setPlatform).catch(() => {})
  }, [])

  const items = useMemo<SoftwareItem[]>(() => {
    const out: SoftwareItem[] = []
    for (const t of templates) {
      out.push({
        key: `game:${t.id}`, kind: 'game', templateId: t.id, name: t.name,
        blurb: t.image,
        detail: `${t.description} Image ${t.image} · container port(s) ${(t.container_ports ?? []).join(', ')} (host ports are allocated for you) · minimum ${t.min_cpu_percent}% CPU · ${t.min_ram_mb} MB RAM · ${t.min_disk_mb} MB disk.`,
        category: t.category || deriveCategory(t.id),
        icon: (t.category || deriveCategory(t.id)) === 'games' ? Gamepad2 : (t.category || deriveCategory(t.id)) === 'databases' ? Database : Code2,
        mins: { cpu: t.min_cpu_percent, ram: t.min_ram_mb, disk: t.min_disk_mb },
        defaults: { cpu: t.default_cpu_percent, ram: t.default_ram_mb, disk: t.default_disk_mb },
      })
    }
    out.push({
      key: 'custom:app', kind: 'game', templateId: '', name: 'Custom app',
      blurb: 'Any Docker image, your own size', detail: 'A Docker application with no template: pick the size freely.',
      category: 'custom', icon: Sparkles,
      mins: { cpu: 1, ram: 1, disk: 1 }, defaults: { cpu: 25, ram: 256, disk: 1024 },
    })
    out.push({
      key: 'custom:lxc', kind: 'container', templateId: '', name: 'Linux container (LXC)',
      blurb: 'Lightweight Linux container', detail: 'A Proxmox LXC container when a node is online, otherwise the mock driver.',
      category: 'sandboxes', icon: Container,
      mins: { cpu: 1, ram: 1, disk: 1 }, defaults: { cpu: 25, ram: 256, disk: 1024 },
    })
    // Design4: the sandbox OS catalogue — one card per OS, sizes
    // and minimums from the entry, image refs shown honestly for
    // both engine paths (LXC vztmpl on Proxmox, OCI image ref).
    for (const t of osTemplates) {
      out.push({
        key: `os:${t.id}`, kind: 'container', templateId: t.id, name: t.name,
        blurb: t.docker_image,
        detail: `${t.description} LXC template ${t.lxc_template} · image ${t.docker_image} · minimum ${t.min_cpu_percent}% CPU · ${t.min_ram_mb} MB RAM · ${t.min_disk_mb} MB disk.`,
        category: 'sandboxes', icon: Container,
        mins: { cpu: t.min_cpu_percent, ram: t.min_ram_mb, disk: t.min_disk_mb },
        defaults: { cpu: t.default_cpu_percent, ram: t.default_ram_mb, disk: t.default_disk_mb },
      })
    }
    for (const t of vmTemplates) {
      out.push({
        key: `vm:${t.id}`, kind: 'vm', templateId: t.id, name: t.name,
        blurb: `${t.os_type} · template VMID ${t.template_vmid}`,
        detail: `${t.description} Cloned on the node from template VMID ${t.template_vmid} · template disk ${t.disk_mb} MB (a clone can grow, not shrink) · minimum ${t.min_cpu_percent}% CPU · ${t.min_ram_mb} MB RAM · ${t.min_disk_mb} MB disk. The pool reserves VM sizes at 2×; the VM itself gets exactly what you pick.`,
        category: 'machines', icon: Server,
        mins: { cpu: t.min_cpu_percent, ram: t.min_ram_mb, disk: Math.max(t.min_disk_mb, t.disk_mb) },
        defaults: { cpu: t.default_cpu_percent, ram: t.default_ram_mb, disk: t.default_disk_mb },
      })
    }
    out.push({
      key: 'custom:vm', kind: 'vm', templateId: '', name: 'Custom VM (KVM)',
      blurb: 'Direct create, no template clone', detail: 'A KVM virtual machine created directly on the node (no clone template). The pool reserves VM sizes at 2×.',
      category: 'machines', icon: Server,
      mins: { cpu: 1, ram: 1, disk: 1 }, defaults: { cpu: 25, ram: 256, disk: 1024 },
    })
    return out
  }, [templates, vmTemplates, osTemplates])

  const item = items.find((i) => i.key === itemKey)
  const kind = item?.kind ?? 'container'
  const visibleItems = category === 'all' ? items : items.filter((i) => i.category === category)
  const visibleCategories = CATEGORIES.filter((c) => c.id === 'all' || items.some((i) => i.category === c.id))

  const caps = useMemo(() => {
    if (!platform) return HARD_CAPS
    if (kind === 'container') return { cpu: platform.lxc_caps.cpu_percent, ram: platform.lxc_caps.ram_mb, disk: platform.lxc_caps.disk_mb }
    if (kind === 'game') return { cpu: platform.docker_caps.cpu_percent, ram: platform.docker_caps.ram_mb, disk: platform.docker_caps.disk_mb }
    return HARD_CAPS
  }, [platform, kind])

  const presets = useMemo(
    () => (item ? computePresets(item.defaults, caps) : []),
    [item, caps],
  )
  const activePreset = sizeMode === 'preset' ? presets.find((p) => p.cpu === cpu && p.ram === ram && p.disk === disk) : undefined

  const pickItem = (it: SoftwareItem) => {
    setItemKey(it.key)
    setCpu(it.defaults.cpu)
    setRam(it.defaults.ram)
    setDisk(it.defaults.disk)
    setSizeMode('preset')
    if (nodeChoice !== 'auto' && nodeChoice !== 'mock') {
      const n = platform?.nodes.find((x) => x.id === nodeChoice)
      if (n && ((it.kind === 'game') !== (n.driver === 'agent'))) setNodeChoice('auto')
    }
  }

  const nodes = platform?.nodes ?? []
  const chosenNode = nodes.find((n) => n.id === nodeChoice)
  const region = chosenNode?.location ?? platform?.default_region ?? 'Default region'
  const nodeLabel =
    nodeChoice === 'auto' ? 'Automatic' : nodeChoice === 'mock' ? 'Mock driver (dev)' : (chosenNode?.name ?? 'Automatic')

  const paidPrice = paidPriceCents(cpu, ram)
  const fundsBalance = balances.funds ?? 0
  const paidAffordable = fundsBalance >= paidPrice
  const paidStorageOK = disk <= 102400

  const poolCost = kind === 'vm' && !paid ? { cpu: cpu * 2, ram: ram * 2, disk: disk * 2 } : { cpu, ram, disk }
  const overPool = useMemo(() => {
    if (!pool || paid) return ''
    if (pool.used_cpu_percent + poolCost.cpu > pool.total_cpu_percent)
      return `Needs ${poolCost.cpu}% CPU but only ${pool.total_cpu_percent - pool.used_cpu_percent}% remains in your pool.`
    if (pool.used_ram_mb + poolCost.ram > pool.total_ram_mb)
      return `Needs ${poolCost.ram} MB RAM but only ${pool.total_ram_mb - pool.used_ram_mb} MB remains in your pool.`
    if (pool.used_disk_mb + poolCost.disk > pool.total_disk_mb)
      return `Needs ${poolCost.disk} MB disk but only ${pool.total_disk_mb - pool.used_disk_mb} MB remains in your pool.`
    return ''
  }, [pool, paid, poolCost])

  // Design4: the workload-count quota, mirrored from the platform
  // info (the server enforces it inside the create lock — this is
  // only so the button explains itself before the click).
  const quotaReached =
    !!platform && platform.max_workloads_per_account > 0 && workloads.length >= platform.max_workloads_per_account

  const errors = useMemo(() => {
    const e: Record<string, string> = {}
    if (!item) e.software = 'Pick the software to run.'
    if (!name.trim()) e.name = 'Give the workload a name.'
    if (!(cpu > 0)) e.cpu = 'CPU must be above 0.'
    if (!(ram > 0)) e.ram = 'RAM must be above 0.'
    if (!(disk > 0)) e.disk = 'Disk must be above 0.'
    if (item) {
      if (cpu < item.mins.cpu) e.cpu = `Template minimum is ${item.mins.cpu}% CPU.`
      if (ram < item.mins.ram) e.ram = `Template minimum is ${item.mins.ram} MB RAM.`
      if (disk < item.mins.disk) e.disk = `Template minimum is ${item.mins.disk} MB disk.`
    }
    if (platform?.strict_enabled) {
      if (cpu > caps.cpu) e.cpu = `Strict cap is ${caps.cpu}% CPU per workload.`
      if (ram > caps.ram) e.ram = `Strict cap is ${caps.ram} MB RAM per workload.`
      if (disk > caps.disk) e.disk = `Strict cap is ${caps.disk} MB disk per workload.`
    }
    if (paid && !paidStorageOK) e.disk = 'Paid workloads include at most 100 GB (102400 MB) of storage.'
    return e
  }, [item, name, cpu, ram, disk, paid, paidStorageOK, platform, caps])
  const valid = Object.keys(errors).length === 0
  const show = (k: string) => (touched ? errors[k] : undefined)

  const stepValid = (n: number): boolean => {
    if (n === 1) return !!item
    if (n === 3) return !errors.cpu && !errors.ram && !errors.disk
    return true
  }

  const submit = async () => {
    setTouched(true)
    setSubmitErr('')
    if (!valid) {
      if (errors.software) setStep(1)
      else if (errors.cpu || errors.ram || errors.disk) setStep(3)
      else if (errors.name) setStep(4)
      return
    }
    if (!item) return
    setBusy(true)
    try {
      const w = await api.createWorkload({
        name: name.trim(),
        kind: item.kind,
        cpu_percent: cpu,
        ram_mb: ram,
        disk_mb: disk,
        driver: nodeChoice === 'mock' ? 'mock' : undefined,
        node_id: nodeChoice !== 'auto' && nodeChoice !== 'mock' ? nodeChoice : undefined,
        template_id: item.templateId || undefined,
        ci_user: item.kind === 'vm' && ciUser ? ciUser : undefined,
        ci_password: item.kind === 'vm' && ciPassword ? ciPassword : undefined,
        ssh_keys: item.kind === 'vm' && sshKeys ? sshKeys : undefined,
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

  const setSize = (which: 'cpu' | 'ram' | 'disk', v: number) => {
    setSizeMode('custom')
    if (which === 'cpu') setCpu(v)
    if (which === 'ram') setRam(v)
    if (which === 'disk') setDisk(v)
  }

  const presetFitsPool = (p: SizePreset): string => {
    if (!pool || paid) return ''
    const cost = kind === 'vm' ? { cpu: p.cpu * 2, ram: p.ram * 2, disk: p.disk * 2 } : p
    if (pool.used_cpu_percent + cost.cpu > pool.total_cpu_percent) return 'Exceeds your remaining pool (CPU)'
    if (pool.used_ram_mb + cost.ram > pool.total_ram_mb) return 'Exceeds your remaining pool (RAM)'
    if (pool.used_disk_mb + cost.disk > pool.total_disk_mb) return 'Exceeds your remaining pool (disk)'
    return ''
  }

  const impactBar = (label: string, used: number, total: number, cost: number, unit: string) => {
    const before = total > 0 ? Math.round((used / total) * 100) : 0
    const after = total > 0 ? Math.round(((used + cost) / total) * 100) : 0
    const over = used + cost > total
    return (
      <div className="meter" key={label}>
        <div className="meter-head">
          <span>{label}</span>
          <b>
            {before}% to {after}% of pool
          </b>
        </div>
        <div className="meter-track" role="progressbar" aria-valuenow={Math.min(100, after)} aria-valuemin={0} aria-valuemax={100} aria-label={`${label} pool impact`}>
          <div className={`meter-fill${over ? ' full' : after >= 80 ? ' hot' : ''}`} style={{ width: `${Math.min(100, after)}%` }} />
        </div>
        <p className="sub" style={{ margin: '2px 0 0' }}>
          {used} / {total} {unit} used · this create reserves {cost} {unit}
        </p>
      </div>
    )
  }

  const summary = (
    <aside className="wizard-summary" aria-label="Create summary" data-testid="wizard-summary">
      <button
        type="button"
        className="ws-toggle"
        aria-expanded={sheetOpen}
        onClick={() => setSheetOpen((o) => !o)}
      >
        <span>
          <b>{item ? item.name : 'Nothing selected'}</b>
          <span className="sub"> · {cpu}% CPU · {ram} MB · {disk} MB · {paid ? eur(paidPrice) + ' / month' : 'Free pool'}</span>
        </span>
        <ChevronDown size={18} aria-hidden="true" className={sheetOpen ? 'chev open' : 'chev'} />
      </button>
      <div className={`ws-body${sheetOpen ? ' open' : ''}`}>
        <h4 className="section-title">Summary</h4>
        <dl className="dl" style={{ marginTop: 10 }}>
          <dt>Software</dt>
          <dd>{item ? item.name : '—'}</dd>
          <dt>Region</dt>
          <dd>{region}</dd>
          <dt>Node</dt>
          <dd>{nodeLabel}</dd>
          <dt>Name</dt>
          <dd>{name.trim() || '—'}</dd>
          <dt>Memory</dt>
          <dd>{ram} MB</dd>
          <dt>CPU</dt>
          <dd>{cpu}%</dd>
          <dt>Disk</dt>
          <dd>{disk} MB</dd>
          <dt>Billing</dt>
          <dd>{paid ? `Paid · ${eur(paidPrice)} / month from Funds` : 'Free pool'}</dd>
        </dl>
        {platform?.strict_enabled && (kind === 'container' || kind === 'game') && (
          <p className="sub" data-testid="dedicated-note">
            <b>Dedicated</b> — strict limits enforced: the engine caps equal this reservation and are verified by
            read-back.
          </p>
        )}
        {kind === 'vm' && <p className="sub">VMs reserve at 2× in your pool; the VM itself gets exactly the size above.</p>}

        <div className="section" style={{ marginTop: 14 }}>
          <h4 className="section-title">
            <Banknote size={15} aria-hidden="true" /> Billing
          </h4>
          <label style={{ display: 'flex', gap: 10, alignItems: 'flex-start', marginTop: 8, cursor: 'pointer' }}>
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
              <b>Paid dedicated (Funds)</b>
              <span className="sub" style={{ display: 'block' }}>
                Billed monthly from Funds instead of the pool.
              </span>
            </span>
          </label>
          {paid && (
            <p className="sub" style={{ marginTop: 8 }} data-testid="paid-price">
              <b>{eur(paidPrice)} / month</b> from Funds — €1 per CPU thread + €1 per GB RAM, from €2/month, 100 GB
              storage included. Paid workloads use <b>no pool, no Runtime</b> and are never queued, parked by the idle
              policy, cut or suspended. First month is charged on creation. Your Funds balance is{' '}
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

        {pool && !paid && (
          <div style={{ marginTop: 14 }} data-testid="pool-impact">
            <h4 className="section-title">Pool impact</h4>
            <div style={{ marginTop: 8, display: 'grid', gap: 10 }}>
              {impactBar('CPU', pool.used_cpu_percent, pool.total_cpu_percent, poolCost.cpu, '%')}
              {impactBar('Memory', pool.used_ram_mb, pool.total_ram_mb, poolCost.ram, 'MB')}
              {impactBar('Disk', pool.used_disk_mb, pool.total_disk_mb, poolCost.disk, 'MB')}
            </div>
            {overPool && (
              <p className="error-text" role="alert" style={{ marginTop: 8 }}>
                {overPool} Reduce the size or free up pool first.
              </p>
            )}
          </div>
        )}

        {touched && !valid && (
          <ul className="error-list" style={{ marginTop: 12 }}>
            {Object.values(errors).map((m) => (
              <li key={m}>{m}</li>
            ))}
          </ul>
        )}
        {submitErr && (
          <div className="error" role="alert" style={{ marginTop: 12 }}>
            {submitErr}
          </div>
        )}
        {suspension && <p className="sub" style={{ marginTop: 10 }}>Creation is blocked while the account is suspended.</p>}
        {quotaReached && (
          <p className="error-text" role="alert" style={{ marginTop: 10 }}>
            Workload quota reached ({workloads.length} / {platform?.max_workloads_per_account}). Delete a workload before creating another — the server enforces this too.
          </p>
        )}
        <div className="ws-actions">
          <Link to="/workloads" className="btn">
            <ArrowLeft size={15} aria-hidden="true" /> Cancel
          </Link>
          <button
            type="button"
            className="btn btn-primary"
            disabled={!!suspension || busy || !!overPool || quotaReached || (paid && (!paidAffordable || !paidStorageOK))}
            onClick={submit}
          >
            {busy ? 'Creating…' : paid ? `Create paid — ${eur(paidPrice)} / month` : 'Create workload'}
          </button>
        </div>
      </div>
    </aside>
  )

  return (
    <>
      <PageHeader
        title="Create workload"
        sub="Pick the software, the region and the size — the summary shows exactly what it reserves before anything is created. VMs reserve at 2×."
        crumbs={[{ label: 'Workloads', to: '/workloads' }, { label: 'Create' }]}
      />

      <ol className="wz-steps" aria-label="Create steps">
        {STEPS.map((label, i) => {
          const n = i + 1
          return (
            <li key={label}>
              <button
                type="button"
                className={`wz-step${step === n ? ' active' : ''}${n < step ? ' done' : ''}`}
                aria-current={step === n ? 'step' : undefined}
                onClick={() => {
                  if (n < step || stepValid(step)) setStep(n)
                }}
              >
                <span className="wz-step-num">{n < step ? <Check size={13} aria-hidden="true" /> : n}</span> {label}
              </button>
            </li>
          )
        })}
      </ol>

      <div className="wizard">
        <div className="wizard-main card">
          {step === 1 && (
            <div className="wz-software">
              <nav className="wz-cats" aria-label="Software categories">
                {visibleCategories.map((c) => (
                  <button
                    key={c.id}
                    type="button"
                    className={`wz-cat${category === c.id ? ' active' : ''}`}
                    aria-pressed={category === c.id}
                    onClick={() => setCategory(c.id)}
                  >
                    {c.label}
                  </button>
                ))}
              </nav>
              <div>
                <div className="sw-grid" role="radiogroup" aria-label="Software">
                  {visibleItems.map((it) => (
                    <button
                      key={it.key}
                      type="button"
                      role="radio"
                      aria-checked={itemKey === it.key}
                      className={`sw-card${itemKey === it.key ? ' selected' : ''}`}
                      data-testid={`software-card-${it.key}`}
                      onClick={() => pickItem(it)}
                    >
                      <span className="sw-check" aria-hidden="true">
                        <Check size={13} strokeWidth={3} />
                      </span>
                      <it.icon size={22} aria-hidden="true" />
                      <b>{it.name}</b>
                      <span className="sub">{it.blurb}</span>
                      <span className="sub">
                        from {it.defaults.cpu}% CPU · {it.defaults.ram} MB RAM · {it.defaults.disk} MB disk
                      </span>
                    </button>
                  ))}
                </div>
                {item && (
                  <p className="sub" style={{ marginTop: 12 }}>
                    {item.detail}
                  </p>
                )}
                {show('software') && (
                  <p className="error-text" role="alert">
                    {errors.software}
                  </p>
                )}
              </div>
            </div>
          )}

          {step === 2 && (
            <div>
              <h4 className="section-title">
                <MapPin size={16} aria-hidden="true" /> Region & node
              </h4>
              <p className="sub" style={{ marginTop: 8 }}>
                Automatic placement picks an online node that fits the software. Pinning a node is re-checked by the
                server when you create.
              </p>
              <div className="sw-grid" style={{ marginTop: 12 }} role="radiogroup" aria-label="Region and node">
                <button
                  type="button"
                  role="radio"
                  aria-checked={nodeChoice === 'auto'}
                  className={`sw-card${nodeChoice === 'auto' ? ' selected' : ''}`}
                  onClick={() => setNodeChoice('auto')}
                >
                  <span className="sw-check" aria-hidden="true">
                    <Check size={13} strokeWidth={3} />
                  </span>
                  <MapPin size={22} aria-hidden="true" />
                  <b>Automatic</b>
                  <span className="sub">{platform?.default_region ?? 'Default region'} · best online node</span>
                </button>
                {nodes.map((n) => {
                  const fits = n.driver !== 'mock' && (!item || (item.kind === 'game') === (n.driver === 'agent'))
                  const off = n.status !== 'online'
                  return (
                    <button
                      key={n.id}
                      type="button"
                      role="radio"
                      aria-checked={nodeChoice === n.id}
                      disabled={off || !fits}
                      className={`sw-card${nodeChoice === n.id ? ' selected' : ''}`}
                      data-testid={`node-card-${n.id}`}
                      onClick={() => setNodeChoice(n.id)}
                    >
                      <span className="sw-check" aria-hidden="true">
                        <Check size={13} strokeWidth={3} />
                      </span>
                      <Server size={22} aria-hidden="true" />
                      <b>{n.name}</b>
                      <span className="sub">
                        {n.location} · {n.driver === 'agent' ? 'Docker agent' : n.driver === 'proxmox' ? 'Proxmox VE' : 'Mock'}
                      </span>
                      <span className="sub">{off ? 'Offline — unavailable' : !fits ? `Does not run ${kind} workloads` : n.status}</span>
                    </button>
                  )
                })}
                <button
                  type="button"
                  role="radio"
                  aria-checked={nodeChoice === 'mock'}
                  className={`sw-card${nodeChoice === 'mock' ? ' selected' : ''}`}
                  onClick={() => setNodeChoice('mock')}
                >
                  <span className="sw-check" aria-hidden="true">
                    <Check size={13} strokeWidth={3} />
                  </span>
                  <Sparkles size={22} aria-hidden="true" />
                  <b>Mock driver (dev)</b>
                  <span className="sub">Simulated placement, no real node</span>
                </button>
              </div>
            </div>
          )}

          {step === 3 && (
            <div>
              <h4 className="section-title">Resources</h4>
              <p className="sub" style={{ marginTop: 8 }}>
                {platform?.strict_enabled
                  ? 'Dedicated: the size you pick is the hard cap the engine enforces — nothing bursts above it.'
                  : 'Pick a size card, or choose Custom for exact values.'}
              </p>
              <div className="size-grid" style={{ marginTop: 12 }} role="radiogroup" aria-label="Size presets">
                {presets.map((p) => {
                  const blocked = presetFitsPool(p)
                  const selected = sizeMode === 'preset' && activePreset?.name === p.name
                  return (
                    <button
                      key={p.name}
                      type="button"
                      role="radio"
                      aria-checked={selected}
                      disabled={!!blocked}
                      className={`size-card${selected ? ' selected' : ''}`}
                      data-testid={`size-card-${p.name.toLowerCase()}`}
                      onClick={() => {
                        setSizeMode('preset')
                        setCpu(p.cpu)
                        setRam(p.ram)
                        setDisk(p.disk)
                      }}
                    >
                      <span className="sw-check" aria-hidden="true">
                        <Check size={13} strokeWidth={3} />
                      </span>
                      <b>{p.name}</b>
                      <span className="size-line">
                        <Cpu size={13} aria-hidden="true" /> {p.cpu}%
                      </span>
                      <span className="size-line">
                        <MemoryStick size={13} aria-hidden="true" /> {p.ram} MB
                      </span>
                      <span className="size-line">
                        <HardDrive size={13} aria-hidden="true" /> {p.disk} MB
                      </span>
                      {paid && <span className="size-line price">{eur(paidPriceCents(p.cpu, p.ram))} / month</span>}
                      {blocked && <span className="size-blocked">{blocked}</span>}
                    </button>
                  )
                })}
                <button
                  type="button"
                  role="radio"
                  aria-checked={sizeMode === 'custom'}
                  className={`size-card${sizeMode === 'custom' ? ' selected' : ''}`}
                  data-testid="size-card-custom"
                  onClick={() => setSizeMode('custom')}
                >
                  <span className="sw-check" aria-hidden="true">
                    <Check size={13} strokeWidth={3} />
                  </span>
                  <b>Custom</b>
                  <span className="size-line">Exact CPU, RAM and disk</span>
                  <span className="size-line">
                    now {cpu}% · {ram} MB · {disk} MB
                  </span>
                </button>
              </div>

              {sizeMode === 'custom' && (
                <div style={{ marginTop: 16, display: 'grid', gap: 14 }}>
                  <Field label="CPU %" error={show('cpu')}>
                    <span className="size-inputs">
                      <input
                        className="range"
                        type="range"
                        aria-label="CPU slider"
                        min={item?.mins.cpu ?? 1}
                        max={caps.cpu}
                        value={cpu}
                        onChange={(e) => setSize('cpu', Number(e.target.value))}
                      />
                      <input
                        className="input"
                        type="number"
                        aria-label="CPU %"
                        min={item?.mins.cpu ?? 1}
                        max={caps.cpu}
                        value={cpu}
                        onChange={(e) => setSize('cpu', Number(e.target.value))}
                      />
                    </span>
                  </Field>
                  <Field label="RAM MB" error={show('ram')}>
                    <span className="size-inputs">
                      <input
                        className="range"
                        type="range"
                        aria-label="RAM slider"
                        min={item?.mins.ram ?? 1}
                        max={caps.ram}
                        value={ram}
                        onChange={(e) => setSize('ram', Number(e.target.value))}
                      />
                      <input
                        className="input"
                        type="number"
                        aria-label="RAM MB"
                        min={item?.mins.ram ?? 1}
                        max={caps.ram}
                        value={ram}
                        onChange={(e) => setSize('ram', Number(e.target.value))}
                      />
                    </span>
                  </Field>
                  <Field label="Disk MB" error={show('disk')}>
                    <span className="size-inputs">
                      <input
                        className="range"
                        type="range"
                        aria-label="Disk slider"
                        min={item?.mins.disk ?? 1}
                        max={caps.disk}
                        value={disk}
                        onChange={(e) => setSize('disk', Number(e.target.value))}
                      />
                      <input
                        className="input"
                        type="number"
                        aria-label="Disk MB"
                        min={item?.mins.disk ?? 1}
                        max={caps.disk}
                        value={disk}
                        onChange={(e) => setSize('disk', Number(e.target.value))}
                      />
                    </span>
                  </Field>
                </div>
              )}
              {sizeMode === 'preset' && (show('cpu') || show('ram') || show('disk')) && (
                <p className="error-text" role="alert" style={{ marginTop: 10 }}>
                  {errors.cpu || errors.ram || errors.disk}
                </p>
              )}
            </div>
          )}

          {step === 4 && (
            <div>
              <h4 className="section-title">Name & review</h4>
              <div className="form-grid" style={{ marginTop: 12 }}>
                <Field label="Name" error={show('name')}>
                  <input
                    className="input"
                    value={name}
                    onChange={(e) => setName(e.target.value)}
                    placeholder="my-server"
                  />
                </Field>
              </div>
              {item?.kind === 'vm' && (
                <div className="form-grid" style={{ marginTop: 12 }}>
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
              )}
              <dl className="dl" style={{ marginTop: 16 }}>
                <dt>Software</dt>
                <dd>{item?.name ?? '—'}</dd>
                <dt>Region</dt>
                <dd>{region}</dd>
                <dt>Node</dt>
                <dd>{nodeLabel}</dd>
                <dt>Size</dt>
                <dd>
                  {cpu}% CPU · {ram} MB RAM · {disk} MB disk{activePreset && sizeMode === 'preset' ? ` (${activePreset.name})` : ''}
                </dd>
                <dt>Billing</dt>
                <dd>{paid ? `Paid · ${eur(paidPrice)} / month from Funds` : 'Free pool'}</dd>
              </dl>
              {item && <p className="sub" style={{ marginTop: 10 }}>{item.detail}</p>}
            </div>
          )}

          <div className="wz-nav">
            <button type="button" className="btn" disabled={step === 1} onClick={() => setStep((s) => Math.max(1, s - 1))}>
              <ArrowLeft size={15} aria-hidden="true" /> Back
            </button>
            {step < 4 ? (
              <button
                type="button"
                className="btn btn-primary"
                disabled={!stepValid(step)}
                onClick={() => setStep((s) => Math.min(4, s + 1))}
              >
                Continue <ArrowRight size={15} aria-hidden="true" />
              </button>
            ) : (
              <span className="sub">Review the summary, then create.</span>
            )}
          </div>
        </div>

        {summary}
      </div>
    </>
  )
}
