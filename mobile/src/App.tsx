import React from 'react';
import { BrowserRouter, Routes, Route, Navigate, useLocation } from 'react-router-dom';
import { AuthProvider, useAuth } from './contexts/AuthContext';
import { OfflineProvider } from './contexts/OfflineContext';
import { OfflineBanner } from './components/OfflineBanner';
import { ReconnectingBanner, ReconnectingScreen } from './components/ReconnectingBanner';
import { EventStreamHost } from './components/EventStreamHost';
import { BottomTabBar } from './components/BottomTabBar';
import { LoginScreen } from './screens/LoginScreen';
import { RegisterScreen } from './screens/RegisterScreen';
import { DashboardScreen } from './screens/DashboardScreen';
import { ProfileScreen } from './screens/ProfileScreen';
import { ConversationsScreen } from './screens/ConversationsScreen';
import { AssistantScreen } from './screens/AssistantScreen';
import { ChatScreen } from './screens/ChatScreen';
import { OrdersScreen } from './screens/OrdersScreen';
import { OrderDetailScreen } from './screens/OrderDetailScreen';
import { ProduceCartScreen } from './screens/ProduceCartScreen';
import { SellerScreen } from './screens/SellerScreen';
import { MarketplaceScreen } from './screens/MarketplaceScreen';
import { CommunityScreen } from './screens/CommunityScreen';
import { MemberProfileScreen } from './screens/MemberProfileScreen';
import { PeopleScreen } from './screens/PeopleScreen';
import { SupplyStoreScreen } from './screens/SupplyStoreScreen';
import { FinancialTrackerScreen } from './screens/FinancialTrackerScreen';
import { AcceptInviteScreen } from './screens/AcceptInviteScreen';
import { VerifyEmailScreen } from './screens/VerifyEmailScreen';
import { PrivacyScreen } from './screens/PrivacyScreen';
import { CancelDeletionScreen } from './screens/CancelDeletionScreen';
import { ConsentScreen } from './screens/ConsentScreen';
import { PricesScreen } from './screens/PricesScreen';
import { GuidesScreen } from './screens/GuidesScreen';
import { ProgramsScreen } from './screens/programs/ProgramsScreen';
import { ApplyScreen } from './screens/programs/ApplyScreen';
import { MyApplicationsScreen } from './screens/programs/MyApplicationsScreen';
import { MyFarmsScreen } from './screens/farms/MyFarmsScreen';
import { FarmEditorScreen } from './screens/farms/FarmEditorScreen';
import { MoreScreen } from './screens/MoreScreen';
import { MyProductsScreen } from './screens/MyProductsScreen';
import { Icon } from './components/Icon';

const TITLES: [RegExp, string][] = [
  [/^\/dashboard/, 'Home'], [/^\/(marketplace|market\/)/, 'Market'], [/^\/produce\/cart/, 'Crop cart'], [/^\/(supply\/)?orders|^\/produce\/(orders|transactions)|^\/supply\/orders/, 'Orders'],  [/^\/produce/, 'Orders'], [/^\/community/, 'Community'], [/^\/people\/?$/, 'Find people'],
  [/^\/people\//, 'Profile'], [/^\/(supply$|store\/)/, 'Supplies'], [/^\/seller\//, 'Seller'], [/^\/messages/, 'Messages'], [/^\/assistant/, 'AgriBot'], [/^\/profile/, 'My account'], [/^\/financial/, 'Farm finances'], [/^\/prices/, 'Market prices'],
  [/^\/guides/, 'Field guides'], [/^\/programs\/applications/, 'My applications'], [/^\/programs\/[^/]+\/apply/, 'Apply to a program'], [/^\/programs/, 'Programs'], [/^\/farms\/new/, 'Mark a farm'], [/^\/farms\/[^/]+\/edit/, 'Change a farm'], [/^\/farms/, 'My Farms'], [/^\/verify-email/, 'Confirm your e-mail'], [/^\/privacy/, 'Privacy notice'], [/^\/cancel-deletion/, 'Keep your account'], [/^\/more/, 'More'], [/^\/supply\/manage/, 'My Products'],
];

/** Each screen has its own title, so a screen reader (and the task switcher) says where you are. */
const PageTitle: React.FC = () => {
  const { pathname } = useLocation();
  React.useEffect(() => {
    const name = TITLES.find(([re]) => re.test(pathname))?.[1];
    document.title = name ? `${name} · AgriConnect` : 'AgriConnect';
  }, [pathname]);
  return null;
};

const AppRoutes: React.FC = () => {
  const { user, loading, reconnecting, retryRestore } = useAuth();

  if (loading) {
    return (
      <div className="loading-screen">
        <div className="loading-logo"><Icon name="crop" /></div>
        <div className="loading-title">AgriConnect</div>
        <div className="loading-sub">Loading your farm dashboard...</div>
      </div>
    );
  }

  // The app opened and the server could not be reached yet: the session may be fine, so do not send the person to the sign-in screen
  if (!user && reconnecting) return <ReconnectingScreen onRetry={retryRestore} />;

  if (!user) {
    return (
      <Routes>
        <Route path="/login" element={<LoginScreen />} />
        <Route path="/register" element={<RegisterScreen />} />
        <Route path="/accept-invite" element={<AcceptInviteScreen />} />
        <Route path="/verify-email" element={<VerifyEmailScreen />} />
        <Route path="/privacy" element={<PrivacyScreen />} />
        <Route path="/cancel-deletion" element={<CancelDeletionScreen />} />
        <Route path="*" element={<Navigate to="/login" replace />} />
      </Routes>
    );
  }

  // Until the current privacy notice is accepted, only the notice is shown (the server refuses everything else too).
  if (user.privacyRequired) return <ConsentScreen />;

  return (
    <div className="app-shell">
      <PageTitle />
      <OfflineBanner />
      <ReconnectingBanner />
      <div className="screen-content">
        <Routes>
          <Route path="/dashboard" element={<DashboardScreen />} />
          <Route path="/marketplace" element={<MarketplaceScreen />} />
          <Route path="/market/:id" element={<MarketplaceScreen />} />
          <Route path="/assistant" element={<AssistantScreen />} />
          <Route path="/messages" element={<ConversationsScreen />} />
          <Route path="/messages/:id" element={<ChatScreen />} />
          <Route path="/supply/orders" element={<OrdersScreen />} />
          <Route path="/supply/manage" element={<MyProductsScreen />} />
          <Route path="/orders/:kind/:id" element={<OrderDetailScreen />} />
          <Route path="/produce/cart" element={<ProduceCartScreen />} />
          <Route path="/produce/orders" element={<OrdersScreen />} />
          <Route path="/produce/transactions" element={<OrdersScreen />} />
          <Route path="/community" element={<CommunityScreen />} />
          <Route path="/people" element={<PeopleScreen />} />
          <Route path="/people/:id" element={<MemberProfileScreen />} />
          <Route path="/supply" element={<SupplyStoreScreen />} />
          <Route path="/store/:id" element={<SupplyStoreScreen />} />
          <Route path="/seller/:id" element={<SellerScreen />} />
          <Route path="/profile" element={<ProfileScreen />} />
          <Route path="/more" element={<MoreScreen />} />
          <Route path="/financial" element={<FinancialTrackerScreen />} />
          <Route path="/prices" element={<PricesScreen />} />
          <Route path="/guides" element={<GuidesScreen />} />
          <Route path="/programs" element={<ProgramsScreen />} />
          <Route path="/programs/applications" element={<MyApplicationsScreen />} />
          <Route path="/programs/:id" element={<ProgramsScreen />} />
          <Route path="/programs/:id/apply" element={<ApplyScreen />} />
          <Route path="/farms" element={<MyFarmsScreen />} />
          <Route path="/farms/new" element={<FarmEditorScreen />} />
          <Route path="/farms/:id/edit" element={<FarmEditorScreen />} />
          <Route path="/accept-invite" element={<AcceptInviteScreen />} />
          <Route path="/verify-email" element={<VerifyEmailScreen />} />
          <Route path="/cancel-deletion" element={<CancelDeletionScreen />} />
          <Route path="*" element={<Navigate to="/dashboard" replace />} />
        </Routes>
      </div>
      <BottomTabBar />
    </div>
  );
};

const App: React.FC = () => (
  <BrowserRouter>
    <AuthProvider>
      <OfflineProvider>
        <EventStreamHost />
        <AppRoutes />
      </OfflineProvider>
    </AuthProvider>
  </BrowserRouter>
);

export default App;
