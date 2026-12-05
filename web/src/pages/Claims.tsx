import { useCallback, useEffect, useState } from 'react'
import { CalendarCheck2, Link2, Rocket, UserPlus } from 'lucide-react'
import { api, type ClaimCentreState } from '../api'
import { useApp } from '../app/AppContext'
import { useToast } from '../app/Toasts'
import { LoadingState, PageHeader, fmtDateTime } from '../app/ui'
import { PaginationControls, usePagination } from '../app/pagination'

/** Claim Centre (redesign): daily claim, sponsored links, Discord
 * boost explainer, invites — and the recent-claims history
 * (paginated). No surveys — ever; that is a product rule, and the
 * copy here says so. */
export default function ClaimsPage() {
  const { account, refresh } = useApp()
  const { toast } = useToast()
  const [st, setSt] = useState<ClaimCentreState | null>(null)
  const [link, setLink] = useState<{ token: string; url: string; provider: string; reward_tokens: number } | null>(null)
  const [inviteName, setInviteName] = useState('')
  const [busy, setBusy] = useState(false)
  const load = useCallback(() => {
    api.claims().then(setSt).catch(() => {})
  }, [])
  useEffect(load, [load])
  const claimsPager = usePagination(st?.claims ?? [], 10)
  if (!st || !account) return <LoadingState label="Loading claim centre…" />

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
                Sponsored links — 1 token each
              </h3>
              <p className="sub">
                {st.links_today} of {st.links_cap} completed today ({st.links_cap - st.links_today} left). Each link
                issues a single-use verification token; the token pays once, after a real visit — replayed, expired or
                forged tokens pay nothing and count as fraud signals on your standing record. (Provider: FAKE dev
                provider until the owner connects the real link network. No surveys — ever.)
              </p>
            </div>
          </div>
          <button
            type="button"
            className="btn btn-primary"
            disabled={busy || st.links_today >= st.links_cap}
            onClick={async () => {
              setBusy(true)
              try {
                setLink(await api.linkStart())
                toast('Link issued — open it, wait on the page, then complete the claim.', 'info')
              } catch (ex) {
                toast(ex instanceof Error ? ex.message : 'could not start a link claim', 'error')
              } finally {
                setBusy(false)
              }
            }}
          >
            Start a sponsored link
          </button>
          {link && (
            <div style={{ marginTop: 12 }}>
              <p className="sub">
                Destination ({link.provider}): {link.url} — pays {link.reward_tokens} token on verified completion.
              </p>
              <div className="row-actions" style={{ marginTop: 8 }}>
                <button
                  type="button"
                  className="btn"
                  disabled={busy}
                  onClick={async () => {
                    setBusy(true)
                    try {
                      const r = await api.linkComplete(link.token)
                      toast(`Link verified — ${r.claim.amount} token paid.`)
                      setLink(null)
                      load()
                      await refresh()
                    } catch (ex) {
                      toast(ex instanceof Error ? ex.message : 'verification failed', 'error')
                    } finally {
                      setBusy(false)
                    }
                  }}
                >
                  I visited it — complete claim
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
        {st.claims.length === 0 ? (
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
