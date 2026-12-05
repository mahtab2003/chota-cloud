import { useEffect, useState } from 'react'
import { api, type BannerSlot, type ClaimCentreState, type MoneyConfig } from '../../api'
import { LoadingState, PageHeader } from '../../app/ui'
import { ConfigNotice, EntryGroup, type ConfigEntry } from './shells'

/** Providers (owner structure, 2026-12-05): the entry-list editor
 * for the platform's external providers — payments, sponsored
 * links, ad banners, Discord. Entries are read live from /api/money
 * and /api/banners; every provider today is a FAKE implementation
 * behind the real interface until the owner connects real accounts,
 * and the rows say so. Editing arrives with the configuration API. */
export default function AdminProvidersPage() {
  const [money, setMoney] = useState<MoneyConfig | null>(null)
  const [banners, setBanners] = useState<BannerSlot[]>([])
  const [claims, setClaims] = useState<ClaimCentreState | null>(null)
  const [loaded, setLoaded] = useState(false)

  useEffect(() => {
    Promise.allSettled([
      api.money().then(setMoney),
      api.banners().then((r) => setBanners(r.banners)),
      api.claims().then(setClaims),
    ]).finally(() => setLoaded(true))
  }, [])

  if (!loaded) return <LoadingState label="Loading providers…" />

  const paymentEntries: ConfigEntry[] = money
    ? [
        {
          name: 'Payment provider',
          value: `${money.provider} — ${money.fake_provider ? 'FAKE provider (no real money moves)' : 'live'}`,
          source: 'GET /api/money',
        },
        { name: 'Provider notice', value: money.warning, source: 'GET /api/money' },
        { name: 'Top-up packs served', value: money.topup_packs_cents.map((c) => `€${(c / 100).toFixed(0)}`).join(' · '), source: 'GET /api/money' },
        { name: 'Membership cash checkout', value: 'FAKE provider checkout (fake-pay)', source: 'POST /api/membership/checkout' },
      ]
    : []
  const linkEntries: ConfigEntry[] = [
    {
      name: 'Sponsored-link network',
      value: 'FAKE dev provider — single-use token flow, pays after verified completion',
      source: 'Claim Centre (POST /api/claims/link/*)',
    },
    ...(claims
      ? [
          { name: 'Reward per verified link', value: `${claims.link_reward_tokens} token(s)`, source: 'GET /api/claims' },
          { name: 'Daily link cap', value: `${claims.links_cap} per account`, source: 'GET /api/claims' },
        ]
      : []),
    { name: 'Surveys / CPX', value: 'Not present — owner decision: never', source: 'Plan v2 owner decisions' },
  ]
  const adEntries: ConfigEntry[] =
    banners.length > 0
      ? banners.map((b) => ({
          name: `Ad slot — ${b.slot}`,
          value: `${b.provider} · “${b.headline}”`,
          source: 'GET /api/banners',
        }))
      : [{ name: 'Ad slots', value: 'No banner slots served for the admin tier', source: 'GET /api/banners' }]
  const discordEntries: ConfigEntry[] = [
    { name: 'Discord link (OAuth)', value: 'Simulated link — pool effect real, no Discord app yet', source: 'POST /api/accounts/me/discord/link' },
    {
      name: 'Discord boost registration',
      value: `Signed bot endpoint — pays ${claims?.boost_tokens ?? 500} tokens per boost, 14-day reversal`,
      source: 'Boost claim endpoint (bot-signed)',
    },
  ]

  return (
    <div data-testid="admin-providers-page">
      <PageHeader
        title="Providers"
        sub="External services the platform earns and bills through. Each provider is an entry: when the configuration API lands, credentials and switches are edited here and every change is audit-logged."
      />
      <ConfigNotice what="Provider configuration is entry-based by design; today each provider is a FAKE implementation behind its real interface, labelled on every row it touches." />
      <EntryGroup title="Payments" sub="Funds top-ups and membership cash checkout." entries={paymentEntries} />
      <EntryGroup title="Sponsored links" sub="The attention rail — the only link network shape the platform supports. No surveys, ever." entries={linkEntries} />
      <EntryGroup title="Ad banners" sub="House/provider slots rendered in the panel from configuration." entries={adEntries} />
      <EntryGroup title="Discord" sub="Link bonus, invites and the boost reward rail." entries={discordEntries} />
    </div>
  )
}
