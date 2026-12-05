import { useCallback, useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { Clock3, Coins, CreditCard, Gem } from 'lucide-react'
import { api, formatRuntime, type LedgerEntry, type MembershipStatus, type MoneyConfig, type PaymentInfo } from '../api'
import { useApp } from '../app/AppContext'
import { useToast } from '../app/Toasts'
import { LoadingState, PageHeader, Stat, eur, fmtDateTime } from '../app/ui'
import { PaginationControls, usePagination } from '../app/pagination'

/** Wallet (redesign): balances, Funds top-up with payment history,
 * the membership summary, the Runtime top-up, and the append-only
 * ledger (paginated). All money semantics unchanged — Funds are
 * credited only by the provider's signed confirmation. */
export default function WalletPage() {
  const { runtime, refresh } = useApp()
  const { toast } = useToast()
  const [data, setData] = useState<{ balances: Record<string, number>; entries: LedgerEntry[] } | null>(null)
  const [membership, setMembership] = useState<MembershipStatus | null>(null)
  const [topTokens, setTopTokens] = useState(1)
  const [money, setMoney] = useState<MoneyConfig | null>(null)
  const [payments, setPayments] = useState<PaymentInfo[]>([])
  const [busy, setBusy] = useState(false)

  const loadPayments = useCallback(() => {
    api.payments().then((r) => setPayments(r.payments)).catch(() => {})
  }, [])
  const loadWallet = useCallback(() => {
    api.wallet().then(setData).catch(() => {})
  }, [])
  useEffect(() => {
    loadWallet()
    api.membership().then(setMembership).catch(() => {})
    api.money().then(setMoney).catch(() => {})
    loadPayments()
  }, [loadWallet, loadPayments])

  const ledgerPager = usePagination(data?.entries ?? [], 10)
  const paymentsPager = usePagination(payments, 10)

  if (!data) return <LoadingState label="Loading wallet…" />
  const packs = money?.topup_packs_cents ?? [100, 500, 1000]

  const topUp = async (cents: number) => {
    setBusy(true)
    try {
      const r = await api.topupFunds(cents)
      toast(
        `Checkout started for ${eur(cents)} (ref ${r.payment.provider_ref}) — status “pending” until the provider confirms. With the FAKE provider no real payment exists to confirm it; a real provider would redirect you to its checkout page.`,
        'info',
      )
      loadPayments()
    } catch (ex) {
      toast(ex instanceof Error ? ex.message : 'top-up failed', 'error')
    } finally {
      setBusy(false)
    }
  }

  const spendRuntime = async () => {
    setBusy(true)
    try {
      const r = await api.topUpRuntime(topTokens, `web-${Date.now()}-${Math.random().toString(36).slice(2)}`)
      toast(
        r.idempotent_replay
          ? 'That top-up was already applied (no double charge).'
          : `Runtime topped up — balance is now ${formatRuntime(r.runtime.balance_seconds)}.`,
      )
      loadWallet()
      await refresh()
    } catch (ex) {
      toast(ex instanceof Error ? ex.message : 'top-up failed', 'error')
    } finally {
      setBusy(false)
    }
  }

  return (
    <>
      <PageHeader
        title="Wallet"
        sub="Three separate, non-convertible balances: Credits buy permanent resources, Tokens buy memberships and Runtime, Funds (EUR) pay for dedicated workloads and snapshots."
      />
      <div className="stat-grid">
        <Stat icon={Gem} label="Credits" value={data.balances.credits ?? 0} sub="permanent resources" />
        <Stat icon={Coins} label="Tokens" value={data.balances.tokens ?? 0} sub="runtime & membership" />
        <Stat icon={CreditCard} label="Funds" value={eur(data.balances.funds ?? 0)} sub="paid workloads" />
        <Stat
          icon={Clock3}
          label="Runtime"
          value={runtime ? formatRuntime(runtime.balance_seconds) : '–'}
          sub={runtime ? `${runtime.vps_workloads} VPS workload(s) burning` : 'containers & VMs'}
        />
      </div>

      <div className="card" data-testid="funds-topup">
        <div className="card-head">
          <div className="ch-main">
            <h3>Funds top-up — real money for paid workloads</h3>
            <p className="sub">
              Funds pay for paid dedicated workloads and VPS snapshots, billed monthly. Top-ups are the plan's
              EUR 1 / 5 / 10 packs via the payment provider ({money?.provider ?? '…'}). Funds are credited only when
              the provider's signed confirmation arrives — exactly once per payment, however often the provider
              retries. {money?.warning}
            </p>
          </div>
        </div>
        <div className="row-actions">
          {packs.map((cents) => (
            <button key={cents} type="button" className="btn btn-primary" disabled={busy} onClick={() => topUp(cents)}>
              Top up €{(cents / 100).toFixed(0)}
            </button>
          ))}
        </div>
        {payments.length > 0 && (
          <>
            <div className="table-wrap table-plain" style={{ marginTop: 14 }}>
              <table className="table" data-testid="payments-list">
                <thead>
                  <tr>
                    <th>When</th>
                    <th>Amount</th>
                    <th>State</th>
                    <th>Reference</th>
                  </tr>
                </thead>
                <tbody>
                  {paymentsPager.pageItems.map((p) => (
                    <tr key={p.id}>
                      <td data-label="When">{fmtDateTime(p.created_at)}</td>
                      <td data-label="Amount">{eur(p.amount_cents)}</td>
                      <td data-label="State">
                        {p.state}
                        {p.refund_blocked_reason && (
                          <>
                            {' '}
                            — <b>refund blocked:</b> {p.refund_blocked_reason}
                          </>
                        )}
                      </td>
                      <td data-label="Reference" className="mono">
                        {p.provider_ref}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            <div style={{ marginTop: 10 }}>
              <PaginationControls {...paymentsPager} />
            </div>
          </>
        )}
      </div>

      {membership && (
        <div className="card" data-testid="wallet-membership">
          <div className="card-head">
            <div className="ch-main">
              <h3>Membership — {membership.tier}</h3>
              <p className="sub">
                {membership.tier === 'free'
                  ? 'Free tier. Plus costs 15 tokens / 30 days, Premium 30 tokens / 30 days — bought with tokens on the Membership page.'
                  : `${Math.max(0, Math.ceil(membership.days_left))} day(s) left (renews ${membership.ends_at ? new Date(membership.ends_at).toLocaleDateString() : ''}), paid via ${membership.source}, auto-renew ${membership.auto_renew ? 'on' : 'off'}. At expiry the pool shrinks to the lower tier and oversized workloads are cut to fit.`}
              </p>
            </div>
          </div>
          <div className="row-actions">
            <Link to="/membership" className="btn">
              Open Membership
            </Link>
            <Link to="/claims" className="btn">
              Earn tokens
            </Link>
          </div>
        </div>
      )}

      {runtime && (
        <div className="card" data-testid="runtime-card">
          <div className="card-head">
            <div className="ch-main">
              <h3>Runtime — {formatRuntime(runtime.balance_seconds)} left</h3>
              <p className="sub">
                Containers and VMs burn 1 hour of Runtime per hour they exist ({runtime.vps_workloads} burning now,{' '}
                {formatRuntime(runtime.burn_seconds_per_hour)}/hour). Game workloads don't burn Runtime — they use the
                idle policy instead. At zero, VPS workloads stop; top up within the 3-day grace to restore them
                as-left, after that they are deleted. Your tier ({runtime.tier}): 1 token ={' '}
                {formatRuntime(runtime.seconds_per_token)}.
                {runtime.in_grace && (
                  <>
                    {' '}
                    <b>
                      Runtime is empty — {runtime.held_workloads} workload(s) are held; grace ends{' '}
                      {runtime.grace_ends_at ? new Date(runtime.grace_ends_at).toLocaleString() : ''}.
                    </b>
                  </>
                )}
              </p>
            </div>
          </div>
          <div className="row-actions">
            <input
              className="input"
              type="number"
              min={1}
              style={{ maxWidth: 110 }}
              value={topTokens}
              onChange={(e) => setTopTokens(Number(e.target.value))}
              aria-label="Tokens to spend"
            />
            <button
              type="button"
              className="btn btn-primary"
              disabled={busy || (data.balances.tokens ?? 0) < topTokens || topTokens < 1}
              onClick={spendRuntime}
            >
              Spend tokens for Runtime
            </button>
          </div>
        </div>
      )}

      <div className="card">
        <div className="card-head">
          <div className="ch-main">
            <h3>Ledger</h3>
            <p className="sub">Append-only — every credit and debit, in order.</p>
          </div>
        </div>
        {data.entries.length === 0 ? (
          <p className="sub">
            No entries yet. Credits and Tokens are earned via Discord and sponsored links in the Claim Centre; admins
            can grant in dev.
          </p>
        ) : (
          <>
            <div className="table-wrap table-plain">
              <table className="table">
                <thead>
                  <tr>
                    <th>When</th>
                    <th>Currency</th>
                    <th>Amount</th>
                    <th>Reason</th>
                  </tr>
                </thead>
                <tbody>
                  {ledgerPager.pageItems.map((e) => (
                    <tr key={e.id}>
                      <td data-label="When">{fmtDateTime(e.created_at)}</td>
                      <td data-label="Currency">{e.currency}</td>
                      <td data-label="Amount" className={e.amount >= 0 ? 'pos' : 'neg'}>
                        {e.amount >= 0 ? '+' : ''}
                        {e.amount}
                      </td>
                      <td data-label="Reason">{e.reason}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            <div style={{ marginTop: 10 }}>
              <PaginationControls {...ledgerPager} />
            </div>
          </>
        )}
      </div>
    </>
  )
}
