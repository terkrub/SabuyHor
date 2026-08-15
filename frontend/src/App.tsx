import { App as AntApp } from "antd";
import { lazy, Suspense } from "react";
import { BrowserRouter, Navigate, Route, Routes } from "react-router-dom";
import { AccountLayout } from "./components/AccountLayout";
import { AdminLayout } from "./components/AdminLayout";
import { ApartmentLayout } from "./components/ApartmentLayout";
import { ErrorBoundary } from "./components/ErrorBoundary";
import { PageLoader } from "./components/PageLoader";
import { ProtectedRoute } from "./components/ProtectedRoute";
import { ArticlePage } from "./pages/ArticlePage";
import { BlogIndexPage } from "./pages/BlogIndexPage";
import { FeaturesPage } from "./pages/FeaturesPage";
import { LandingPage } from "./pages/LandingPage";
import { PricingPage } from "./pages/PricingPage";

const DashboardPage = lazy(() =>
  import("./pages/DashboardPage").then((m) => ({ default: m.DashboardPage })),
);
const ApartmentsPage = lazy(() =>
  import("./pages/ApartmentsPage").then((m) => ({ default: m.ApartmentsPage })),
);
const TopupPage = lazy(() =>
  import("./pages/TopupPage").then((m) => ({ default: m.TopupPage })),
);
const ApartmentOverviewPage = lazy(() =>
  import("./pages/ApartmentOverviewPage").then((m) => ({
    default: m.ApartmentOverviewPage,
  })),
);
const RoomsPage = lazy(() =>
  import("./pages/RoomsPage").then((m) => ({ default: m.RoomsPage })),
);
const ApartmentFinancePage = lazy(() =>
  import("./pages/ApartmentFinancePage").then((m) => ({
    default: m.ApartmentFinancePage,
  })),
);
const BillTemplatePage = lazy(() =>
  import("./pages/BillTemplatePage").then((m) => ({
    default: m.BillTemplatePage,
  })),
);
const BillHistoryPage = lazy(() =>
  import("./pages/BillHistoryPage").then((m) => ({
    default: m.BillHistoryPage,
  })),
);
const ReservationTemplatePage = lazy(() =>
  import("./pages/ReservationTemplatePage").then((m) => ({
    default: m.ReservationTemplatePage,
  })),
);
const MoveInBillTemplatePage = lazy(() =>
  import("./pages/MoveInBillTemplatePage").then((m) => ({
    default: m.MoveInBillTemplatePage,
  })),
);
const LineSettingsPage = lazy(() =>
  import("./pages/LineSettingsPage").then((m) => ({
    default: m.LineSettingsPage,
  })),
);
const MeterApiPage = lazy(() =>
  import("./pages/MeterApiPage").then((m) => ({ default: m.MeterApiPage })),
);
const LineUsersPage = lazy(() =>
  import("./pages/LineUsersPage").then((m) => ({ default: m.LineUsersPage })),
);
const TenantRequestsPage = lazy(() =>
  import("./pages/TenantRequestsPage").then((m) => ({
    default: m.TenantRequestsPage,
  })),
);
const SlipTestPage = lazy(() =>
  import("./pages/SlipTestPage").then((m) => ({ default: m.SlipTestPage })),
);
const SlipReviewPage = lazy(() =>
  import("./pages/SlipReviewPage").then((m) => ({ default: m.SlipReviewPage })),
);
const MembersPage = lazy(() =>
  import("./pages/MembersPage").then((m) => ({ default: m.MembersPage })),
);
const PublicBillPage = lazy(() =>
  import("./pages/PublicBillPage").then((m) => ({ default: m.PublicBillPage })),
);
const PublicLeaseSignPage = lazy(() =>
  import("./pages/PublicLeaseSignPage").then((m) => ({
    default: m.PublicLeaseSignPage,
  })),
);
const LeaseTemplatePage = lazy(() =>
  import("./pages/LeaseTemplatePage").then((m) => ({
    default: m.LeaseTemplatePage,
  })),
);
const LeaseContractsPage = lazy(() =>
  import("./pages/LeaseContractsPage").then((m) => ({
    default: m.LeaseContractsPage,
  })),
);
const LoginPage = lazy(() =>
  import("./pages/LoginPage").then((m) => ({ default: m.LoginPage })),
);
const RegisterPage = lazy(() =>
  import("./pages/RegisterPage").then((m) => ({ default: m.RegisterPage })),
);
const ForgotPasswordPage = lazy(() =>
  import("./pages/ForgotPasswordPage").then((m) => ({
    default: m.ForgotPasswordPage,
  })),
);
const AdminDashboardPage = lazy(() =>
  import("./pages/AdminDashboardPage").then((m) => ({
    default: m.AdminDashboardPage,
  })),
);
const AdminUsersPage = lazy(() =>
  import("./pages/AdminUsersPage").then((m) => ({ default: m.AdminUsersPage })),
);
const AdminConfigPage = lazy(() =>
  import("./pages/AdminConfigPage").then((m) => ({
    default: m.AdminConfigPage,
  })),
);
const GuidePage = lazy(() =>
  import("./pages/GuidePage").then((m) => ({ default: m.GuidePage })),
);
const TermsPage = lazy(() =>
  import("./pages/LegalPages").then((m) => ({ default: m.TermsPage })),
);
const PrivacyPage = lazy(() =>
  import("./pages/LegalPages").then((m) => ({ default: m.PrivacyPage })),
);
const DpaPage = lazy(() =>
  import("./pages/LegalPages").then((m) => ({ default: m.DpaPage })),
);

function App() {
  return (
    <AntApp>
      <BrowserRouter>
        {/* Inside BrowserRouter so the error card's navigation still works, and
            OUTSIDE Suspense so a throw during a lazy chunk's first render is
            caught too. Without this a single unguarded read anywhere unmounts
            the whole tree and the user sees a blank white page. */}
        <ErrorBoundary area="app">
          <Suspense fallback={<PageLoader />}>
            <Routes>
              {/* Public marketing landing (SEO entry point). Logged-in visitors
                are redirected to the app from inside the page. */}
              <Route path="/" element={<LandingPage />} />
              <Route path="/features" element={<FeaturesPage />} />
              <Route path="/pricing" element={<PricingPage />} />
              <Route path="/blog" element={<BlogIndexPage />} />
              <Route path="/blog/guide/:slug" element={<GuidePage />} />
              <Route path="/blog/:slug" element={<ArticlePage />} />
              <Route path="/login" element={<LoginPage />} />
              <Route path="/register" element={<RegisterPage />} />
              <Route path="/forgot-password" element={<ForgotPasswordPage />} />

              {/* Public legal pages — readable before sign-up. */}
              <Route path="/terms" element={<TermsPage />} />
              <Route path="/privacy" element={<PrivacyPage />} />
              <Route path="/dpa" element={<DpaPage />} />

              {/* Public route — auth comes from the signed token in the URL. */}
              <Route path="/b/:token" element={<PublicBillPage />} />
              <Route path="/sign/:token" element={<PublicLeaseSignPage />} />

              {/* Everything below is gated by ProtectedRoute (one auth gate for
                the whole app) and split into two layouts: a light top bar for
                account-level pages, and the apartment workspace shell. */}
              <Route element={<ProtectedRoute />}>
                <Route element={<AccountLayout />}>
                  <Route path="/dashboard" element={<DashboardPage />} />
                  <Route path="/apartments" element={<ApartmentsPage />} />
                  <Route path="/credits" element={<TopupPage />} />
                </Route>

                <Route path="/apartments/:id" element={<ApartmentLayout />}>
                  <Route index element={<ApartmentOverviewPage />} />
                  <Route path="rooms" element={<RoomsPage />} />
                  <Route path="finance" element={<ApartmentFinancePage />} />
                  <Route path="bills" element={<BillHistoryPage />} />
                  <Route path="bill-template" element={<BillTemplatePage />} />
                  <Route path="create-bill" element={<BillTemplatePage />} />
                  <Route
                    path="reservation-template"
                    element={<ReservationTemplatePage />}
                  />
                  <Route
                    path="move-in-template"
                    element={<MoveInBillTemplatePage />}
                  />
                  <Route
                    path="lease-contracts"
                    element={<LeaseContractsPage />}
                  />
                  <Route
                    path="lease-template"
                    element={<LeaseTemplatePage />}
                  />
                  <Route path="line-settings" element={<LineSettingsPage />} />
                  <Route path="meter-api" element={<MeterApiPage />} />
                  <Route path="line-users" element={<LineUsersPage />} />
                  <Route
                    path="move-out-requests"
                    element={<TenantRequestsPage />}
                  />
                  <Route path="slip-test" element={<SlipTestPage />} />
                  <Route path="slip-review" element={<SlipReviewPage />} />
                  <Route path="members" element={<MembersPage />} />
                </Route>

                {/* Platform back-office — gated by the user's isAdmin flag inside
                  AdminLayout (and independently by the backend allowlist). */}
                <Route element={<AdminLayout />}>
                  <Route path="/admin" element={<AdminDashboardPage />} />
                  <Route path="/admin/users" element={<AdminUsersPage />} />
                  <Route path="/admin/config" element={<AdminConfigPage />} />
                </Route>
              </Route>

              <Route path="*" element={<Navigate to="/" replace />} />
            </Routes>
          </Suspense>
        </ErrorBoundary>
      </BrowserRouter>
    </AntApp>
  );
}

export default App;
