import { useCallback, useEffect, useState } from 'react'
import { Cpu, HardDrive, MemoryStick, Store as StoreIcon } from 'lucide-react'
import { api, type Pool, type StoreItem, type StorePurchase } from '../api'
import { useApp } from '../app/AppContext'
import { useToast } from '../app/Toasts'
import { LoadingState, PageHeader, fmtDateTime } from '../app/ui'
import { PaginationControls, useServerPagination } from '../app/pagination'

function itemIcon(it: StoreItem) {
  if (it.cpu_percent > 0) return Cpu
  if (it.ram_mb > 0) return MemoryStick
  return HardDrive
}
function itemGain(it: StoreItem): string {
  const parts: string[] = []
  if (it.cpu_percent > 0) parts.push(`+${it.cpu_percent}% CPU`)
  if (it.ram_mb > 0) parts.push(`+${it.ram_mb} MB RAM`)
  if (it.disk_mb > 0) parts.push(`+${it.disk_mb} MB disk`)
  return parts.join(' · ')
}

/** Resource Store (redesign): permanent pool upgrades bought with
 * Credits at escalating prices, with the purchase history
 * (paginated) below. Spend + pool increase are one API transaction. */
export default function StorePage() {
  const { refresh } = useApp()
  const { toast } = useToast()
  const [items, setItems] = useState<StoreItem[] | null>(null)
  const [pool, setPoolState] = useState<Pool | null>(null)
  const [busy, setBusy] = useState(false)
  // Purchase history is server-paginated; items + pool ride along.
  const historyPager = useServerPagination<StorePurchase>(async (page, pageSize) => {
    const r = await api.storePaged(page, pageSize)
    setItems(r.items)
    setPoolState(r.pool)
    return { items: r.history, total: r.total }
  }, [])
  const load = useCallback(() => historyPager.reload(), [historyPager.reload])
  useEffect(load, [load])
  const history = historyPager.pageItems
  if (!items) return <LoadingState label="Loading store…" />

  const buy = async (item: StoreItem) => {
    setBusy(true)
    try {
      const r = await api.storeBuy(item.id, `web-store-${Date.now()}-${Math.random().toString(36).slice(2)}`)
      toast(
        r.idempotent_replay
          ? 'That purchase was already applied.'
          : `Bought ${item.name} for ${r.purchase.price_credits} credits — it is in your pool now, permanently.`,
      )
      load()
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
        title="Resource Store"
        sub="Permanent pool upgrades, bought with Credits and kept forever. Each repeat purchase of the same item costs +10% more (rounded up), and every item has a purchase cap."
      />
      <div className="card">
        <h3 className="card-title">
          <StoreIcon size={17} className="icon-inline" aria-hidden="true" />
          How it works
        </h3>
        <p className="sub">
          Everything bought here is added to the same pool all workloads draw from. The spend and the pool increase
          happen in one transaction — if the spend fails, nothing is added.
          {pool && (
            <>
              {' '}
              Your pool now includes +{pool.store_cpu_percent ?? 0}% CPU, +{pool.store_ram_mb ?? 0} MB RAM, +
              {pool.store_disk_mb ?? 0} MB disk from the Store.
            </>
          )}
        </p>
      </div>
      <div className="grid-2">
        {items.map((it) => {
          const Icon = itemIcon(it)
          return (
            <div className="card" key={it.id} data-testid={`store-${it.id}`}>
              <div className="card-head">
                <div className="ch-main">
                  <h3>
                    <Icon size={17} className="icon-inline" aria-hidden="true" />
                    {it.name}
                  </h3>
                  <p className="sub">{itemGain(it)} — permanent</p>
                </div>
                <span className="badge">
                  {it.purchased} / {it.cap_purchases} owned
                </span>
              </div>
              <p className="sub">
                {it.at_cap ? (
                  'cap reached — this item cannot be bought again.'
                ) : (
                  <>
                    next purchase: <b>{it.current_price_credits} credits</b>
                    {it.purchased > 0 && <> (the one after costs {it.next_price_credits} — price rises +10% per purchase)</>}
                  </>
                )}
              </p>
              <div className="row-actions" style={{ marginTop: 12 }}>
                <button type="button" className="btn btn-primary" disabled={busy || it.at_cap} onClick={() => buy(it)}>
                  {it.at_cap ? 'Cap reached' : `Buy for ${it.current_price_credits} credits`}
                </button>
              </div>
            </div>
          )
        })}
      </div>
      <div className="card">
        <div className="card-head">
          <div className="ch-main">
            <h3>Purchase history</h3>
            <p className="sub">Every Store purchase, with the price actually paid at that step.</p>
          </div>
        </div>
        {historyPager.total === 0 ? (
          <p className="sub">No purchases yet.</p>
        ) : (
          <>
            <div className="table-wrap table-plain">
              <table className="table">
                <thead>
                  <tr>
                    <th>When</th>
                    <th>Item</th>
                    <th>Purchase #</th>
                    <th>Price</th>
                  </tr>
                </thead>
                <tbody>
                  {historyPager.pageItems.map((p) => (
                    <tr key={p.id}>
                      <td data-label="When">{fmtDateTime(p.created_at)}</td>
                      <td data-label="Item">{items.find((i) => i.id === p.item_id)?.name ?? p.item_id}</td>
                      <td data-label="Purchase #">{p.step + 1}</td>
                      <td data-label="Price">{p.price_credits} credits</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            <div style={{ marginTop: 10 }}>
              <PaginationControls {...historyPager} />
            </div>
          </>
        )}
      </div>
    </>
  )
}
