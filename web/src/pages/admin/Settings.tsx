import { useEffect, useState } from 'react'
import { api, formatRuntime, type ClaimCentreState, type MembershipStatus, type MoneyConfig, type RuntimeStatus, type StoreItem } from '../../api'
import { LoadingState, PageHeader, eur } from '../../app/ui'
import { ConfigNotice, EntryGroup, type ConfigEntry } from './shells'

/** Platform settings (owner structure, 2026-12-05): an ENTRY-LIST
 * EDITOR for brand, starter pool, prices, caps and thresholds.
 * Values are read live from today's endpoints (/api/money,
 * /api/membership, /api/store, /api/claims, /api/runtime); entries
 * with no read API yet say so in their Source. Editing is disabled
 * until the hardening phase's configuration API — never fake-saved. */
export default function AdminSettingsPage() {
  const [money, setMoney] = useState<MoneyConfig | null>(null)
  const [membership, setMembership] = useState<MembershipStatus | null>(null)
  const [storeItems, setStoreItems] = useState<StoreItem[]>([])
  const [claims, setClaims] = useState<ClaimCentreState | null>(null)
  const [runtime, setRuntime] = useState<RuntimeStatus | null>(null)
  const [loaded, setLoaded] = useState(false)

  useEffect(() => {
    Promise.allSettled([
      api.money().then(setMoney),
      api.membership().then(setMembership),
      api.store().then((r) => setStoreItems(r.items)),
      api.claims().then(setClaims),
      api.runtime().then(setRuntime),
    ]).finally(() => setLoaded(true))
  }, [])

  if (!loaded) return <LoadingState label="Loading settings…" />

  const brandEntries: ConfigEntry[] = [
    { name: 'Brand name', value: 'SingleCloud', source: 'Panel build constant — no read API yet' },
    { name: 'Support model', value: 'In-panel tickets (no email)', source: 'Phase 8 implementation' },
  ]
  const poolEntries: ConfigEntry[] = [
    { name: 'Starter pool — CPU', value: '100%', source: 'Plan v2 decision — granted at signup' },
    { name: 'Starter pool — RAM', value: '1024 MB', source: 'Plan v2 decision — granted at signup' },
    { name: 'Starter pool — disk', value: '10240 MB', source: 'Plan v2 decision — granted at signup' },
    { name: 'Discord link bonus', value: '+1024 MB RAM while linked', source: 'Plan v2 decision — pool read model' },
    { name: 'VM reserve multiplier', value: '2× pool reservation', source: 'Plan v2 decision — pool read model' },
    ...(runtime
      ? [
          {
            name: 'Runtime per token (your tier)',
            value: `1 token = ${formatRuntime(runtime.seconds_per_token)}`,
            source: 'GET /api/runtime',
          },
          {
            name: 'Runtime burn',
            value: `${formatRuntime(runtime.burn_seconds_per_hour)} per hour per VPS workload`,
            source: 'GET /api/runtime',
          },
        ]
      : []),
  ]
  const priceEntries: ConfigEntry[] = money
    ? [
        { name: 'Funds top-up packs', value: money.topup_packs_cents.map(eur).join(' · '), source: 'GET /api/money' },
        { name: 'Paid workload — CPU', value: `${eur(money.paid_cpu_cents_per_thread_month)} per thread / month`, source: 'GET /api/money' },
        { name: 'Paid workload — RAM', value: `${eur(money.paid_ram_cents_per_gb_month)} per GB / month`, source: 'GET /api/money' },
        { name: 'Paid workload — minimum', value: `${eur(money.paid_min_cents_month)} / month`, source: 'GET /api/money' },
        { name: 'Paid workload — storage included', value: `${money.paid_storage_included_mb} MB`, source: 'GET /api/money' },
        { name: 'Snapshot add-on', value: `${eur(money.snapshot_price_cents)} per snapshot / ${money.snapshot_period_days} days`, source: 'GET /api/money' },
        ...(membership
          ? [
              { name: 'Membership — Plus', value: `${membership.price_plus_tokens} tokens / 30 days`, source: 'GET /api/membership' },
              { name: 'Membership — Premium', value: `${membership.price_premium_tokens} tokens / 30 days`, source: 'GET /api/membership' },
            ]
          : []),
      ]
    : []
  const capEntries: ConfigEntry[] = [
    ...(claims
      ? [
          { name: 'Sponsored links per day', value: `${claims.links_cap}`, source: 'GET /api/claims' },
          { name: 'Sponsored link reward', value: `${claims.link_reward_tokens} token(s)`, source: 'GET /api/claims' },
          { name: 'Discord boost reward', value: `${claims.boost_tokens} tokens`, source: 'GET /api/claims' },
        ]
      : []),
    { name: 'Game backup slots per workload', value: '5', source: 'GET /api/workloads/:id/backups (slots)' },
    { name: 'Host port range (game/app)', value: '20000–29999', source: 'Platform allocation rule' },
  ]
  const thresholdEntries: ConfigEntry[] = [
    { name: 'Idle to parked (game)', value: '48 hours', source: 'Plan v2 idle policy' },
    { name: 'Parked to hibernated (game)', value: '72 hours', source: 'Plan v2 idle policy' },
    { name: 'Hibernated to deleted (game)', value: '7 days', source: 'Plan v2 idle policy' },
    { name: 'Runtime grace at zero', value: '3 days', source: 'Plan v2 Runtime rule' },
    ...(money
      ? [{ name: 'Paid past-due grace', value: `${money.paid_past_due_grace_days} days`, source: 'GET /api/money' }]
      : []),
    { name: 'Suspension — level 1', value: '1 hour', source: 'Owner decision (Plan v2 §8)' },
    { name: 'Suspension — level 2', value: '24 hours (repeat within 30 days)', source: 'Plan v2 enforcement ladder' },
    { name: 'Boost reversal window', value: '14 days', source: 'Plan v2 claim rules' },
    { name: 'Invite payout hold', value: '7 days', source: 'Plan v2 claim rules' },
  ]
  const storeEntries: ConfigEntry[] = storeItems.map((it) => ({
    name: it.name,
    value: `base ${it.base_price_credits} credits · cap ${it.cap_purchases} purchases · +10% per repeat`,
    source: 'GET /api/store',
  }))

  return (
    <div data-testid="admin-settings-page">
      <PageHeader
        title="Platform settings"
        sub="Every platform figure is an entry — brand, starter pool, prices, caps, thresholds, rewards. When the configuration API lands, each row becomes editable in place and every change is audit-logged with before/after values."
      />
      <ConfigNotice what="Platform settings are entry-based by design, but the entries are still served by code and Plan v2 decisions today." />
      <EntryGroup title="Brand & platform" sub="Identity and platform-wide presentation." entries={brandEntries} />
      <EntryGroup title="Starter pool & Runtime" sub="What a new account gets, and the clocks that govern VPS workloads." entries={poolEntries} />
      <EntryGroup title="Prices" sub="Live from the money and membership read models — the same constants the API charges with." entries={priceEntries} />
      <EntryGroup title="Caps & rewards" sub="Daily caps and earning rewards from the Claim Centre read model." entries={capEntries} />
      <EntryGroup title="Thresholds & enforcement timing" sub="Idle policy, grace windows and the suspension ladder's clocks." entries={thresholdEntries} />
      {storeEntries.length > 0 && (
        <EntryGroup title="Resource Store catalogue" sub="Each store item is already an entry with a base price and a purchase cap." entries={storeEntries} />
      )}
    </div>
  )
}
