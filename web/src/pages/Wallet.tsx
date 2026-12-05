import { useCallback, useEffect, useState } from 'react'
import { Clock3, Coins, CreditCard, Gem } from 'lucide-react'
import { api, formatRuntime, type ConvertInfo, type LedgerEntry, type MoneyConfig, type PaymentInfo } from '../api'
import { useApp } from '../app/AppContext'
import { useToast } from '../app/Toasts'
import { LoadingState, PageHeader, Stat, eur, fmtDateTime } from '../app/ui'
import { PaginationControls, usePagination, useServerPagination } from '../app/pagination'
import { Sparkline, balanceSeries } from '../components/charts'

const newConvertKey = () => `web-convert-${Date.now()}-${Math.random().toString(36).slice(2)}`

/** Wallet (redesign): balances, Funds top-up with payment history,
 * the membership summary, the Runtime top-up, and the append-only
 * ledger (paginated). All money semantics unchanged — Funds are
 * credited only by the provider's signed confirmation. */
export default function WalletPage() {
  const { runtime, refresh } = useApp()
  const { toast } = useToast()
  const [balances, setBalances] = useState<Record<string, number> | null>(null)
  const [topTokens, setTopTokens] = useState(1)
  const [money, setMoney] = useState<MoneyConfig | null>(null)
  const [payments, setPayments] = useState<PaymentInfo[]>([])
  const [busy, setBusy] = useState(false)
  // Conversion (hardening): tokens -> credits at the API's ratio.
  const [conv, setConv] = useState<ConvertInfo | null>(null)
  const [convTokens, setConvTokens] = useState(50)
  const [convKey, setConvKey] = useState(newConvertKey)
  const [convNote, setConvNote] = useState('')

  const loadPayments = useCallback(() => {
    api.payments().then((r) => setPayments(r.payments)).catch(() => {})
  }, [])
  // Ledger: server-side pagination — balances ride along per page.
  const ledgerPager = useServerPagination<LedgerEntry>(async (page, pageSize) => {
    const r = await api.walletPaged(page, pageSize)
    setBalances(r.balances)
    return { items: r.entries, total: r.total }
  }, [])
  const loadWallet = useCallback(() => ledgerPager.reload(), [ledgerPager.reload])
  const loadConv = useCallback(() => {
    api.convertInfo().then(setConv).catch(() => {})
  }, [])
  useEffect(() => {
    api.money().then(setMoney).catch(() => {})
    loadPayments()
    loadConv()
  }, [loadPayments, loadConv])

  const paymentsPager = usePagination(payments, 10)

  if (!balances) return <LoadingState label="Loading wallet…" />
  const data = { balances, entries: ledgerPager.pageItems }
  const packs = money?.topup_packs_cents ?? [100, 500, 1000]

  const convert = async () => {
    setBusy(true)
    try {
      const r = await api.convert(convTokens, convKey)
      setConvNote(
        r.replayed
          ? `That conversion was already applied — ${r.tokens_spent} tokens became ${r.credits_gained} credits earlier (no double conversion).`
          : `Converted ${r.tokens_spent} tokens into ${r.credits_gained} credits at ${r.ratio}:1.`,
      )
      toast(
        r.replayed
          ? 'Conversion already applied earlier — not converted twice.'
          : `Converted ${r.tokens_spent} tokens into ${r.credits_gained} credits.`,
      )
      // A fresh key for the next attempt: the used key now names a
      // completed conversion and would only replay.
      setConvKey(newConvertKey())
      loadWallet()
      loadConv()
      await refresh()
    } catch (ex) {
      toast(ex instanceof Error ? ex.message : 'conversion failed', 'error')
    } finally {
      setBusy(false)
    }
  }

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
      <PageHeader title="Wallet" sub="Credits, Tokens and Funds — three separate balances." />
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

      {(() => {
        const series = balanceSeries(ledgerPager.pageItems, 'tokens', data.balances.tokens ?? 0)
        if (series.length < 2) return null
        return (
          <div className="card" data-testid="wallet-trend">
            <div className="card-head">
              <div className="ch-main">
                <h3>Token balance</h3>
                <p className="sub">Across your recent ledger history — now {data.balances.tokens ?? 0} tokens.</p>
              </div>
            </div>
            <Sparkline points={series} label={`Token balance trend, currently ${data.balances.tokens ?? 0} tokens`} />
          </div>
        )
      })()}

      <div className="card" data-testid="funds-topup">
        <div className="card-head">
          <div className="ch-main">
            <h3>Top up Funds</h3>
            <p className="sub">
              For dedicated workloads and snapshots, via {money?.provider ?? 'the payment provider'}. Credited once
              the provider confirms. {money?.warning}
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
            <div className="table-wrap table-plain tall" style={{ marginTop: 14 }}>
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

      {runtime && (
        <div className="card" data-testid="runtime-card">
          <div className="card-head">
            <div className="ch-main">
              <h3>Runtime — {formatRuntime(runtime.balance_seconds)} left</h3>
              <p className="sub">
                Containers and VMs burn Runtime as they run ({runtime.vps_workloads} burning now). At zero they
                stop — top up within the grace period to restore them. Your tier: 1 token ={' '}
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

      {conv && (
        <div className="card" data-testid="convert-card">
          <div className="card-head">
            <div className="ch-main">
              <h3>Convert Tokens to Credits</h3>
              <p className="sub">
                At <b>{conv.ratio}:1</b>, in multiples of {conv.ratio}. You can convert up to{' '}
                {conv.max_convertible_tokens} tokens ({Math.floor(conv.max_convertible_tokens / conv.ratio)} credits).
                One-way.
              </p>
            </div>
          </div>
          <div className="row-actions">
            <input
              className="input"
              type="number"
              min={conv.ratio}
              step={conv.ratio}
              style={{ maxWidth: 130 }}
              value={convTokens}
              onChange={(e) => setConvTokens(Number(e.target.value))}
              aria-label="Tokens to convert"
            />
            <span className="sub" data-testid="convert-preview">
              {convTokens > 0 && convTokens % conv.ratio === 0
                ? `${convTokens} tokens convert to ${convTokens / conv.ratio} credits`
                : `Enter a multiple of ${conv.ratio} tokens`}
            </span>
            <button
              type="button"
              className="btn btn-primary"
              disabled={busy || convTokens < conv.ratio || convTokens % conv.ratio !== 0 || convTokens > conv.max_convertible_tokens}
              onClick={convert}
            >
              Convert tokens
            </button>
          </div>
          {convNote && (
            <p className="sub" style={{ marginTop: 10 }} data-testid="convert-result">
              {convNote}
            </p>
          )}
        </div>
      )}

      <div className="card">
        <div className="card-head">
          <div className="ch-main">
            <h3>Ledger</h3>
            <p className="sub">Every credit and debit, newest first.</p>
          </div>
        </div>
        {ledgerPager.total === 0 ? (
          <p className="sub">No entries yet — earn Credits and Tokens in the Claim Centre.</p>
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
