// Role-based navigation (UX_REVIEW_PHONE.md P-05): the bottom tabs and the More screen's list, per role.
export type Role = string | undefined;
export interface NavItem { path: string; label: string; icon: string; desc?: string; also?: string[] }

const HOME: NavItem = { path: '/dashboard', label: 'Home', icon: 'home', also: ['/assistant'] };
const CHAT: NavItem = { path: '/messages', label: 'Chat', icon: 'comment' };
const MORE: NavItem = { path: '/more', label: 'More', icon: 'list' };
const MARKET: NavItem = { path: '/marketplace', label: 'Market', icon: 'store', also: ['/market/', '/seller/', '/produce/cart'] };
const CROP_ORDERS: NavItem = { path: '/produce/orders', label: 'Orders', icon: 'receipt', also: ['/produce/transactions', '/orders/produce/'] };

/** Five tabs at most: six left about 60 px each at 360 px. */
export const tabsFor = (role: Role): NavItem[] => {
  if (role === 'farmer' || role === 'buyer') return [HOME, MARKET, CROP_ORDERS, CHAT, MORE];
  if (role === 'supplier') return [HOME,
    { path: '/supply/manage', label: 'My Products', icon: 'package' },
    { path: '/supply/orders', label: 'Orders', icon: 'receipt', also: ['/orders/supply/'] }, CHAT, MORE];
  // Staff and administrators do their work on the website; the phone keeps talking to members.
  return [HOME, { path: '/community', label: 'Community', icon: 'message', also: ['/people'] }, CHAT, { path: '/profile', label: 'Profile', icon: 'user' }];
};

/** Everything that is not a tab, for the More screen (members only). */
export const moreFor = (role: Role): NavItem[] => {
  const farmer = role === 'farmer';
  const buys = farmer || role === 'buyer';
  const items: (NavItem | false)[] = [
    farmer && { path: '/programs', label: 'Programs', icon: 'government', desc: 'Open programs and your applications' },
    farmer && { path: '/farms', label: 'My Farms', icon: 'map', desc: 'Mark your farms for checking' },
    farmer && { path: '/financial', label: 'Finances', icon: 'money', desc: 'Income and expenses' },
    { path: '/prices', label: 'Market prices', icon: 'trend', desc: 'Prices and alerts' },
    role === 'supplier' && { path: '/supply', label: 'Store', icon: 'store', desc: 'The store as buyers see it', also: ['/store/'] },
    buys && { path: '/supply', label: 'Supplies', icon: 'tractor', desc: 'Seeds, fertilizer and tools', also: ['/store/'] },
    buys && { path: '/supply/orders', label: 'Supply orders', icon: 'package', desc: 'What you bought from suppliers', also: ['/orders/supply/'] },
    { path: '/community', label: 'Community', icon: 'message', desc: 'Posts from farmers and your municipality', also: ['/people'] },
    { path: '/guides', label: 'Field guides', icon: 'book', desc: 'How-to guides' },
    { path: '/profile', label: 'Profile', icon: 'user', desc: 'Your account, privacy and devices' },
  ];
  return items.filter((i): i is NavItem => !!i);
};

const matches = (path: string, i: NavItem) => path === i.path || path.startsWith(i.path + "/") || (i.also || []).some((p) => (p.endsWith('/') ? path.startsWith(p) : path === p || path.startsWith(p + '/')));

/** The tab to mark as current: a direct match, else More when the screen is one of its items. */
export const activeTab = (path: string, role: Role): string | undefined => {
  const tabs = tabsFor(role);
  const exact = tabs.find((t) => path === t.path);
  if (exact) return exact.path;
  const hit = tabs.find((t) => matches(path, t));
  if (hit) return hit.path;
  if (tabs.some((t) => t.path === '/more') && moreFor(role).some((i) => matches(path, i))) return '/more';
  return undefined;
};
