import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { ChevronLeft, ChevronRight } from 'lucide-react'

/** Client-side pagination (owner addition, 2026-12-05): every list
 * view pages through this hook + controls. A follow-up phase adds
 * server-side pagination to the API; the swap is a data-layer
 * change only — list components consume `pageItems` and render
 * <PaginationControls> with the same props (total, page, pageSize),
 * so only the hook's internals change when the API grows `?page=`. */
export interface PaginationState<T> {
  pageItems: T[]
  page: number
  pageSize: number
  totalPages: number
  total: number
  setPage: (p: number) => void
  setPageSize: (n: number) => void
}

export function usePagination<T>(items: T[], defaultPageSize = 10): PaginationState<T> {
  const [page, setPage] = useState(1)
  const [pageSize, setPageSizeState] = useState(defaultPageSize)
  const total = items.length
  const totalPages = Math.max(1, Math.ceil(total / pageSize))

  // Keep the current page valid when the underlying list shrinks
  // (filters, deletes) or the page size changes.
  useEffect(() => {
    if (page > totalPages) setPage(totalPages)
  }, [page, totalPages])

  const pageItems = useMemo(
    () => items.slice((page - 1) * pageSize, page * pageSize),
    [items, page, pageSize],
  )

  return {
    pageItems,
    page,
    pageSize,
    totalPages,
    total,
    setPage: (p) => setPage(Math.min(Math.max(1, p), totalPages)),
    setPageSize: (n) => {
      setPageSizeState(n)
      setPage(1)
    },
  }
}

/** Server-side pagination (hardening): the list endpoints accept
 * ?page=&page_size= and return the windowed rows plus `total`.
 * This hook owns page/pageSize state, fetches through `fetcher`
 * whenever the page, the size or `deps` change, and returns the
 * same PaginationState shape the controls already consume — with
 * pageItems being the server's window, not a local slice. */
export interface ServerPaginationState<T> extends PaginationState<T> {
  loading: boolean
  reload: () => void
}

export function useServerPagination<T>(
  fetcher: (page: number, pageSize: number) => Promise<{ items: T[]; total: number }>,
  deps: unknown[] = [],
  defaultPageSize = 10,
): ServerPaginationState<T> {
  const [page, setPageState] = useState(1)
  const [pageSize, setPageSizeState] = useState(defaultPageSize)
  const [items, setItems] = useState<T[]>([])
  const [total, setTotal] = useState(0)
  const [loading, setLoading] = useState(true)
  const [nonce, setNonce] = useState(0)
  const fetcherRef = useRef(fetcher)
  fetcherRef.current = fetcher

  const totalPages = Math.max(1, Math.ceil(total / pageSize))

  useEffect(() => {
    let live = true
    setLoading(true)
    fetcherRef
      .current(page, pageSize)
      .then((r) => {
        if (!live) return
        setItems(r.items)
        setTotal(r.total)
      })
      .catch(() => {
        if (live) {
          setItems([])
          setTotal(0)
        }
      })
      .finally(() => {
        if (live) setLoading(false)
      })
    return () => {
      live = false
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [page, pageSize, nonce, ...deps])

  // If the total shrinks below the current page (deletes, filters),
  // step back to the last valid page.
  useEffect(() => {
    if (page > totalPages) setPageState(totalPages)
  }, [page, totalPages])

  const reload = useCallback(() => setNonce((n) => n + 1), [])

  return {
    pageItems: items,
    page,
    pageSize,
    totalPages,
    total,
    loading,
    reload,
    setPage: (p) => setPageState(Math.min(Math.max(1, p), totalPages)),
    setPageSize: (n) => {
      setPageSizeState(n)
      setPageState(1)
    },
  }
}

/** Page-number window: 1 … 4 5 6 … 12 (ellipsis as a gap marker). */
function pageWindow(page: number, totalPages: number): (number | 'gap')[] {
  if (totalPages <= 7) return Array.from({ length: totalPages }, (_, i) => i + 1)
  const keep = new Set([1, 2, totalPages - 1, totalPages, page - 1, page, page + 1])
  const out: (number | 'gap')[] = []
  let last = 0
  for (let p = 1; p <= totalPages; p++) {
    if (!keep.has(p)) continue
    if (last && p - last > 1) out.push('gap')
    out.push(p)
    last = p
  }
  return out
}

export function PaginationControls<T>(props: PaginationState<T>) {
  const { page, pageSize, totalPages, total, setPage, setPageSize } = props
  if (total === 0) return null
  const from = (page - 1) * pageSize + 1
  const to = Math.min(total, page * pageSize)
  return (
    <div className="pagination" data-testid="pagination">
      <span className="sub">
        {from}–{to} of {total}
      </span>
      <span className="spacer" />
      <label className="sub" style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
        Per page
        <select
          className="select"
          style={{ width: 'auto', minHeight: 34, padding: '4px 28px 4px 10px' }}
          value={pageSize}
          onChange={(e) => setPageSize(Number(e.target.value))}
          aria-label="Items per page"
        >
          {[5, 10, 25, 50].map((n) => (
            <option key={n} value={n}>
              {n}
            </option>
          ))}
        </select>
      </label>
      <button type="button" className="btn btn-sm" disabled={page <= 1} onClick={() => setPage(page - 1)} aria-label="Previous page">
        <ChevronLeft size={15} aria-hidden="true" /> Prev
      </button>
      {pageWindow(page, totalPages).map((p, i) =>
        p === 'gap' ? (
          <span key={`gap-${i}`} className="sub" aria-hidden="true">
            …
          </span>
        ) : (
          <button
            key={p}
            type="button"
            className={`btn btn-sm ${p === page ? 'btn-primary' : ''}`}
            aria-current={p === page ? 'page' : undefined}
            onClick={() => setPage(p)}
          >
            {p}
          </button>
        ),
      )}
      <button type="button" className="btn btn-sm" disabled={page >= totalPages} onClick={() => setPage(page + 1)} aria-label="Next page">
        Next <ChevronRight size={15} aria-hidden="true" />
      </button>
    </div>
  )
}
