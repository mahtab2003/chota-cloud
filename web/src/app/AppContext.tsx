import { createContext, useCallback, useContext, useEffect, useState, type ReactNode } from 'react'
import { api, getToken, setToken, type Account, type Pool, type RuntimeStatus, type Suspension, type Workload } from '../api'

/** Global session data (redesign): the shell and pages share one
 * read model — account, pool, Runtime, suspension, balances,
 * workloads and the ticket unread count — refreshed on demand and
 * polled every 15s for the live sidebar meters, exactly as the
 * pre-redesign App did. Tests inject a stub value via the exported
 * context. */
export interface AppData {
  account: Account | null
  booted: boolean
  pool: Pool | null
  runtime: RuntimeStatus | null
  suspension: Suspension | null
  balances: Record<string, number>
  workloads: Workload[]
  ticketUnread: number
  refresh: () => Promise<void>
  logout: () => Promise<void>
}

export const AppContext = createContext<AppData>({
  account: null,
  booted: false,
  pool: null,
  runtime: null,
  suspension: null,
  balances: {},
  workloads: [],
  ticketUnread: 0,
  refresh: async () => {},
  logout: async () => {},
})

export const useApp = () => useContext(AppContext)

export function AppProvider({ children }: { children: ReactNode }) {
  const [account, setAccount] = useState<Account | null>(null)
  const [booted, setBooted] = useState(false)
  const [pool, setPool] = useState<Pool | null>(null)
  const [runtime, setRuntime] = useState<RuntimeStatus | null>(null)
  const [suspension, setSuspension] = useState<Suspension | null>(null)
  const [balances, setBalances] = useState<Record<string, number>>({})
  const [workloads, setWorkloads] = useState<Workload[]>([])
  const [ticketUnread, setTicketUnread] = useState(0)

  const refresh = useCallback(async () => {
    if (!getToken()) {
      setAccount(null)
      return
    }
    try {
      const [me, p, w, wal] = await Promise.all([api.me(), api.pool(), api.workloads(), api.wallet()])
      setAccount(me)
      setPool(p.pool)
      setRuntime(p.runtime)
      setSuspension(p.suspension)
      setWorkloads(w.workloads)
      setBalances(wal.balances)
      api.ticketsUnread().then((u) => setTicketUnread(u.unread)).catch(() => {})
    } catch {
      setToken(null)
      setAccount(null)
    }
  }, [])

  useEffect(() => {
    refresh().finally(() => setBooted(true))
    const t = setInterval(refresh, 15000) // live pool meters
    return () => clearInterval(t)
  }, [refresh])

  const logout = useCallback(async () => {
    await api.logout().catch(() => {})
    setToken(null)
    setAccount(null)
    setPool(null)
    setWorkloads([])
    setBalances({})
  }, [])

  return (
    <AppContext.Provider
      value={{ account, booted, pool, runtime, suspension, balances, workloads, ticketUnread, refresh, logout }}
    >
      {children}
    </AppContext.Provider>
  )
}
