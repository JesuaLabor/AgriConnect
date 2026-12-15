import React, { lazy, Suspense } from 'react';
import { BrowserRouter, Routes, Route, Navigate } from 'react-router-dom';
import { AuthProvider } from './contexts/AuthContext';
import { ToastProvider } from './contexts/ToastContext';
import { ChatProvider } from './contexts/ChatContext';
import { EventStreamHost } from './components/EventStreamHost';
import { ReconnectingBanner } from './components/ReconnectingBanner';
// import { FloatingChatDock } from './components/chat/FloatingChatDock';
import { ProtectedRoute } from './components/ProtectedRoute';
import { AppLayout } from './components/AppLayout';
import { LoginPage } from './pages/LoginPage';
const RegisterPage = lazy(() => import('./pages/RegisterPage').then((m) => ({ default: m.RegisterPage })));
const ResetPasswordPage = lazy(() => import('./pages/ResetPasswordPage').then((m) => ({ default: m.ResetPasswordPage })));
const VerifyEmailPage = lazy(() => import('./pages/VerifyEmailPage').then((m) => ({ default: m.VerifyEmailPage })));
const PrivacyNoticePage = lazy(() => import('./pages/PrivacyNoticePage').then((m) => ({ default: m.PrivacyNoticePage })));
const CancelDeletionPage = lazy(() => import('./pages/CancelDeletionPage').then((m) => ({ default: m.CancelDeletionPage })));
const DashboardPage = lazy(() => import('./pages/DashboardPage').then((m) => ({ default: m.DashboardPage })));
const MessagesPage = lazy(() => import('./pages/MessagesPage').then((m) => ({ default: m.MessagesPage })));
const ProfilePage = lazy(() => import('./pages/ProfilePage').then((m) => ({ default: m.ProfilePage })));
const SettingsPage = lazy(() => import('./pages/SettingsPage').then((m) => ({ default: m.SettingsPage })));
const ProduceMarketplacePage = lazy(() => import('./pages/ProduceMarketplacePage').then((m) => ({ default: m.ProduceMarketplacePage })));
const ManageProduceListingsPage = lazy(() => import('./pages/ManageProduceListingsPage').then((m) => ({ default: m.ManageProduceListingsPage })));
const ProduceTransactionsPage = lazy(() => import('./pages/ProduceTransactionsPage').then((m) => ({ default: m.ProduceTransactionsPage })));
const SupplyStorePage = lazy(() => import('./pages/SupplyStorePage').then((m) => ({ default: m.SupplyStorePage })));
const SupplyCartPage = lazy(() => import('./pages/SupplyCartPage').then((m) => ({ default: m.SupplyCartPage })));
const CheckoutPage = lazy(() => import('./pages/CheckoutPage').then((m) => ({ default: m.CheckoutPage })));
const ManageSupplyProductsPage = lazy(() => import('./pages/ManageSupplyProductsPage').then((m) => ({ default: m.ManageSupplyProductsPage })));
const SupplyOrdersPage = lazy(() => import('./pages/SupplyOrdersPage').then((m) => ({ default: m.SupplyOrdersPage })));
const MarketPriceMonitoringPage = lazy(() => import('./pages/MarketPriceMonitoringPage').then((m) => ({ default: m.MarketPriceMonitoringPage })));
const ManageMarketPricesPage = lazy(() => import('./pages/ManageMarketPricesPage').then((m) => ({ default: m.ManageMarketPricesPage })));
const LGUFarmVerificationPage = lazy(() => import('./pages/LGUFarmVerificationPage').then((m) => ({ default: m.LGUFarmVerificationPage })));
const MyFarmsPage = lazy(() => import('./pages/MyFarmsPage').then((m) => ({ default: m.MyFarmsPage })));
const FieldReportPage = lazy(() => import('./pages/FieldReportPage').then((m) => ({ default: m.FieldReportPage })));
const FarmFinancialTrackerPage = lazy(() => import('./pages/FarmFinancialTrackerPage').then((m) => ({ default: m.FarmFinancialTrackerPage })));
const GovernmentProgramsPage = lazy(() => import('./pages/GovernmentProgramsPage').then((m) => ({ default: m.GovernmentProgramsPage })));
const ManageGovernmentProgramsPage = lazy(() => import('./pages/ManageGovernmentProgramsPage').then((m) => ({ default: m.ManageGovernmentProgramsPage })));
const CommunityHubPage = lazy(() => import('./pages/CommunityHubPage').then((m) => ({ default: m.CommunityHubPage })));
const GuideEditorPage = lazy(() => import('./pages/GuideEditorPage').then((m) => ({ default: m.GuideEditorPage })));
const CommunityProfilePage = lazy(() => import('./pages/CommunityProfilePage').then((m) => ({ default: m.CommunityProfilePage })));
const PlatformReportsPage = lazy(() => import('./pages/PlatformReportsPage').then((m) => ({ default: m.PlatformReportsPage })));
const CommunityPostDetailPage = lazy(() => import('./pages/CommunityPostDetailPage').then((m) => ({ default: m.CommunityPostDetailPage })));
const LGUDashboardPage = lazy(() => import('./pages/LGUDashboardPage').then((m) => ({ default: m.LGUDashboardPage })));
const SuperAdminApprovalsPage = lazy(() => import('./pages/SuperAdminApprovalsPage').then((m) => ({ default: m.SuperAdminApprovalsPage })));
const LGUAccountApprovalsPage = lazy(() => import('./pages/LGUAccountApprovalsPage').then((m) => ({ default: m.LGUAccountApprovalsPage })));
const AuditTrailPage = lazy(() => import('./pages/AuditTrailPage').then((m) => ({ default: m.AuditTrailPage })));
const PlatformTenantsPage = lazy(() => import('./pages/PlatformTenantsPage').then((m) => ({ default: m.PlatformTenantsPage })));
const CropCatalogPage = lazy(() => import('./pages/CropCatalogPage').then((m) => ({ default: m.CropCatalogPage })));
const PlatformBillingPage = lazy(() => import('./pages/PlatformBillingPage').then((m) => ({ default: m.PlatformBillingPage })));
const BillingPage = lazy(() => import('./pages/BillingPage').then((m) => ({ default: m.BillingPage })));
const InvoicePage = lazy(() => import('./pages/InvoicePage').then((m) => ({ default: m.InvoicePage })));
const TeamPage = lazy(() => import('./pages/TeamPage').then((m) => ({ default: m.TeamPage })));
import { RequirePermission } from './components/RequirePermission';
import { PERM } from './utils/roles';
const AcceptInvitePage = lazy(() => import('./pages/AcceptInvitePage').then((m) => ({ default: m.AcceptInvitePage })));

export const App: React.FC = () => {
  return (
    <BrowserRouter>
      <AuthProvider>
        <ToastProvider>
          <ChatProvider>
            {/* FloatingChatDock excluded from UI in all views as requested */}
            <EventStreamHost />
            <ReconnectingBanner />
            <Suspense fallback={<div role="status" aria-live="polite" className="page-loading">Loading…</div>}>
            <Routes>
              <Route path="/login" element={<LoginPage />} />
              <Route path="/register" element={<RegisterPage />} />
              <Route path="/reset-password" element={<ResetPasswordPage />} />
              <Route path="/accept-invite" element={<AcceptInvitePage />} />
              <Route path="/verify-email" element={<VerifyEmailPage />} />
              <Route path="/privacy" element={<PrivacyNoticePage />} />
              <Route path="/cancel-deletion" element={<CancelDeletionPage />} />
              <Route
                path="/dashboard"
                element={
                  <ProtectedRoute>
                    <AppLayout>
                      <DashboardPage />
                    </AppLayout>
                  </ProtectedRoute>
                }
              />
              <Route
                path="/messages"
                element={
                  <ProtectedRoute>
                    <AppLayout>
                      <MessagesPage />
                    </AppLayout>
                  </ProtectedRoute>
                }
              />
            <Route
              path="/profile"
              element={
                <ProtectedRoute>
                  <AppLayout>
                    <ProfilePage />
                  </AppLayout>
                </ProtectedRoute>
              }
            />
            <Route
              path="/settings"
              element={
                <ProtectedRoute>
                  <AppLayout>
                    <SettingsPage />
                  </AppLayout>
                </ProtectedRoute>
              }
            />

            {/* Produce Marketplace */}
            <Route
              path="/produce"
              element={
                <ProtectedRoute>
                  <AppLayout>
                    <ProduceMarketplacePage />
                  </AppLayout>
                </ProtectedRoute>
              }
            />
            <Route
              path="/produce/manage"
              element={
                <ProtectedRoute>
                  <AppLayout>
                    <ManageProduceListingsPage />
                  </AppLayout>
                </ProtectedRoute>
              }
            />
            <Route
              path="/produce/orders"
              element={
                <ProtectedRoute>
                  <AppLayout>
                    <ProduceTransactionsPage />
                  </AppLayout>
                </ProtectedRoute>
              }
            />

            {/* Agri-Supply Store */}
            <Route
              path="/supply"
              element={
                <ProtectedRoute>
                  <AppLayout>
                    <SupplyStorePage />
                  </AppLayout>
                </ProtectedRoute>
              }
            />
            <Route
              path="/supply/cart"
              element={
                <ProtectedRoute>
                  <AppLayout>
                    <SupplyCartPage />
                  </AppLayout>
                </ProtectedRoute>
              }
            />
            <Route
              path="/cart"
              element={
                <ProtectedRoute>
                  <AppLayout>
                    <SupplyCartPage />
                  </AppLayout>
                </ProtectedRoute>
              }
            />
            <Route
              path="/checkout"
              element={
                <ProtectedRoute>
                  <AppLayout>
                    <CheckoutPage />
                  </AppLayout>
                </ProtectedRoute>
              }
            />
            <Route
              path="/supply/manage"
              element={
                <ProtectedRoute>
                  <AppLayout>
                    <ManageSupplyProductsPage />
                  </AppLayout>
                </ProtectedRoute>
              }
            />
            <Route
              path="/supply/orders"
              element={
                <ProtectedRoute>
                  <AppLayout>
                    <SupplyOrdersPage />
                  </AppLayout>
                </ProtectedRoute>
              }
            />

            {/* Market Price Monitoring */}
            <Route
              path="/market-prices"
              element={
                <ProtectedRoute>
                  <AppLayout>
                    <MarketPriceMonitoringPage />
                  </AppLayout>
                </ProtectedRoute>
              }
            />
            <Route
              path="/price-trends"
              element={
                <ProtectedRoute>
                  <AppLayout>
                    <MarketPriceMonitoringPage initialTab="trends" />
                  </AppLayout>
                </ProtectedRoute>
              }
            />
            <Route
              path="/market-prices/manage"
              element={
                <ProtectedRoute>
                  <AppLayout>
                    <RequirePermission anyOf={[PERM.pricesRecord]}>
                      <ManageMarketPricesPage />
                    </RequirePermission>
                  </AppLayout>
                </ProtectedRoute>
              }
            />

            {/* Field Report (farmers; the page and the API both check the role) */}
            <Route
              path="/field-report"
              element={
                <ProtectedRoute>
                  <AppLayout>
                    <FieldReportPage />
                  </AppLayout>
                </ProtectedRoute>
              }
            />

            {/* My Farms: a farmer marks a farm and sends it to the municipality (the page and the API both check the role) */}
            <Route
              path="/farms"
              element={
                <ProtectedRoute>
                  <AppLayout>
                    <MyFarmsPage />
                  </AppLayout>
                </ProtectedRoute>
              }
            />

            {/* Farm Financial Tracker */}
            <Route
              path="/finances"
              element={
                <ProtectedRoute>
                  <AppLayout>
                    <FarmFinancialTrackerPage />
                  </AppLayout>
                </ProtectedRoute>
              }
            />

            {/* Government Programs */}
            <Route
              path="/programs"
              element={
                <ProtectedRoute>
                  <AppLayout>
                    <GovernmentProgramsPage />
                  </AppLayout>
                </ProtectedRoute>
              }
            />
            <Route
              path="/programs/manage"
              element={
                <ProtectedRoute>
                  <AppLayout>
                    <RequirePermission anyOf={[PERM.programsManage, PERM.applicationsReview]}>
                      <ManageGovernmentProgramsPage />
                    </RequirePermission>
                  </AppLayout>
                </ProtectedRoute>
              }
            />

            {/* Community profiles: your own and other members' */}
            <Route
              path="/community/profile/:id"
              element={
                <ProtectedRoute>
                  <AppLayout>
                    <CommunityProfilePage />
                  </AppLayout>
                </ProtectedRoute>
              }
            />
            <Route
              path="/community/profile"
              element={
                <ProtectedRoute>
                  <AppLayout>
                    <CommunityProfilePage />
                  </AppLayout>
                </ProtectedRoute>
              }
            />

            {/* Community Hub */}
            <Route
              path="/community"
              element={
                <ProtectedRoute>
                  <AppLayout>
                    <CommunityHubPage />
                  </AppLayout>
                </ProtectedRoute>
              }
            />
            <Route
              path="/guides"
              element={
                <ProtectedRoute>
                  <AppLayout>
                    <CommunityHubPage initialTab="guides" />
                  </AppLayout>
                </ProtectedRoute>
              }
            />
            <Route
              path="/community/guides/new"
              element={
                <ProtectedRoute>
                  <AppLayout>
                    <GuideEditorPage />
                  </AppLayout>
                </ProtectedRoute>
              }
            />
            <Route
              path="/community/guides/:id/edit"
              element={
                <ProtectedRoute>
                  <AppLayout>
                    <GuideEditorPage />
                  </AppLayout>
                </ProtectedRoute>
              }
            />
            <Route
              path="/community/posts/:id"
              element={
                <ProtectedRoute>
                  <AppLayout>
                    <CommunityPostDetailPage />
                  </AppLayout>
                </ProtectedRoute>
              }
            />
            <Route
              path="/community/post/:id"
              element={
                <ProtectedRoute>
                  <AppLayout>
                    <CommunityPostDetailPage />
                  </AppLayout>
                </ProtectedRoute>
              }
            />

            {/* LGU Regional Monitoring Dashboard */}
            <Route
              path="/lgu/dashboard"
              element={
                <ProtectedRoute>
                  <AppLayout>
                    <RequirePermission>
                      <LGUDashboardPage />
                    </RequirePermission>
                  </AppLayout>
                </ProtectedRoute>
              }
            />

            {/* Super Admin & LGU Account Approvals */}
            <Route
              path="/admin/approvals"
              element={
                <ProtectedRoute>
                  <AppLayout>
                    <SuperAdminApprovalsPage />
                  </AppLayout>
                </ProtectedRoute>
              }
            />
            <Route
              path="/lgu/approvals"
              element={
                <ProtectedRoute>
                  <AppLayout>
                    <RequirePermission anyOf={[PERM.usersApprove]}>
                      <LGUAccountApprovalsPage />
                    </RequirePermission>
                  </AppLayout>
                </ProtectedRoute>
              }
            />

            {/* Farm Verification (a municipality's team with "Verify farm locations"; the Platform Admin has no access) */}
            <Route
              path="/lgu/farms"
              element={
                <ProtectedRoute>
                  <AppLayout>
                    <RequirePermission anyOf={[PERM.farmsVerify]}>
                      <LGUFarmVerificationPage />
                    </RequirePermission>
                  </AppLayout>
                </ProtectedRoute>
              }
            />

            {/* Audit Trail (Super Admin & LGU Staff; the page redirects other roles) */}
            <Route
              path="/admin/audit"
              element={
                <ProtectedRoute>
                  <AppLayout>
                    <AuditTrailPage />
                  </AppLayout>
                </ProtectedRoute>
              }
            />
            <Route
              path="/lgu/audit"
              element={
                <ProtectedRoute>
                  <AppLayout>
                    <AuditTrailPage />
                  </AppLayout>
                </ProtectedRoute>
              }
            />

            {/* Platform Admin: subscribing municipalities and cities */}
            <Route
              path="/platform/tenants"
              element={
                <ProtectedRoute>
                  <AppLayout>
                    <PlatformTenantsPage />
                  </AppLayout>
                </ProtectedRoute>
              }
            />

            {/* Platform Admin: reports members sent about other members */}
            <Route
              path="/platform/reports"
              element={
                <ProtectedRoute>
                  <AppLayout>
                    <PlatformReportsPage />
                  </AppLayout>
                </ProtectedRoute>
              }
            />

            {/* Platform Admin: plans, billing statements and revenue */}
            <Route
              path="/platform/billing"
              element={
                <ProtectedRoute>
                  <AppLayout>
                    <PlatformBillingPage />
                  </AppLayout>
                </ProtectedRoute>
              }
            />

            {/* A billing statement on its own page, laid out for printing (Platform Admin, or the admin of the billed municipality) */}
            <Route path="/platform/invoices/:id" element={<ProtectedRoute><InvoicePage /></ProtectedRoute>} />
            <Route path="/billing/invoices/:id" element={<ProtectedRoute><InvoicePage /></ProtectedRoute>} />

            {/* A Municipal/City Admin's plan and billing statements */}
            <Route
              path="/billing"
              element={
                <ProtectedRoute>
                  <AppLayout>
                    <BillingPage />
                  </AppLayout>
                </ProtectedRoute>
              }
            />

            {/* Platform Admin: the crop catalog, crop requests and unmatched price names */}
            <Route
              path="/platform/crops"
              element={
                <ProtectedRoute>
                  <AppLayout>
                    <CropCatalogPage />
                  </AppLayout>
                </ProtectedRoute>
              }
            />

            {/* A municipality's team: staff and invitations */}
            <Route
              path="/team"
              element={
                <ProtectedRoute>
                  <AppLayout>
                    <TeamPage />
                  </AppLayout>
                </ProtectedRoute>
              }
            />

            <Route path="*" element={<Navigate to="/dashboard" replace />} />
          </Routes>
            </Suspense>
        </ChatProvider>
      </ToastProvider>
    </AuthProvider>
    </BrowserRouter>
  );
};

export default App;
