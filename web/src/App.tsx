import type { ReactNode } from 'react'
import { BrowserRouter, Link, Navigate, Route, Routes, useLocation } from 'react-router-dom'
import { ArrowLeft } from 'lucide-react'
import { getToken } from './api'
import { AppProvider, useApp } from './app/AppContext'
import { ToastProvider } from './app/Toasts'
import Shell from './app/Shell'
import { LoadingState } from './app/ui'
import { LoginPage, RegisterPage } from './pages/Auth'
import DashboardPage from './pages/Dashboard'
import WorkloadListPage from './pages/workloads/List'
import WorkloadCreatePage from './pages/workloads/Create'
import WorkloadDetailPage from './pages/workloads/Detail'
import WalletPage from './pages/Wallet'
import MembershipPage from './pages/Membership'
import StorePage from './pages/Store'
import ClaimsPage from './pages/Claims'
import StandingPage from './pages/Standing'
import SettingsPage from './pages/Settings'
import ActivityPage from './pages/Activity'
import TicketListPage from './pages/tickets/List'
import TicketCreatePage from './pages/tickets/Create'
import TicketDetailPage from './pages/tickets/Detail'
import AdminConsolePage from './pages/admin/Console'
import AdminAuditPage from './pages/admin/Audit'
import NodesPage from './pages/admin/Nodes'
import AdminSettingsPage from './pages/admin/Settings'
import AdminProvidersPage from './pages/admin/Providers'
import AdminRolesPage from './pages/admin/Roles'
import AdminTemplatesPage from './pages/admin/Templates'
import AdminStoreItemsPage from './pages/admin/StoreItems'
import AdminFraudPage from './pages/admin/Fraud'
import StatusPage from './pages/Status'
import LegalPage from './pages/Legal'
import NotFoundPage from './pages/NotFound'

/** Route root: real client-side routing with react-router.
 * BrowserRouter since the hardening phase: the Go server now
 * serves the SPA with a history fallback (scp.SPAHandler), so
 * clean path URLs survive refresh and deep links. Old hash URLs
 * (/#/…) are rewritten once by the shim in main.tsx. Route map:
 *   /login /register /status /terms /privacy /aup   (public)
 *   /  dashboard
 *   /workloads  /workloads/new  /workloads/:id
 *   /wallet /membership /store /claims /standing /activity
 *   /tickets  /tickets/new  /tickets/:id
 *   /admin  /admin/audit  /admin/nodes  /admin/settings
 *   /admin/providers  /admin/roles  /admin/templates
 *   /admin/store-items  /admin/fraud
 *   *  404
 */
function RequireAuth() {
  const { account, booted } = useApp()
  const location = useLocation()
  if (!booted) return <LoadingState label="Loading…" />
  if (!getToken() || !account) {
    return <Navigate to="/login" replace state={{ from: location.pathname }} />
  }
  return <Shell />
}

function RequireAdmin({ children }: { children: ReactNode }) {
  const { account } = useApp()
  if (account && account.role !== 'admin') return <Navigate to="/" replace />
  return <>{children}</>
}

/** Public layout for the status/legal/404 pages when signed out —
 * the same pages render inside the shell when signed in. */
function PublicLayout({ children }: { children: ReactNode }) {
  const { account } = useApp()
  return (
    <div className="public-wrap">
      <div className="public-inner">
        <Link to={account ? '/' : '/login'} className="btn btn-sm with-icon">
          <ArrowLeft size={15} aria-hidden="true" /> {account ? 'Back to dashboard' : 'Back to sign in'}
        </Link>
        <div style={{ marginTop: 18 }}>{children}</div>
      </div>
    </div>
  )
}

/** Status/legal/404 live both ways: inside the shell when signed
 * in, in the public layout when signed out — one route each. */
function DualPage({ children }: { children: ReactNode }) {
  const { account, booted } = useApp()
  if (!booted) return <LoadingState label="Loading…" />
  if (account) return <Shell>{children}</Shell>
  return <PublicLayout>{children}</PublicLayout>
}

export default function App() {
  return (
    <ToastProvider>
      <AppProvider>
        <BrowserRouter>
          <Routes>
            <Route path="/login" element={<LoginPage />} />
            <Route path="/register" element={<RegisterPage />} />
            <Route path="/status" element={<DualPage><StatusPage /></DualPage>} />
            <Route path="/terms" element={<DualPage><LegalPage doc="terms" /></DualPage>} />
            <Route path="/privacy" element={<DualPage><LegalPage doc="privacy" /></DualPage>} />
            <Route path="/aup" element={<DualPage><LegalPage doc="aup" /></DualPage>} />

            <Route element={<RequireAuth />}>
              <Route index element={<DashboardPage />} />
              <Route path="/workloads" element={<WorkloadListPage />} />
              <Route path="/workloads/new" element={<WorkloadCreatePage />} />
              <Route path="/workloads/:id" element={<WorkloadDetailPage />} />
              <Route path="/wallet" element={<WalletPage />} />
              <Route path="/membership" element={<MembershipPage />} />
              <Route path="/store" element={<StorePage />} />
              <Route path="/claims" element={<ClaimsPage />} />
              <Route path="/standing" element={<StandingPage />} />
              <Route path="/activity" element={<ActivityPage />} />
              <Route path="/settings" element={<SettingsPage />} />
              <Route path="/tickets" element={<TicketListPage />} />
              <Route path="/tickets/new" element={<TicketCreatePage />} />
              <Route path="/tickets/:id" element={<TicketDetailPage />} />
              <Route
                path="/admin"
                element={
                  <RequireAdmin>
                    <AdminConsolePage />
                  </RequireAdmin>
                }
              />
              <Route
                path="/admin/audit"
                element={
                  <RequireAdmin>
                    <AdminAuditPage />
                  </RequireAdmin>
                }
              />
              <Route
                path="/admin/nodes"
                element={
                  <RequireAdmin>
                    <NodesPage />
                  </RequireAdmin>
                }
              />
              <Route
                path="/admin/settings"
                element={
                  <RequireAdmin>
                    <AdminSettingsPage />
                  </RequireAdmin>
                }
              />
              <Route
                path="/admin/providers"
                element={
                  <RequireAdmin>
                    <AdminProvidersPage />
                  </RequireAdmin>
                }
              />
              <Route
                path="/admin/roles"
                element={
                  <RequireAdmin>
                    <AdminRolesPage />
                  </RequireAdmin>
                }
              />
              <Route
                path="/admin/templates"
                element={
                  <RequireAdmin>
                    <AdminTemplatesPage />
                  </RequireAdmin>
                }
              />
              <Route
                path="/admin/store-items"
                element={
                  <RequireAdmin>
                    <AdminStoreItemsPage />
                  </RequireAdmin>
                }
              />
              <Route
                path="/admin/fraud"
                element={
                  <RequireAdmin>
                    <AdminFraudPage />
                  </RequireAdmin>
                }
              />
              <Route path="*" element={<NotFoundPage />} />
            </Route>

            <Route
              path="*"
              element={
                <DualPage>
                  <NotFoundPage home="/login" />
                </DualPage>
              }
            />
          </Routes>
        </BrowserRouter>
      </AppProvider>
    </ToastProvider>
  )
}
