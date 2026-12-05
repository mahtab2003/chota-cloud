import { useCallback, useEffect, useState } from 'react'
import { Store } from 'lucide-react'
import { api, type StoreItem } from '../../api'
import { useToast } from '../../app/Toasts'
import { EmptyState, LoadingState, PageHeader } from '../../app/ui'

interface ItemForm {
  id: string
  name: string
  cpu_percent: number
  ram_mb: number
  disk_mb: number
  base_price_credits: number
  cap_purchases: number
  enabled: boolean
}

const EMPTY: ItemForm = {
  id: '', name: '', cpu_percent: 0, ram_mb: 0, disk_mb: 0, base_price_credits: 10, cap_purchases: 5, enabled: true,
}

function formOf(it: StoreItem): ItemForm {
  return {
    id: it.id, name: it.name, cpu_percent: it.cpu_percent, ram_mb: it.ram_mb, disk_mb: it.disk_mb,
    base_price_credits: it.base_price_credits, cap_purchases: it.cap_purchases, enabled: it.enabled ?? true,
  }
}

/** Store items (hardening): CRUD over the Resource Store
 * catalogue entries (/api/admin/store-items). The public Store
 * page sells exactly these entries; disabled items leave the
 * public catalogue but stay listed here. Deletes are guarded
 * server-side once an item has purchases. */
export default function AdminStoreItemsPage() {
  const { toast } = useToast()
  const [items, setItems] = useState<StoreItem[] | null>(null)
  const [form, setForm] = useState<ItemForm | null>(null)
  const [formError, setFormError] = useState('')
  const [confirmDelete, setConfirmDelete] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  const load = useCallback(() => {
    api.adminStoreItems().then((r) => setItems(r.items)).catch(() => setItems([]))
  }, [])
  useEffect(load, [load])

  if (!items) return <LoadingState label="Loading store items…" />

  const save = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!form) return
    setBusy(true)
    setFormError('')
    try {
      const exists = items.some((i) => i.id === form.id)
      if (exists) await api.updateStoreItem(form.id, form)
      else await api.createStoreItem(form)
      toast(`Store item ${form.id} saved.`)
      setForm(null)
      load()
    } catch (ex) {
      setFormError(ex instanceof Error ? ex.message : 'save failed')
    } finally {
      setBusy(false)
    }
  }

  const del = async (it: StoreItem) => {
    setBusy(true)
    try {
      await api.deleteStoreItem(it.id)
      toast(`Store item ${it.id} deleted.`, 'info')
      setConfirmDelete(null)
      load()
    } catch (ex) {
      toast(ex instanceof Error ? ex.message : 'delete failed', 'error')
      setConfirmDelete(null)
    } finally {
      setBusy(false)
    }
  }

  const num = (label: string, key: keyof ItemForm) => (
    <label className="field">
      <span className="field-label">{label}</span>
      <input
        className="input"
        type="number"
        value={form?.[key] as number}
        onChange={(e) => form && setForm({ ...form, [key]: Number(e.target.value) })}
      />
    </label>
  )

  return (
    <div data-testid="admin-store-items-page">
      <PageHeader
        title="Store items"
        sub="The Resource Store catalogue: permanent pool upgrades sold for Credits at escalating prices. Edits here change what the Store page sells."
        actions={
          <button
            type="button"
            className="btn btn-primary"
            onClick={() => {
              setForm(EMPTY)
              setFormError('')
            }}
          >
            New store item
          </button>
        }
      />
      <div className="card">
        {items.length === 0 ? (
          <EmptyState icon={Store} title="No store items" text="Create the first Resource Store item." />
        ) : (
          <div className="table-wrap table-plain">
            <table className="table">
              <thead>
                <tr>
                  <th>Item</th>
                  <th>Gain</th>
                  <th>Base price</th>
                  <th>Cap</th>
                  <th>State</th>
                  <th>Actions</th>
                </tr>
              </thead>
              <tbody>
                {items.map((it) => (
                  <tr key={it.id}>
                    <td data-label="Item" className="cell-main">
                      <b>{it.name}</b> <span className="mono sub">{it.id}</span>
                    </td>
                    <td data-label="Gain">
                      +{it.cpu_percent}% CPU · +{it.ram_mb} MB RAM · +{it.disk_mb} MB disk
                    </td>
                    <td data-label="Base price">{it.base_price_credits} credits</td>
                    <td data-label="Cap">{it.cap_purchases}</td>
                    <td data-label="State">{it.enabled === false ? 'disabled' : 'enabled'}</td>
                    <td data-label="Actions">
                      <div className="row-actions">
                        <button
                          type="button"
                          className="btn btn-sm"
                          disabled={busy}
                          onClick={() => {
                            setForm(formOf(it))
                            setFormError('')
                          }}
                        >
                          Edit
                        </button>
                        {confirmDelete === it.id ? (
                          <>
                            <button type="button" className="btn btn-sm btn-danger" disabled={busy} onClick={() => del(it)}>
                              Confirm delete
                            </button>
                            <button type="button" className="btn btn-sm" disabled={busy} onClick={() => setConfirmDelete(null)}>
                              Cancel
                            </button>
                          </>
                        ) : (
                          <button type="button" className="btn btn-sm btn-danger" disabled={busy} onClick={() => setConfirmDelete(it.id)}>
                            Delete
                          </button>
                        )}
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>

      {form && (
        <div className="card">
          <div className="card-head">
            <div className="ch-main">
              <h3>Store item — {form.id || 'new'}</h3>
            </div>
          </div>
          <form onSubmit={save}>
            <div className="form-grid">
              <label className="field">
                <span className="field-label">Item id</span>
                <input className="input" value={form.id} onChange={(e) => setForm({ ...form, id: e.target.value })} required />
              </label>
              <label className="field">
                <span className="field-label">Name</span>
                <input className="input" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} required />
              </label>
              {num('CPU %', 'cpu_percent')}
              {num('RAM MB', 'ram_mb')}
              {num('Disk MB', 'disk_mb')}
              {num('Base price (credits)', 'base_price_credits')}
              {num('Purchase cap', 'cap_purchases')}
              <label className="field" style={{ flexDirection: 'row', alignItems: 'center', gap: 8 }}>
                <input
                  type="checkbox"
                  className="check switch"
                  checked={form.enabled}
                  onChange={(e) => setForm({ ...form, enabled: e.target.checked })}
                  aria-label="Store item enabled"
                />
                <span className="field-label" style={{ margin: 0 }}>Enabled</span>
              </label>
            </div>
            {formError && (
              <p className="field-error" role="alert" style={{ marginTop: 10 }}>{formError}</p>
            )}
            <div className="row-actions" style={{ marginTop: 12 }}>
              <button className="btn btn-primary" type="submit" disabled={busy}>
                Save store item
              </button>
              <button className="btn" type="button" disabled={busy} onClick={() => setForm(null)}>
                Cancel
              </button>
            </div>
          </form>
        </div>
      )}
    </div>
  )
}
