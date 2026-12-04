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
  pool: () => req<{ pool: Pool; suspension: Suspension | null }>('GET', '/api/pool'),
  linkDiscord: (discord_username: string) =>
    req<Account>('POST', '/api/accounts/me/discord/link', { discord_username }),
  unlinkDiscord: () => req<Account>('POST', '/api/accounts/me/discord/unlink'),
  workloads: () => req<{ workloads: Workload[] }>('GET', '/api/workloads'),
  createWorkload: (b: { name: string; kind: string; cpu_percent: number; ram_mb: number; disk_mb: number }) =>
    req<Workload>('POST', '/api/workloads', b),
  startWorkload: (id: string) => req<Workload>('POST', `/api/workloads/${id}/start`),
  stopWorkload: (id: string) => req<Workload>('POST', `/api/workloads/${id}/stop`),
  deleteWorkload: (id: string) => req('DELETE', `/api/workloads/${id}`),
  wallet: () => req<{ balances: Record<string, number>; entries: LedgerEntry[] }>('GET', '/api/wallet'),
  standing: () => req<{ standing: StandingEntry[]; active_suspension: Suspension | null }>('GET', '/api/standing'),
  audit: () => req<{ audit: { id: number; action: string; detail: string; created_at: string }[] }>('GET', '/api/audit'),
}
