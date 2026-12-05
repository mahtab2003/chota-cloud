import { useCallback, useEffect, useState } from 'react'
import { Crown, Star } from 'lucide-react'
import { api, type MembershipStatus } from '../api'
import { useApp } from '../app/AppContext'
import { useToast } from '../app/Toasts'
import { LoadingState, PageHeader, eur, fmtDateTime } from '../app/ui'

const TIER_CARDS: { tier: string; name: string; blurb: string; icon: typeof Star }[] = [
  { tier: 'plus', name: 'Plus', blurb: '+50% CPU, +512 MB RAM, +5 GB disk while active. Runtime: 1 token = 2 days. Fewer ads.', icon: Star },
  { tier: 'premium', name: 'Premium', blurb: '+100% CPU, +1 GB RAM, +10 GB disk while active. Runtime: 1 token = 2 days. No ads, first in the start queue.', icon: Crown },
]

/** Membership (redesign): current tier + expiry, buy/renew with
 * Tokens, auto-renew toggle (a real update the API supports), and
 * the cash checkout via the FAKE provider, labelled as such. */
export default function MembershipPage() {
  const { refresh } = useApp()
  const { toast } = useToast()
  const [st, setSt] = useState<MembershipStatus | null>(null)
  const [checkout, setCheckout] = useState<{ checkout_ref: string; amount_eur_cents: number; provider: string; warning: string } | null>(null)
  const [busy, setBusy] = useState(false)
  const load = useCallback(() => {
    api.membership().then(setSt).catch(() => {})
  }, [])
  useEffect(load, [load])
  if (!st) return <LoadingState label="Loading membership…" />

  const buy = async (tier: string) => {
    setBusy(true)
    try {
      const r = await api.membershipBuy(tier, st.auto_renew, `web-mem-${Date.now()}-${Math.random().toString(36).slice(2)}`)
      setSt(r.membership)
      toast(r.idempotent_replay ? 'That purchase was already applied.' : `${tier} active for 30 days.`)
      await refresh()
    } catch (ex) {
      toast(ex instanceof Error ? ex.message : 'purchase failed', 'error')
    } finally {
      setBusy(false)
    }
  }

  return (
    <>
      <PageHeader
        title="Membership"
        sub="Memberships are bought with Tokens and last 30 days. Buying again stacks 30 more days. Cash purchase runs through a payment provider — currently a FAKE one, labelled wherever it appears."
      />
      <div className="card" data-testid="membership-current">
        <div className="card-head">
          <div className="ch-main">
            <h3>Current plan — {st.tier}</h3>
            <p className="sub">
              {st.tier === 'free'
                ? 'Free tier: starter pool only (1 core / 1 GB RAM / 10 GB disk, plus Discord and Store bonuses).'
                : `Paid via ${st.source}. ${Math.max(0, Math.ceil(st.days_left))} day(s) left${st.ends_at ? ` — ends ${fmtDateTime(st.ends_at)}` : ''}. Auto-renew is ${st.auto_renew ? 'ON' : 'OFF'}.`}
            </p>
          </div>
          {st.tier !== 'free' && (
            <button
              type="button"
              className="btn"
              disabled={busy}
              onClick={async () => {
                try {
                  const r = await api.membershipAutoRenew(!st.auto_renew)
                  setSt(r)
                  toast(`Auto-renew ${!st.auto_renew ? 'enabled' : 'disabled'}.`)
                } catch (ex) {
                  toast(ex instanceof Error ? ex.message : 'failed', 'error')
                }
              }}
            >
              Turn auto-renew {st.auto_renew ? 'off' : 'on'}
            </button>
          )}
        </div>
        <p className="sub">
          When a membership expires (or a renewal can't be paid), the pool shrinks to the lower tier and workloads
          above the new allowance are cut evenly toward the floors (25% CPU / 512 MB RAM / 1 GB disk) — never deleted
          for this. Every cut is on your Standing record.
        </p>
      </div>

      <div className="grid-2">
        {TIER_CARDS.map((c) => (
          <div className="card" key={c.tier} data-testid={`tier-${c.tier}`}>
            <div className="card-head">
              <div className="ch-main">
                <h3>
                  <c.icon size={17} className="icon-inline" aria-hidden="true" />
                  {c.name}
                </h3>
                <p className="sub">{c.blurb}</p>
              </div>
            </div>
            <p className="sub">
              <b>{c.tier === 'plus' ? 15 : 30} tokens</b> / 30 days · or {c.tier === 'plus' ? '€3' : '€5'}/month cash
            </p>
            <div className="row-actions" style={{ marginTop: 12 }}>
              <button type="button" className="btn btn-primary" disabled={busy} onClick={() => buy(c.tier)}>
                Buy {c.name} with tokens
              </button>
              <button
                type="button"
                className="btn"
                disabled={busy}
                onClick={async () => {
                  try {
                    setCheckout(await api.membershipCheckout(c.tier))
                  } catch (ex) {
                    toast(ex instanceof Error ? ex.message : 'checkout failed', 'error')
                  }
                }}
              >
                Pay cash (fake provider)
              </button>
            </div>
          </div>
        ))}
      </div>

      {checkout && (
        <div className="card" data-testid="cash-checkout">
          <h3 className="card-title">Cash checkout — FAKE provider</h3>
          <p className="sub">
            {checkout.warning} Amount: {eur(checkout.amount_eur_cents)} · ref {checkout.checkout_ref} · provider “
            {checkout.provider}”. No real payment account exists yet — the owner connects Stripe in a later phase.
          </p>
        </div>
      )}
    </>
  )
}
