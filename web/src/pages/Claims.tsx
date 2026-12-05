import { useCallback, useEffect, useState } from 'react'
import { CalendarCheck2, ExternalLink, Link2, Rocket, UserPlus } from 'lucide-react'
import { api, type Claim, type ClaimCentreState, type LinkProviderInfo, type MintedLink } from '../api'
import { useApp } from '../app/AppContext'
import { useToast } from '../app/Toasts'
import { LoadingState, PageHeader, fmtDateTime } from '../app/ui'
import { PaginationControls, useServerPagination } from '../app/pagination'

/** Claim Centre: daily claim, sponsored links, Discord boost
 * explainer, invites — and the recent-claims history
 * (server-paginated). Sponsored links are minted on the spot
 * (hardening): the offers list shows each provider's effective
 * payout and daily cap, and a link exists only after "Generate
 * link" mints a fresh single-use one — nothing is pre-generated.
 * No surveys — ever; that is a product rule, and the copy says so. */
export default function ClaimsPage() {
  const { account, refresh } = useApp()
  const { toast } = useToast()
  const [st, setSt] = useState<ClaimCentreState | null>(null)
  const [offers, setOffers] = useState<LinkProviderInfo[]>([])
  const [minted, setMinted] = useState<MintedLink | null>(null)
  const [inviteName, setInviteName] = useState('')
  const [busy, setBusy] = useState(false)
  const [, setTick] = useState(0)

  // Claims history: server-paginated; the full centre state rides
  // along in the same response (`state`).
  const claimsPager = useServerPagination<Claim>(async (page, pageSize) => {
    const r = await api.claimsPaged(page, pageSize)
    setSt(r.state)
    return { items: r.claims, total: r.total }
  }, [])
  const load = useCallback(() => claimsPager.reload(), [claimsPager.reload])
  useEffect(() => {
    api.claimOffers().then((r) => setOffers(r.offers)).catch(() => {})
  }, [])

  // Expiry countdown for a minted link.
  useEffect(() => {
    if (!minted) return
    const t = setInterval(() => setTick((x) => x + 1), 1000)
    return () => clearInterval(t)
  }, [minted])

  if (!st || !account) return <LoadingState label="Loading claim centre…" />
  const mintSecondsLeft = minted ? Math.max(0, Math.floor((new Date(minted.expires_at).getTime() - Date.now()) / 1000)) : 0

  return (
    <>
      <PageHeader
        title="Claim Centre"
        sub="Earn Tokens and Credits: a daily claim, sponsored links, Discord boosts and invites. There are no surveys on this platform — ever."
      />
      <div className="grid-2">
        <div className="card" data-testid="claim-daily">
          <div className="card-head">
            <div className="ch-main">
              <h3>
                <CalendarCheck2 size={17} className="icon-inline" aria-hidden="true" />
                Daily claim — 1 token a day
              </h3>
              <p className="sub">
                {st.daily_claimed_today
                  ? `Claimed for today. Current streak: ${st.daily_streak} day(s) — every 7th day pays a +5 token streak bonus.`
                  : `Not claimed yet today. Streak: ${st.daily_streak} day(s) — every 7th consecutive day pays a +5 token bonus.`}
              </p>
            </div>
          </div>
          <button
            type="button"
            className="btn btn-primary"
            disabled={busy || st.daily_claimed_today}
            onClick={async () => {
              setBusy(true)
              try {
                const r = await api.claimDaily()
                toast(
                  r.idempotent_replay
                    ? 'Already claimed today — claiming twice never pays twice.'
                    : `Claimed ${r.daily.amount} token${r.daily.bonus ? ` + ${r.daily.bonus} streak bonus` : ''} (streak ${r.daily.streak}).`,
                )
                load()
                await refresh()
              } catch (ex) {
                toast(ex instanceof Error ? ex.message : 'claim failed', 'error')
              } finally {
                setBusy(false)
              }
            }}
          >
            {st.daily_claimed_today ? 'Claimed today' : 'Claim 1 token'}
          </button>
        </div>

        <div className="card" data-testid="claim-links">
          <div className="card-head">
            <div className="ch-main">
              <h3>
                <Link2 size={17} className="icon-inline" aria-hidden="true" />
                Sponsored links
              </h3>
              <p className="sub">
                {st.links_today} of {st.links_cap} completed today ({st.links_cap - st.links_today} left). Links are
                minted on the spot when you generate one — a fresh single-use link per offer, never pre-generated.
                The token pays once, after a real visit — replayed, expired or forged tokens pay nothing and count
                as fraud signals on your standing record. (Providers are FAKE dev providers until the owner
                connects a real link network. No surveys — ever.)
              </p>
            </div>
          </div>
          {offers.length === 0 ? (
            <p className="sub">No sponsored-link offers are available right now.</p>
          ) : (
            <div data-testid="claim-offers">
              {offers.map((o) => (
                <div
                  key={o.id}
                  style={{ display: 'flex', gap: 10, alignItems: 'center', flexWrap: 'wrap', padding: '8px 0', borderTop: '1px solid var(--border)' }}
                >
                  <div style={{ flex: '1 1 180px' }}>
                    <b>{o.name}</b>
                    <span className="sub" style={{ display: 'block' }}>
                      Pays {o.payout_tokens} token(s) per verified visit · daily cap {o.daily_cap}
                    </span>
                  </div>
                  <button
                    type="button"
                    className="btn btn-primary btn-sm"
                    disabled={busy || st.links_today >= st.links_cap}
                    onClick={async () => {
                      setBusy(true)
                      try {
                        const m = await api.mintLink(o.id)
                        setMinted(m)
                        toast('Link minted — open it in the new tab and follow the sponsor page back to claim.', 'info')
                      } catch (ex) {
                        toast(ex instanceof Error ? ex.message : 'could not mint a link', 'error')
                      } finally {
                        setBusy(false)
                      }
                    }}
                  >
                    Generate link
                  </button>
                </div>
              ))}
            </div>
          )}
          {minted && (
            <div style={{ marginTop: 12 }} data-testid="minted-link">
              <p className="sub">
                Your link (pays {minted.reward_tokens} token on verified completion):{' '}
                <span className="mono">{minted.url}</span>
              </p>
              <p className="sub">
                {mintSecondsLeft > 0
                  ? `Expires in ${Math.floor(mintSecondsLeft / 60)}m ${String(mintSecondsLeft % 60).padStart(2, '0')}s — mint a fresh one if it lapses.`
                  : 'This link has expired — generate a fresh one.'}
              </p>
              <div className="row-actions" style={{ marginTop: 8 }}>
                <button
                  type="button"
                  className="btn"
                  disabled={mintSecondsLeft <= 0}
                  onClick={() => window.open(minted.url, '_blank', 'noopener')}
                >
                  <ExternalLink size={14} aria-hidden="true" /> Open link in new tab
                </button>
              </div>
            </div>
          )}
        </div>

        <div className="card" data-testid="claim-boost">
          <div className="card-head">
            <div className="ch-main">
              <h3>
                <Rocket size={17} className="icon-inline" aria-hidden="true" />
                Discord — link & server boost
              </h3>
              <p className="sub">
                {st.discord_linked
                  ? `Discord linked (${account.discord_username}) — the +1 GB RAM bonus is in your pool.`
                  : 'Discord is not linked — link it on the Dashboard for +1 GB RAM.'}{' '}
                Boosting the Discord server pays <b>{st.boost_tokens} tokens</b> per boost, registered by the Discord
                bot (signed bot endpoint — there is no button here because only the bot can see a boost). If a boost
                ends within 14 days, the 500 tokens are reversed.
                {st.boosts_active > 0 ? ` ${st.boosts_active} boost reward(s) currently active on this account.` : ''}
              </p>
            </div>
          </div>
        </div>

        <div className="card" data-testid="claim-invites">
          <div className="card-head">
            <div className="ch-main">
              <h3>
                <UserPlus size={17} className="icon-inline" aria-hidden="true" />
                Invites — 25 credits per friend who stays
              </h3>
              <p className="sub">
                Invite a registered user by username. The 25 credits pay out after they have been here 7 days (the
                hold stops invite farming); if the invite turns out to be an alt or a merged account, the payout is
                reversed.
              </p>
            </div>
          </div>
          <div className="row-actions">
            <input
              className="input"
              style={{ maxWidth: 240 }}
              placeholder="Their username"
              value={inviteName}
              onChange={(e) => setInviteName(e.target.value)}
              aria-label="Their username"
            />
            <button
              type="button"
              className="btn"
              disabled={busy}
              onClick={async () => {
                setBusy(true)
                try {
                  await api.inviteCreate(inviteName)
                  toast(`Invite recorded for ${inviteName} — payout after the 7-day hold.`)
                  setInviteName('')
                  load()
                } catch (ex) {
                  toast(ex instanceof Error ? ex.message : 'invite failed', 'error')
                } finally {
                  setBusy(false)
                }
              }}
            >
              Record invite
            </button>
          </div>
          {(st.invites_pending > 0 || st.invites_paid > 0) && (
            <p className="sub" style={{ marginTop: 10 }}>
              Your invites: {st.invites_pending} in the 7-day hold · {st.invites_paid} paid out (25 credits each).
            </p>
          )}
        </div>
      </div>

      <div className="card">
        <div className="card-head">
          <div className="ch-main">
            <h3>Recent claims</h3>
            <p className="sub">Every claim and reversal on this account.</p>
          </div>
        </div>
        {claimsPager.total === 0 ? (
          <p className="sub">No claims yet.</p>
        ) : (
          <>
            <div className="table-wrap table-plain">
              <table className="table">
                <thead>
                  <tr>
                    <th>When</th>
                    <th>Kind</th>
                    <th>Amount</th>
                    <th>State</th>
                  </tr>
                </thead>
                <tbody>
                  {claimsPager.pageItems.map((cl) => (
                    <tr key={cl.id}>
                      <td data-label="When">{fmtDateTime(cl.created_at)}</td>
                      <td data-label="Kind">{cl.type}</td>
                      <td data-label="Amount" className={cl.amount >= 0 ? 'pos' : 'neg'}>
                        {cl.amount >= 0 ? '+' : ''}
                        {cl.amount} {cl.currency}
                      </td>
                      <td data-label="State">{cl.state}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            <div style={{ marginTop: 10 }}>
              <PaginationControls {...claimsPager} />
            </div>
          </>
        )}
      </div>
    </>
  )
}
