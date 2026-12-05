import { cleanup, fireEvent, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { engineLabel, type Workload } from './api'
import WorkloadCreatePage from './pages/workloads/Create'
import WorkloadDetailPage from './pages/workloads/Detail'
import { baseApp, renderPage } from './test-utils'

// Ported to the redesign: the VM template picker lives on the create
// page (/workloads/new); template/provider/cloud-init provenance
// lives on the detail page (/workloads/:id) as definition-list rows
// instead of one card line — same facts, new layout.

describe('engineLabel (Phase 4)', () => {
  const base = { id: 'w1', name: 'vm', kind: 'vm', cpu_percent: 50, ram_mb: 512, disk_mb: 5120, state: 'stopped', created_at: '' } as Workload
  it('labels Proxmox VMs as Proxmox KVM (not LXC)', () => {
    expect(engineLabel({ ...base, driver: 'proxmox', provider_id: 'pveq:pve1:200' })).toBe('Proxmox KVM')
  })
  it('labels mock VMs honestly as Mock driver', () => {
    expect(engineLabel({ ...base, driver: 'mock', provider_id: 'mock-vm-1' })).toBe('Mock driver')
  })
})

const VM_TEMPLATES = {
  vm_templates: [
    {
      id: 'debian-13', name: 'Debian 13', description: 'Debian 13 cloud image', os_type: 'l26',
      template_vmid: 9001, disk_mb: 5120,
      min_cpu_percent: 25, min_ram_mb: 256, min_disk_mb: 5120,
      default_cpu_percent: 50, default_ram_mb: 512, default_disk_mb: 5120,
    },
    {
      id: 'ubuntu-24-04', name: 'Ubuntu 24.04 LTS', description: 'Ubuntu cloud image', os_type: 'l26',
      template_vmid: 9002, disk_mb: 5120,
      min_cpu_percent: 50, min_ram_mb: 512, min_disk_mb: 5120,
      default_cpu_percent: 50, default_ram_mb: 512, default_disk_mb: 5120,
    },
  ],
}

const POOL = {
  total_cpu_percent: 100, total_ram_mb: 1024, total_disk_mb: 10240,
  used_cpu_percent: 0, used_ram_mb: 0, used_disk_mb: 0,
  free_cpu_percent: 100, free_ram_mb: 1024, free_disk_mb: 10240, discord_bonus_ram_mb: 0,
}

function stubFetch() {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string) => {
      if (url === '/api/vm-templates') {
        return { ok: true, status: 200, json: async () => VM_TEMPLATES } as Response
      }
      if (url === '/api/templates') {
        return { ok: true, status: 200, json: async () => ({ templates: [] }) } as Response
      }
      if (url.endsWith('/backups')) return { ok: true, status: 200, json: async () => ({ backups: [], slots: 5 }) } as Response
      if (url.endsWith('/snapshots')) return { ok: true, status: 200, json: async () => ({ snapshots: [], price_cents_per_month: 50 }) } as Response
      return { ok: false, status: 404, json: async () => ({}) } as Response
    }),
  )
}

describe('WorkloadCreatePage VM template picker (Phase 4)', () => {
  beforeEach(stubFetch)
  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
  })

  it('shows the VM template picker for vm kind and applies template defaults', async () => {
    renderPage(<WorkloadCreatePage />)
    // No VM flow (and no cloud-init fields) before a VM is picked.
    expect(screen.queryByLabelText(/Cloud-init user/)).toBeNull()
    // Altare wizard: the VM template is a software card on step 1.
    fireEvent.click(await screen.findByTestId('software-card-vm:debian-13'))
    // Template info names the node-side template VMID.
    expect((await screen.findAllByText(/template VMID/)).length).toBeGreaterThan(0)
    expect((await screen.findAllByText(/9001/)).length).toBeGreaterThan(0)
    // Resources (step 3): Custom size fields carry the template defaults.
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))
    fireEvent.click(screen.getByTestId('size-card-custom'))
    const ram = screen.getByLabelText(/RAM MB/) as HTMLInputElement
    expect(ram.value).toBe('512')
    const disk = screen.getByLabelText(/Disk MB/) as HTMLInputElement
    expect(disk.value).toBe('5120')
    // Cloud-init fields are part of the VM create flow (step 4).
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))
    expect(screen.getByLabelText(/Cloud-init user/)).toBeTruthy()
    expect(screen.getByLabelText(/SSH public keys/)).toBeTruthy()
  })
})

describe('WorkloadDetailPage VM provenance (Phase 4)', () => {
  beforeEach(stubFetch)
  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
  })

  it('shows VM template, provider id, KVM badge and cloud-init user', async () => {
    const w = {
      id: 'w7', name: 'vm1', kind: 'vm', cpu_percent: 50, ram_mb: 512, disk_mb: 5120, state: 'running',
      driver: 'proxmox', provider_id: 'pveq:pve1:201', template_id: 'debian-13', ci_user: 'debian', created_at: '',
    } as Workload
    renderPage(<WorkloadDetailPage />, {
      app: { ...baseApp(), workloads: [w], pool: POOL },
      route: '/workloads/w7',
      path: '/workloads/:id',
    })
    expect(await screen.findByText('debian-13')).toBeTruthy()
    expect(screen.getByText('pveq:pve1:201')).toBeTruthy()
    expect(screen.getAllByText('Proxmox KVM').length).toBeGreaterThan(0)
    expect(screen.getByText('debian')).toBeTruthy()
  })
})
