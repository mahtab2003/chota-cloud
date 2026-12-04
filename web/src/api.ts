export interface Account {
  id: string
  username: string
  role: string
  discord_username?: string
  discord_linked: boolean
  created_at: string
}

export interface Pool {
  total_cpu_percent: number
  total_ram_mb: number
  total_disk_mb: number
  used_cpu_percent: number
  used_ram_mb: number
  used_disk_mb: number
  free_cpu_percent: number
  free_ram_mb: number
  free_disk_mb: number
  discord_bonus_ram_mb: number
}

export interface Suspension {
  id: string
  reason: string
  started_at: string
  ends_at: string
}

export interface Workload {
  id: string
  name: string
  kind: 'game' | 'container' | 'vm'
  cpu_percent: number
  ram_mb: number
  disk_mb: number
  state: string
  provider_id?: string
  /** Which provisioner created it: 'mock' | 'proxmox' | 'agent'. */
  driver?: string
  node_id?: string
  /** Phase 3: template provenance for game/app workloads. */
  template_id?: string
  image?: string
  ports?: number[]
  /** Phase 4: cloud-init identity for VMs (public material only —
   * the password is write-only and never returned by the API). */
  ci_user?: string
  ssh_keys?: string
  /** Phase 5: queue / limbo / runtime-hold read model. */
  last_activity_at?: string
  queued_at?: string
  queue_priority?: number
  queue_position?: number
  limbo_since?: string
  hibernated_at?: string
  hibernates_at?: string
  deletes_at?: string
  idle_seconds?: number
  runtime_hold?: boolean
  created_at: string
}

/** A game/app backup archive record (Phase 5). */
export interface BackupInfo {
  id: string
  workload_id: string
  name: string
  archive_ref: string
  size_bytes: number
  created_at: string
}

/** The account-wide Runtime clock (Phase 5, Plan v2 §9). */
export interface RuntimeStatus {
  balance_seconds: number
  balance_days: number
  burn_seconds_per_hour: number
  vps_workloads: number
  tier: string
  seconds_per_token: number
  lapsed_at?: string
  grace_ends_at?: string
  in_grace: boolean
  held_workloads: number
}

/** "3d 4h" / "5h 12m" / "42m" for a Runtime balance in seconds. */
export function formatRuntime(seconds: number): string {
  if (seconds <= 0) return '0m'
  const d = Math.floor(seconds / 86400)
  const h = Math.floor((seconds % 86400) / 3600)
  const m = Math.floor((seconds % 3600) / 60)
  if (d > 0) return `${d}d ${h}h`
  if (h > 0) return `${h}h ${m}m`
  return `${m}m`
}

/** Human label for the engine a workload runs on. Honest by kind:
 * a Proxmox VM is KVM, a Proxmox container is LXC, and anything on
 * the mock driver says so. */
export function engineLabel(w: Workload): string {
  if (w.driver === 'proxmox') return w.kind === 'vm' ? 'Proxmox KVM' : 'Proxmox LXC'
  if (w.driver === 'agent') return 'Docker agent'
  return 'Mock driver'
}

/** A game/app starter template (Phase 3 catalogue, served by the API). */
export interface TemplateInfo {
  id: string
  name: string
  description: string
  image: string
  container_ports: number[]
  env: Record<string, string>
  min_cpu_percent: number
  min_ram_mb: number
  min_disk_mb: number
  default_cpu_percent: number
  default_ram_mb: number
  default_disk_mb: number
}

/** A VM (KVM) template (Phase 4 catalogue, served by the API). The
 * template VMID is the operator-prepared template on the Proxmox
 * node; disk_mb is the template's own disk (clones cannot shrink). */
export interface VMTemplateInfo {
  id: string
  name: string
  description: string
  os_type: string
  template_vmid: number
  disk_mb: number
  min_cpu_percent: number
  min_ram_mb: number
  min_disk_mb: number
  default_cpu_percent: number
  default_ram_mb: number
  default_disk_mb: number
}

export interface NodeInfo {
  id: string
  name: string
  driver: string
  endpoint?: string
  pve_node?: string
  capacity_cpu_percent: number
  capacity_ram_mb: number
  capacity_disk_mb: number
  used_cpu_percent: number
  used_ram_mb: number
  used_disk_mb: number
  running_count: number
  status: 'online' | 'offline'
  last_heartbeat_at?: string
  created_at: string
}

export interface LedgerEntry {
  id: number
  currency: string
  amount: number
  reason: string
  created_at: string
}

export interface StandingEntry {
  id: number
  kind: string
  reason: string
  created_at: string
}

const TOKEN_KEY = 'scp_token'

export function getToken(): string | null {
  return localStorage.getItem(TOKEN_KEY)
}
export function setToken(t: string | null) {
  if (t) localStorage.setItem(TOKEN_KEY, t)
  else localStorage.removeItem(TOKEN_KEY)
}

async function req<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch(path, {
    method,
    headers: {
      'Content-Type': 'application/json',
      ...(getToken() ? { Authorization: `Bearer ${getToken()}` } : {}),
    },
    body: body !== undefined ? JSON.stringify(body) : undefined,
  })
  const data = (await res.json().catch(() => ({}))) as Record<string, unknown>
  if (!res.ok) {
    throw new Error((data.error as string) || `request failed (${res.status})`)
  }
  return data as T
}

export const api = {
  register: (username: string, password: string) =>
    req<{ token: string; account: Account }>('POST', '/api/auth/register', { username, password }),
  login: (username: string, password: string) =>
    req<{ token: string; account: Account }>('POST', '/api/auth/login', { username, password }),
  logout: () => req('POST', '/api/auth/logout'),
  me: () => req<Account>('GET', '/api/accounts/me'),
  pool: () => req<{ pool: Pool; suspension: Suspension | null; runtime: RuntimeStatus }>('GET', '/api/pool'),
  runtime: () => req<RuntimeStatus>('GET', '/api/runtime'),
  topUpRuntime: (tokens: number, idempotency_key: string) =>
    req<{ runtime: RuntimeStatus; idempotent_replay: boolean }>('POST', '/api/runtime/topup', { tokens, idempotency_key }),
  queue: () => req<{ queue: Workload[] }>('GET', '/api/queue'),
  pingActivity: (id: string) => req<Workload>('POST', `/api/workloads/${id}/activity`),
  backups: (id: string) => req<{ backups: BackupInfo[]; slots: number }>('GET', `/api/workloads/${id}/backups`),
  createBackup: (id: string, name: string) => req<BackupInfo>('POST', `/api/workloads/${id}/backups`, { name }),
  restoreBackup: (id: string, backupId: string) => req<Workload>('POST', `/api/workloads/${id}/backups/${backupId}/restore`),
  deleteBackup: (id: string, backupId: string) => req('DELETE', `/api/workloads/${id}/backups/${backupId}`),
  linkDiscord: (discord_username: string) =>
    req<Account>('POST', '/api/accounts/me/discord/link', { discord_username }),
  unlinkDiscord: () => req<Account>('POST', '/api/accounts/me/discord/unlink'),
  workloads: () => req<{ workloads: Workload[] }>('GET', '/api/workloads'),
  templates: () => req<{ templates: TemplateInfo[] }>('GET', '/api/templates'),
  vmTemplates: () => req<{ vm_templates: VMTemplateInfo[] }>('GET', '/api/vm-templates'),
  createWorkload: (b: { name: string; kind: string; cpu_percent: number; ram_mb: number; disk_mb: number; driver?: string; template_id?: string; ci_user?: string; ci_password?: string; ssh_keys?: string }) =>
    req<Workload>('POST', '/api/workloads', b),
  nodes: () => req<{ nodes: NodeInfo[] }>('GET', '/api/admin/nodes'),
  startWorkload: (id: string) => req<Workload>('POST', `/api/workloads/${id}/start`),
  stopWorkload: (id: string) => req<Workload>('POST', `/api/workloads/${id}/stop`),
  deleteWorkload: (id: string) => req('DELETE', `/api/workloads/${id}`),
  wallet: () => req<{ balances: Record<string, number>; entries: LedgerEntry[] }>('GET', '/api/wallet'),
  standing: () => req<{ standing: StandingEntry[]; active_suspension: Suspension | null }>('GET', '/api/standing'),
  audit: () => req<{ audit: { id: number; action: string; detail: string; created_at: string }[] }>('GET', '/api/audit'),
}
