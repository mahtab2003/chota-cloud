import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { engineLabel, type Workload } from './api'
import { WorkloadsPage } from './App'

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
      return { ok: false, status: 404, json: async () => ({}) } as Response
    }),
  )
}

describe('WorkloadsPage VM template picker (Phase 4)', () => {
  beforeEach(stubFetch)
  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
  })

  it('shows the VM template picker for vm kind and applies template defaults', async () => {
    render(<WorkloadsPage workloads={[]} refresh={() => {}} suspended={false} />)
    expect(screen.queryByTestId('vm-template-picker')).toBeNull()
    fireEvent.change(screen.getByLabelText(/Kind/), { target: { value: 'vm' } })
    const picker = await screen.findByTestId('vm-template-picker')
    fireEvent.change(picker, { target: { value: 'debian-13' } })
    // Template info line names the node-side template VMID.
    expect(await screen.findByText(/template VMID/)).toBeTruthy()
    expect(screen.getByText('9001')).toBeTruthy()
    const ram = screen.getByLabelText(/RAM MB/) as HTMLInputElement
    expect(ram.value).toBe('512')
    const disk = screen.getByLabelText(/Disk MB/) as HTMLInputElement
    expect(disk.value).toBe('5120')
    // Cloud-init fields are part of the VM create flow.
    expect(screen.getByLabelText(/Cloud-init user/)).toBeTruthy()
    expect(screen.getByLabelText(/SSH public keys/)).toBeTruthy()
  })

  it('renders VM template + provider id + KVM badge on workload cards', async () => {
    const w = {
      id: 'w7', name: 'vm1', kind: 'vm', cpu_percent: 50, ram_mb: 512, disk_mb: 5120, state: 'running',
      driver: 'proxmox', provider_id: 'pveq:pve1:201', template_id: 'debian-13', ci_user: 'debian', created_at: '',
    } as Workload
    render(<WorkloadsPage workloads={[w]} refresh={() => {}} suspended={false} />)
    expect(await screen.findByText(/Template debian-13/)).toBeTruthy()
    expect(screen.getByText(/pveq:pve1:201/)).toBeTruthy()
    expect(screen.getByText('Proxmox KVM')).toBeTruthy()
    expect(screen.getByText(/cloud-init user debian/)).toBeTruthy()
  })
})
