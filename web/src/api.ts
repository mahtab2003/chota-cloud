export interface Account {
  id: string
  username: string
  role: string
  discord_username?: string
  discord_linked: boolean
  /** Phase 6: real membership tier + enforcement review state. */
  tier?: string
  membership_source?: string
  membership_ends_at?: string
  membership_auto_renew?: boolean
  review_state?: string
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
  /** Phase 6: where the total comes from. */
  store_cpu_percent?: number
  store_ram_mb?: number
  store_disk_mb?: number
  tier_cpu_percent?: number
  tier_ram_mb?: number
  tier_disk_mb?: number
}

export interface Suspension {
  id: string
  reason: string
  started_at: string
  ends_at: string
  /** Phase 6: enforcement ladder level (1 = 1 hour, 2 = 24 hours,
   * 3 = account review, 4 = termination). */
  level?: number
}

/** Phase 6: real membership state (Plan v2 §11, §14). */
export interface MembershipStatus {
  tier: string
  source?: string
  starts_at?: string
  ends_at?: string
  auto_renew: boolean
  days_left: number
  price_plus_tokens: number
  price_premium_tokens: number
  review_state?: string
}

/** Phase 6: one Resource Store catalogue row (Plan v2 §11). */
export interface StoreItem {
  id: string
  name: string
  cpu_percent: number
  ram_mb: number
  disk_mb: number
  base_price_credits: number
  cap_purchases: number
  purchased: number
  current_price_credits: number
  next_price_credits: number
  at_cap: boolean
  /** Hardening: admin catalogue rows carry the enabled flag. */
  enabled?: boolean
}

export interface StorePurchase {
  id: string
  item_id: string
  step: number
  price_credits: number
  created_at: string
}

/** Phase 6: one claim-centre claim (daily, link, boost, invite…). */
export interface Claim {
  id: string
  type: string
  provider_ref?: string
  currency: string
  amount: number
  state: string
  detail?: string
  created_at: string
}

export interface DailyClaimResult {
  amount: number
  bonus: number
  streak: number
  claim_id: string
}

export interface Invite {
  id: string
  inviter_id: string
  invited_id: string
  state: string
  created_at: string
  paid_at?: string
}

/** Phase 6: the claim centre read model (Plan v2 §12). */
export interface ClaimCentreState {
  discord_linked: boolean
  daily_claimed_today: boolean
  daily_streak: number
  links_today: number
  links_cap: number
  link_reward_tokens: number
  boosts_active: number
  boost_tokens: number
  invites_pending: number
  invites_paid: number
  claims: Claim[]
}

/** Phase 6: an ad-banner slot rendered from panel config (Plan v2
 * §12). The provider is a FAKE house-ads provider until the owner
 * supplies a real ad network. */
export interface BannerSlot {
  slot: string
  provider: string
  headline: string
  body: string
  label: string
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
  /** Design4: Proxmox vztmpl ref for containers created from an OS template. */
  lxc_template?: string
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
  /** Phase 7: paid dedicated workloads (Plan v2 §12 rail 3) —
   * billed monthly from Funds, exempt from pool/Runtime/queue/
   * limbo. billing_state: active | past_due | cancelled. */
  paid?: boolean
  price_cents?: number
  billing_state?: string
  next_charge_at?: string
  past_due_since?: string
  created_at: string
}

/** Phase 7: one provider payment (Funds top-up checkout). */
export interface PaymentInfo {
  id: string
  provider: string
  provider_ref: string
  provider_payment_id?: string
  kind: string
  amount_cents: number
  state: string // pending | paid | failed | cancelled | refunded
  refund_blocked_reason?: string
  created_at: string
  paid_at?: string
  refunded_at?: string
}

/** Phase 7: one paid VPS snapshot (Plan v2 §4 add-on). */
export interface SnapshotInfo {
  id: string
  workload_id: string
  name: string
  provider_ref: string
  price_cents: number
  next_charge_at?: string
  created_at: string
}

/** Phase 7: the money read model (GET /api/money) — the same
 * constants the API charges with, plus the provider's FAKE warning. */
export interface MoneyConfig {
  provider: string
  fake_provider: boolean
  warning: string
  topup_packs_cents: number[]
  paid_cpu_cents_per_thread_month: number
  paid_ram_cents_per_gb_month: number
  paid_min_cents_month: number
  paid_storage_included_mb: number
  paid_period_days: number
  paid_past_due_grace_days: number
  snapshot_price_cents: number
  snapshot_period_days: number
}

/** The paid-builder price, mirroring the API's formula exactly
 * (Plan v2 §12 rail 3): EUR 1 per CPU thread (ceil of cpu%/100) +
 * EUR 1 per GB RAM (ceil), floored at EUR 2/month. The API is the
 * source of truth at create time; this is for the live quote. */
export function paidPriceCents(cpuPercent: number, ramMB: number): number {
  const threads = Math.max(1, Math.ceil(cpuPercent / 100))
  const ramGB = Math.max(1, Math.ceil(ramMB / 1024))
  return Math.max(200, threads * 100 + ramGB * 100)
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
  /** Altare pass: wizard category (games | languages | databases). */
  category?: string
  /** Hardening: admin catalogue rows carry the enabled flag. */
  enabled?: boolean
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
  /** Altare pass: wizard category (always machines). */
  category?: string
  /** Hardening: admin catalogue rows carry the enabled flag. */
  enabled?: boolean
}

/** A sandbox OS template (Design4 catalogue, served by the API).
 * Each entry is one operating system for containers, with the image
 * reference for both engine paths: `lxc_template` is the Proxmox
 * vztmpl file the LXC driver passes as ostemplate; `docker_image`
 * is the equivalent OCI image ref recorded on the workload. */
export interface OSTemplateInfo {
  id: string
  name: string
  description: string
  family: string
  lxc_template: string
  docker_image: string
  min_cpu_percent: number
  min_ram_mb: number
  min_disk_mb: number
  default_cpu_percent: number
  default_ram_mb: number
  default_disk_mb: number
  /** Wizard category (always sandboxes). */
  category?: string
  /** Hardening: admin catalogue rows carry the enabled flag. */
  enabled?: boolean
}

/** Altare pass: a node as the create wizard may see it — registry
 * facts only, never endpoints or secrets. */
export interface PublicNode {
  id: string
  name: string
  driver: string
  status: string
  location: string
}

export interface EnforcedLimits {
  cpu_percent: number
  ram_mb: number
  disk_mb: number
  swap_mb: number
  pids_limit: number
}

/** Altare pass: GET /api/platform — wizard + list-header facts. */
export interface PlatformInfo {
  strict_enabled: boolean
  default_region: string
  max_workloads_per_account: number
  lxc_caps: EnforcedLimits
  docker_caps: EnforcedLimits
  nodes: PublicNode[]
}

/** Altare pass: GET /api/workloads/{id}/limits — reserved vs the
 * engine's live read-back. */
export interface WorkloadLimitsView {
  workload_id: string
  strict: boolean
  dedicated: boolean
  reserved: EnforcedLimits
  enforced?: EnforcedLimits
  enforced_note?: string
}

/** Phase 8: a support ticket (thread header). Attachments are out
 * of scope; appeals link a standing entry by id. */
export interface TicketInfo {
  id: string
  owner_username?: string
  subject: string
  category: string // general | billing | technical | suspension_appeal | other
  status: string // open | awaiting_staff | awaiting_user | resolved | closed
  /** Hardening: staff-set priority (low | normal | high | urgent). */
  priority?: string
  standing_entry_id?: number
  message_count: number
  unread_count: number
  created_at: string
  updated_at: string
}

export interface TicketMessage {
  id: number
  author_role: string // user | admin
  author_username?: string
  body: string
  created_at: string
}

/** Phase 8: one row of the admin console's account overview — the
 * same Pool read model the user sees, plus balances and state. */
export interface AdminAccountRow {
  id: string
  username: string
  role: string
  tier: string
  review_state?: string
  discord_linked: boolean
  pool: Pool
  balances: Record<string, number>
  suspended: boolean
  suspension_level?: number
  suspension_ends_at?: string
  workloads: number
  open_tickets: number
  created_at: string
}

export interface PlatformStats {
  accounts: number
  admins: number
  suspended_accounts: number
  open_tickets: number
  workloads_by_kind: Record<string, number>
  workloads_by_state: Record<string, number>
  nodes_total: number
  nodes_online: number
  ledger_totals: Record<string, number>
  ledger_entries: number
}

export interface AdminAuditEntry {
  id: number
  account_id: string
  username?: string
  actor_id: string
  action: string
  detail: string
  created_at: string
}

/** Phase 8: the PUBLIC status read model — aggregates only. */
export interface StatusInfo {
  status: string
  time: string
  nodes_total: number
  nodes_online: number
  nodes_by_driver: Record<string, number>
  workloads_total: number
  workloads_running: number
  workloads_by_state: Record<string, number>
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
  /** Altare pass: region label shown by the create wizard. */
  location?: string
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

/** Hardening: one entry of the admin configuration catalogue.
 * `value` is always a string; for kind "json" it is a JSON array
 * string such as "[100,500,1000]". */
export interface ConfigEntryInfo {
  key: string
  kind: 'int' | 'json'
  default: string
  min?: number
  max?: number
  description: string
  value: string
  source: 'default' | 'admin'
  updated_by?: string
  updated_at?: string
}

/** Hardening: a role entry with its capability list. */
export interface RoleInfo {
  name: string
  description: string
  caps: string[]
  builtin: boolean
  created_at?: string
  updated_at?: string
}

/** Hardening: a sponsored-link provider entry. The secret is NEVER
 * returned by the API; on edit an empty secret means "keep". */
export interface LinkProviderInfo {
  id: string
  name: string
  type: 'fake' | 'signed'
  payout_tokens: number
  daily_cap: number
  enabled: boolean
  config?: string
  created_at?: string
  updated_at?: string
}

/** Hardening: one fraud-review row. */
export interface FraudRow {
  account_id: string
  username: string
  role: string
  review_state?: string
  alt_signal?: string
  reg_ip?: string
  last_ip?: string
  fingerprint?: string
  fraud_signals: number
  shared_ip_peers: number
}

/** Hardening: token-to-credit conversion read model + result. */
export interface ConvertInfo {
  ratio: number
  tokens_balance: number
  max_convertible_tokens: number
}
export interface ConvertResult {
  tokens_spent: number
  credits_gained: number
  ratio: number
  replayed: boolean
}

/** Hardening: a freshly minted single-use claim link. */
export interface MintedLink {
  token: string
  url: string
  provider_id: string
  reward_tokens: number
  expires_at: string
}

/** A server-paginated list envelope: the windowed rows plus the
 * total the pager controls are driven by. */
export interface Page<T> {
  items: T[]
  total: number
  page: number
  page_size: number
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
  workloadsPaged: (page: number, pageSize: number) =>
    req<{ workloads: Workload[]; total: number; page: number; page_size: number }>(
      'GET',
      `/api/workloads?page=${page}&page_size=${pageSize}`,
    ).then((r) => ({ items: r.workloads, total: r.total, page: r.page, page_size: r.page_size })),
  updateWorkload: (id: string, b: { name?: string; cpu_percent?: number; ram_mb?: number; disk_mb?: number }) =>
    req<Workload>('PUT', `/api/workloads/${id}`, b),
  templates: () => req<{ templates: TemplateInfo[] }>('GET', '/api/templates'),
  vmTemplates: () => req<{ vm_templates: VMTemplateInfo[] }>('GET', '/api/vm-templates'),
  osTemplates: () => req<{ os_templates: OSTemplateInfo[] }>('GET', '/api/os-templates'),
  createWorkload: (b: { name: string; kind: string; cpu_percent: number; ram_mb: number; disk_mb: number; driver?: string; template_id?: string; ci_user?: string; ci_password?: string; ssh_keys?: string; paid?: boolean; node_id?: string }) =>
    req<Workload>('POST', '/api/workloads', b),
  platform: () => req<PlatformInfo>('GET', '/api/platform'),
  workloadLimits: (id: string) => req<WorkloadLimitsView>('GET', `/api/workloads/${id}/limits`),
  nodes: () => req<{ nodes: NodeInfo[] }>('GET', '/api/admin/nodes'),
  nodesPaged: (page: number, pageSize: number) =>
    req<{ nodes: NodeInfo[]; total: number; page: number; page_size: number }>(
      'GET',
      `/api/admin/nodes?page=${page}&page_size=${pageSize}`,
    ).then((r) => ({ items: r.nodes, total: r.total, page: r.page, page_size: r.page_size })),
  logs: (id: string, tail = 100) => req<{ logs: string }>('GET', `/api/workloads/${id}/logs?tail=${tail}`),
  startWorkload: (id: string) => req<Workload>('POST', `/api/workloads/${id}/start`),
  stopWorkload: (id: string) => req<Workload>('POST', `/api/workloads/${id}/stop`),
  deleteWorkload: (id: string) => req('DELETE', `/api/workloads/${id}`),
  wallet: () => req<{ balances: Record<string, number>; entries: LedgerEntry[] }>('GET', '/api/wallet'),
  walletPaged: (page: number, pageSize: number) =>
    req<{ balances: Record<string, number>; entries: LedgerEntry[]; total: number; page: number; page_size: number }>(
      'GET',
      `/api/wallet?page=${page}&page_size=${pageSize}`,
    ),
  standing: () => req<{ standing: StandingEntry[]; active_suspension: Suspension | null }>('GET', '/api/standing'),
  audit: () => req<{ audit: { id: number; action: string; detail: string; created_at: string }[] }>('GET', '/api/audit'),
  auditPaged: (page: number, pageSize: number) =>
    req<{ audit: { id: number; action: string; detail: string; created_at: string }[]; total: number; page: number; page_size: number }>(
      'GET',
      `/api/audit?page=${page}&page_size=${pageSize}`,
    ).then((r) => ({ items: r.audit, total: r.total, page: r.page, page_size: r.page_size })),

  // Phase 6 — memberships, Resource Store, claim centre, banners.
  membership: () => req<MembershipStatus>('GET', '/api/membership'),
  membershipBuy: (tier: string, auto_renew: boolean, idempotency_key: string) =>
    req<{ membership: MembershipStatus; idempotent_replay: boolean }>('POST', '/api/membership/buy', { tier, auto_renew, idempotency_key }),
  membershipAutoRenew: (enabled: boolean) =>
    req<MembershipStatus>('POST', '/api/membership/auto-renew', { enabled }),
  membershipCheckout: (tier: string) =>
    req<{ checkout_ref: string; amount_eur_cents: number; provider: string; warning: string }>('POST', '/api/membership/checkout', { tier }),
  store: () => req<{ items: StoreItem[]; history: StorePurchase[]; pool: Pool }>('GET', '/api/store'),
  storePaged: (page: number, pageSize: number) =>
    req<{ items: StoreItem[]; history: StorePurchase[]; pool: Pool; total: number; page: number; page_size: number }>(
      'GET',
      `/api/store?page=${page}&page_size=${pageSize}`,
    ),
  storeBuy: (item_id: string, idempotency_key: string) =>
    req<{ purchase: StorePurchase; idempotent_replay: boolean }>('POST', '/api/store/buy', { item_id, idempotency_key }),
  claims: () => req<ClaimCentreState>('GET', '/api/claims'),
  claimsPaged: (page: number, pageSize: number) =>
    req<{ state: ClaimCentreState; claims: Claim[]; total: number; page: number; page_size: number }>(
      'GET',
      `/api/claims?page=${page}&page_size=${pageSize}`,
    ),
  claimOffers: () => req<{ offers: LinkProviderInfo[] }>('GET', '/api/claims/offers'),
  mintLink: (provider_id: string) => req<MintedLink>('POST', '/api/claims/link/mint', { provider_id }),
  convertInfo: () => req<ConvertInfo>('GET', '/api/wallet/convert'),
  convert: (tokens: number, idempotency_key: string) =>
    req<ConvertResult>('POST', '/api/wallet/convert', { tokens, idempotency_key }),
  claimDaily: () => req<{ daily: DailyClaimResult; idempotent_replay: boolean }>('POST', '/api/claims/daily'),
  // Legacy /claims/link/start + complete were replaced by the
  // offers + mint flow (claimOffers / mintLink above) in hardening.
  inviteCreate: (username: string) => req<Invite>('POST', '/api/claims/invite', { username }),
  banners: () => req<{ banners: BannerSlot[] }>('GET', '/api/banners'),

  // Phase 7 — money: Funds top-up, paid workloads, paid snapshots.
  money: () => req<MoneyConfig>('GET', '/api/money'),
  payments: () => req<{ payments: PaymentInfo[] }>('GET', '/api/payments'),
  topupFunds: (amount_cents: number) =>
    req<{ payment: PaymentInfo; warning: string }>('POST', '/api/wallet/topup', { amount_cents }),
  cancelWorkload: (id: string) => req<Workload>('POST', `/api/workloads/${id}/cancel`),
  snapshots: (id: string) => req<{ snapshots: SnapshotInfo[]; price_cents_per_month: number }>('GET', `/api/workloads/${id}/snapshots`),
  createSnapshot: (id: string, name: string, idempotency_key: string) =>
    req<{ snapshot: SnapshotInfo; idempotent_replay: boolean }>('POST', `/api/workloads/${id}/snapshots`, { name, idempotency_key }),
  restoreSnapshot: (id: string, snapId: string) => req<SnapshotInfo>('POST', `/api/workloads/${id}/snapshots/${snapId}/restore`),
  deleteSnapshot: (id: string, snapId: string) => req('DELETE', `/api/workloads/${id}/snapshots/${snapId}`),

  // Phase 8 — support tickets, admin console, public status.
  tickets: () => req<{ tickets: TicketInfo[]; unread_total: number }>('GET', '/api/tickets'),
  ticketsPaged: (page: number, pageSize: number) =>
    req<{ tickets: TicketInfo[]; unread_total: number; total: number; page: number; page_size: number }>(
      'GET',
      `/api/tickets?page=${page}&page_size=${pageSize}`,
    ).then((r) => ({ items: r.tickets, total: r.total, page: r.page, page_size: r.page_size, unread_total: r.unread_total })),
  ticket: (id: string) => req<{ ticket: TicketInfo; messages: TicketMessage[] }>('GET', `/api/tickets/${id}`),
  createTicket: (b: { subject: string; category: string; standing_entry_id?: number; body: string }) =>
    req<TicketInfo>('POST', '/api/tickets', b),
  replyTicket: (id: string, body: string) =>
    req<{ ticket: TicketInfo; message: TicketMessage }>('POST', `/api/tickets/${id}/reply`, { body }),
  ticketStatus: (id: string, status: string) => req<TicketInfo>('POST', `/api/tickets/${id}/status`, { status }),
  ticketsUnread: () => req<{ unread: number }>('GET', '/api/tickets/unread'),
  ticketPriority: (id: string, priority: string) => req<TicketInfo>('POST', `/api/tickets/${id}/priority`, { priority }),
  adminDeleteTicket: (id: string) => req('DELETE', `/api/admin/tickets/${id}`),
  adminTickets: (status?: string, page?: number, pageSize?: number) => {
    const q = new URLSearchParams()
    if (status) q.set('status', status)
    if (page !== undefined) {
      q.set('page', String(page))
      q.set('page_size', String(pageSize ?? 10))
    }
    const s = q.toString()
    return req<{ tickets: TicketInfo[]; total?: number; page?: number; page_size?: number }>(
      'GET',
      `/api/admin/tickets${s ? `?${s}` : ''}`,
    )
  },
  adminOverview: () => req<{ stats: PlatformStats; accounts: AdminAccountRow[] }>('GET', '/api/admin/overview'),
  adminOverviewPaged: (page: number, pageSize: number) =>
    req<{ stats: PlatformStats; accounts: AdminAccountRow[]; total: number; page: number; page_size: number }>(
      'GET',
      `/api/admin/overview?page=${page}&page_size=${pageSize}`,
    ),
  adminAudit: (params: { account?: string; action?: string; from?: string; to?: string; page?: number; page_size?: number }) => {
    const q = new URLSearchParams()
    for (const [k, v] of Object.entries(params)) if (v) q.set(k, String(v))
    const s = q.toString()
    return req<{ audit: AdminAuditEntry[]; total?: number; page?: number; page_size?: number }>(
      'GET',
      `/api/admin/audit${s ? `?${s}` : ''}`,
    )
  },
  adminGrant: (b: { username: string; currency: string; amount: number; reason: string; idempotency_key: string }) =>
    req<{ entry: LedgerEntry; idempotent_replay: boolean }>('POST', '/api/admin/ledger/grant', b),
  adminFlag: (id: string, reason: string) => req<Suspension>('POST', `/api/admin/accounts/${id}/flag`, { reason }),
  adminLift: (id: string) => req<Account>('POST', `/api/admin/accounts/${id}/lift`),
  adminReview: (id: string, action: string) => req<Account>('POST', `/api/admin/accounts/${id}/review`, { action }),
  status: () => req<StatusInfo>('GET', '/api/status'),

  // Hardening — entry-based admin: config, roles, providers, store
  // items, template catalogues, accounts, nodes, fraud review.
  adminConfig: () => req<{ config: ConfigEntryInfo[] }>('GET', '/api/admin/config'),
  setConfig: (key: string, value: string) => req<ConfigEntryInfo>('PUT', `/api/admin/config/${key}`, { value }),
  adminRoles: () => req<{ roles: RoleInfo[]; capabilities: string[] }>('GET', '/api/admin/roles'),
  createRole: (b: { name: string; description: string; caps: string[] }) => req<RoleInfo>('POST', '/api/admin/roles', b),
  updateRole: (name: string, b: { description: string; caps: string[] }) =>
    req<RoleInfo>('PUT', `/api/admin/roles/${name}`, b),
  deleteRole: (name: string) => req('DELETE', `/api/admin/roles/${name}`),
  adminProviders: () => req<{ providers: LinkProviderInfo[] }>('GET', '/api/admin/providers'),
  createProvider: (b: {
    id: string; name: string; type: string; payout_tokens: number; daily_cap: number; enabled: boolean; secret: string; config: string
  }) => req<LinkProviderInfo>('POST', '/api/admin/providers', b),
  updateProvider: (
    id: string,
    b: { id: string; name: string; type: string; payout_tokens: number; daily_cap: number; enabled: boolean; secret: string; config: string },
  ) => req<LinkProviderInfo>('PUT', `/api/admin/providers/${id}`, b),
  deleteProvider: (id: string) => req('DELETE', `/api/admin/providers/${id}`),
  adminStoreItems: () => req<{ items: StoreItem[] }>('GET', '/api/admin/store-items'),
  createStoreItem: (b: {
    id: string; name: string; cpu_percent: number; ram_mb: number; disk_mb: number; base_price_credits: number; cap_purchases: number; enabled: boolean
  }) => req<StoreItem>('POST', '/api/admin/store-items', b),
  updateStoreItem: (
    id: string,
    b: { id: string; name: string; cpu_percent: number; ram_mb: number; disk_mb: number; base_price_credits: number; cap_purchases: number; enabled: boolean },
  ) => req<StoreItem>('PUT', `/api/admin/store-items/${id}`, b),
  deleteStoreItem: (id: string) => req('DELETE', `/api/admin/store-items/${id}`),
  adminTemplates: () => req<{ templates: TemplateInfo[] }>('GET', '/api/admin/templates'),
  createTemplate: (b: TemplateInfo) => req('POST', '/api/admin/templates', b),
  updateTemplate: (id: string, b: TemplateInfo) => req('PUT', `/api/admin/templates/${id}`, b),
  deleteTemplate: (id: string) => req('DELETE', `/api/admin/templates/${id}`),
  adminVMTemplates: () => req<{ vm_templates: VMTemplateInfo[] }>('GET', '/api/admin/vm-templates'),
  createVMTemplate: (b: VMTemplateInfo) => req('POST', '/api/admin/vm-templates', b),
  updateVMTemplate: (id: string, b: VMTemplateInfo) => req('PUT', `/api/admin/vm-templates/${id}`, b),
  deleteVMTemplate: (id: string) => req('DELETE', `/api/admin/vm-templates/${id}`),
  adminOSTemplates: () => req<{ os_templates: OSTemplateInfo[] }>('GET', '/api/admin/os-templates'),
  createOSTemplate: (b: OSTemplateInfo) => req('POST', '/api/admin/os-templates', b),
  updateOSTemplate: (id: string, b: OSTemplateInfo) => req('PUT', `/api/admin/os-templates/${id}`, b),
  deleteOSTemplate: (id: string) => req('DELETE', `/api/admin/os-templates/${id}`),
  adminCreateAccount: (b: { username: string; password: string; role: string }) =>
    req<Account>('POST', '/api/admin/accounts', b),
  adminSetAccountRole: (id: string, role: string) => req<Account>('PUT', `/api/admin/accounts/${id}/role`, { role }),
  adminDeleteAccount: (id: string) => req('DELETE', `/api/admin/accounts/${id}`),
  adminUpdateNode: (
    id: string,
    b: { name: string; endpoint: string; pve_node: string; capacity_cpu_percent: number; capacity_ram_mb: number; capacity_disk_mb: number; location?: string },
  ) => req<NodeInfo>('PUT', `/api/admin/nodes/${id}`, b),
  adminDeleteNode: (id: string) => req('DELETE', `/api/admin/nodes/${id}`),
  adminFraud: () => req<{ fraud: FraudRow[] }>('GET', '/api/admin/fraud'),
}
