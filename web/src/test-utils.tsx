// Shared test helpers for the redesigned (routed) frontend: render a
// page inside a MemoryRouter with a stubbed AppContext and the toast
// provider, so page tests don't need the whole <App/> tree.
import { render } from '@testing-library/react'
import type { ReactNode } from 'react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { AppContext, type AppData } from './app/AppContext'
import { ToastProvider } from './app/Toasts'

export function baseApp(overrides: Partial<AppData> = {}): AppData {
  return {
    account: null,
    booted: true,
    pool: null,
    workloads: [],
    balances: {},
    runtime: null,
    suspension: null,
    ticketUnread: 0,
    refresh: async () => {},
    logout: async () => {},
    ...overrides,
  }
}

export function renderPage(
  ui: ReactNode,
  opts: { app?: Partial<AppData>; route?: string; path?: string } = {},
) {
  const initial = opts.route ?? '/'
  return render(
    <AppContext.Provider value={baseApp(opts.app)}>
      <ToastProvider>
        <MemoryRouter initialEntries={[initial]}>
          {opts.path ? (
            <Routes>
              <Route path={opts.path} element={ui} />
            </Routes>
          ) : (
            ui
          )}
        </MemoryRouter>
      </ToastProvider>
    </AppContext.Provider>,
  )
}
