import { App as AntApp } from 'antd'
import { lazy, Suspense } from 'react'
import { BrowserRouter, Navigate, Route, Routes } from 'react-router-dom'
import { PageLoader } from './components/PageLoader'
import { ProtectedRoute } from './components/ProtectedRoute'

const DashboardPage = lazy(() =>
  import('./pages/DashboardPage').then((m) => ({ default: m.DashboardPage })),
)
const ApartmentsPage = lazy(() =>
  import('./pages/ApartmentsPage').then((m) => ({ default: m.ApartmentsPage })),
)
const RoomsPage = lazy(() =>
  import('./pages/RoomsPage').then((m) => ({ default: m.RoomsPage })),
)
const ApartmentFinancePage = lazy(() =>
  import('./pages/ApartmentFinancePage').then((m) => ({
    default: m.ApartmentFinancePage,
  })),
)
const BillTemplatePage = lazy(() =>
  import('./pages/BillTemplatePage').then((m) => ({
    default: m.BillTemplatePage,
  })),
)
const BillHistoryPage = lazy(() =>
  import('./pages/BillHistoryPage').then((m) => ({
    default: m.BillHistoryPage,
  })),
)
const ReservationTemplatePage = lazy(() =>
  import('./pages/ReservationTemplatePage').then((m) => ({
    default: m.ReservationTemplatePage,
  })),
)
const MoveInBillTemplatePage = lazy(() =>
  import('./pages/MoveInBillTemplatePage').then((m) => ({
    default: m.MoveInBillTemplatePage,
  })),
)
const LineSettingsPage = lazy(() =>
  import('./pages/LineSettingsPage').then((m) => ({ default: m.LineSettingsPage })),
)
const LineUsersPage = lazy(() =>
  import('./pages/LineUsersPage').then((m) => ({ default: m.LineUsersPage })),
)
const MoveOutRequestsPage = lazy(() =>
  import('./pages/MoveOutRequestsPage').then((m) => ({
    default: m.MoveOutRequestsPage,
  })),
)
const SlipTestPage = lazy(() =>
  import('./pages/SlipTestPage').then((m) => ({ default: m.SlipTestPage })),
)
const MembersPage = lazy(() =>
  import('./pages/MembersPage').then((m) => ({ default: m.MembersPage })),
)
const PublicBillPage = lazy(() =>
  import('./pages/PublicBillPage').then((m) => ({ default: m.PublicBillPage })),
)
const LoginPage = lazy(() =>
  import('./pages/LoginPage').then((m) => ({ default: m.LoginPage })),
)
const RegisterPage = lazy(() =>
  import('./pages/RegisterPage').then((m) => ({ default: m.RegisterPage })),
)

function App() {
  return (
    <AntApp>
      <BrowserRouter>
        <Suspense fallback={<PageLoader />}>
          <Routes>
            <Route path="/login" element={<LoginPage />} />
            <Route path="/register" element={<RegisterPage />} />

            <Route
              path="/"
              element={
                <ProtectedRoute>
                  <DashboardPage />
                </ProtectedRoute>
              }
            />
            <Route
              path="/apartments"
              element={
                <ProtectedRoute>
                  <ApartmentsPage />
                </ProtectedRoute>
              }
            />
            <Route
              path="/apartments/:id/rooms"
              element={
                <ProtectedRoute>
                  <RoomsPage />
                </ProtectedRoute>
              }
            />
            <Route
              path="/apartments/:id/finance"
              element={
                <ProtectedRoute>
                  <ApartmentFinancePage />
                </ProtectedRoute>
              }
            />
            <Route
              path="/apartments/:id/bill-template"
              element={
                <ProtectedRoute>
                  <BillTemplatePage />
                </ProtectedRoute>
              }
            />
            <Route
              path="/apartments/:id/reservation-template"
              element={
                <ProtectedRoute>
                  <ReservationTemplatePage />
                </ProtectedRoute>
              }
            />
            <Route
              path="/apartments/:id/move-in-template"
              element={
                <ProtectedRoute>
                  <MoveInBillTemplatePage />
                </ProtectedRoute>
              }
            />
            <Route
              path="/apartments/:id/bills"
              element={
                <ProtectedRoute>
                  <BillHistoryPage />
                </ProtectedRoute>
              }
            />
            <Route
              path="/apartments/:id/line-settings"
              element={
                <ProtectedRoute>
                  <LineSettingsPage />
                </ProtectedRoute>
              }
            />
            <Route
              path="/apartments/:id/line-users"
              element={
                <ProtectedRoute>
                  <LineUsersPage />
                </ProtectedRoute>
              }
            />
            <Route
              path="/apartments/:id/move-out-requests"
              element={
                <ProtectedRoute>
                  <MoveOutRequestsPage />
                </ProtectedRoute>
              }
            />
            <Route
              path="/apartments/:id/slip-test"
              element={
                <ProtectedRoute>
                  <SlipTestPage />
                </ProtectedRoute>
              }
            />
            <Route
              path="/apartments/:id/members"
              element={
                <ProtectedRoute>
                  <MembersPage />
                </ProtectedRoute>
              }
            />

            {/* Public route — auth comes from the signed token in the URL. */}
            <Route path="/b/:token" element={<PublicBillPage />} />

            <Route path="*" element={<Navigate to="/" replace />} />
          </Routes>
        </Suspense>
      </BrowserRouter>
    </AntApp>
  )
}

export default App
