import React, { useEffect } from 'react';
import { Link, useLocation } from 'react-router-dom';
import { useAuth } from '../contexts/AuthContext';
import { isLguRole } from '../utils/roles';

export interface BreadcrumbInfo {
  parent: string;
  parentPath?: string;
  current: string;
  /** The browser-tab title when it should differ from `current` (the market prices page shows the region in its breadcrumb). */
  title?: string;
}

// eslint-disable-next-line react/only-export-components -- reviewed: exported next to the component that uses it
export const getBreadcrumbs = (pathname: string, role?: string): BreadcrumbInfo => {
  if (pathname === '/dashboard') {
    if (isLguRole(role) || role === 'lgu_officer' || role === 'lgu') {
      return { parent: 'LGU Portal', parentPath: '/dashboard', current: 'Overview' };
    }
    if (role === 'super_admin') {
      return { parent: 'Platform Governance', parentPath: '/dashboard', current: 'Overview' };
    }
    return { parent: 'Dashboard', parentPath: '/dashboard', current: 'Overview' };
  }

  if (pathname === '/messages') {
    return { parent: 'Dashboard', parentPath: '/dashboard', current: 'Messages & Inquiries' };
  }

  if (pathname === '/platform/tenants') {
    return { parent: 'Platform Governance', parentPath: '/dashboard', current: 'Municipalities' };
  }

  if (pathname === '/platform/billing') {
    return { parent: 'Platform Governance', parentPath: '/dashboard', current: 'Billing' };
  }

  if (pathname === '/billing') {
    return { parent: 'LGU Tools', parentPath: '/dashboard', current: 'Billing and plan' };
  }

  if (pathname === '/platform/crops') {
    return { parent: 'Platform Governance', parentPath: '/dashboard', current: 'Crop Catalog' };
  }

  if (pathname === '/team') {
    return { parent: 'LGU Tools', parentPath: '/dashboard', current: 'Team & Invites' };
  }

  if (pathname === '/produce/manage') {
    return { parent: 'Marketplace', parentPath: '/produce', current: 'My Crop Listings' };
  }

  if (pathname === '/produce/orders') {
    return {
      parent: 'Marketplace',
      parentPath: '/produce',
      current: role === 'farmer' ? 'Orders & Sales' : 'My Orders',
    };
  }

  if (pathname.startsWith('/produce')) {
    return { parent: 'Marketplace', parentPath: '/produce', current: 'Produce Directory' };
  }

  if (pathname === '/market-prices/manage') {
    if (isLguRole(role) || role === 'lgu_officer' || role === 'lgu') {
      return { parent: 'LGU Tools', parentPath: '/market-prices/manage', current: 'Manage Price Benchmarks' };
    }
    if (role === 'super_admin') {
      return { parent: 'Platform Governance', parentPath: '/market-prices/manage', current: 'Manage Price Benchmarks' };
    }
    return { parent: 'Market Prices', parentPath: '/market-prices', current: 'Manage Benchmarks' };
  }

  if (pathname === '/price-trends') {
    return { parent: 'Market Prices', parentPath: '/market-prices', current: 'Price Trends' };
  }

  if (pathname.startsWith('/market-prices')) {
    return { parent: 'Market Prices', parentPath: '/market-prices', current: 'Northern Mindanao', title: 'Market Prices' };
  }

  if (pathname === '/programs/manage') {
    if (isLguRole(role) || role === 'lgu_officer' || role === 'lgu') {
      return { parent: 'LGU Tools', parentPath: '/programs/manage', current: 'Government Programs' };
    }
    if (role === 'super_admin') {
      return { parent: 'Platform Governance', parentPath: '/programs/manage', current: 'Manage Government Programs' };
    }
    return { parent: 'Government Programs', parentPath: '/programs', current: 'Manage Programs' };
  }

  if (pathname.startsWith('/programs')) {
    return { parent: 'Government Programs', parentPath: '/programs', current: 'Available Programs' };
  }

  if (pathname === '/supply/cart') {
    return { parent: 'Marketplace', parentPath: '/supply', current: 'Shopping Cart' };
  }

  if (pathname === '/supply/manage') {
    return { parent: 'Marketplace', parentPath: '/supply', current: 'Manage Products' };
  }

  if (pathname === '/supply/orders') {
    return {
      parent: 'Marketplace',
      parentPath: '/supply',
      current: role === 'supplier' ? 'Customer Orders' : role === 'farmer' ? 'Orders & Sales' : 'My Orders',
    };
  }

  if (pathname.startsWith('/supply')) {
    return { parent: 'Marketplace', parentPath: '/supply', current: 'Agri Supplies' };
  }

  if (pathname === '/field-report') {
    return { parent: 'My Farm', parentPath: '/field-report', current: 'Field Report' };
  }

  if (pathname === '/farms') {
    return { parent: 'My Farm', parentPath: '/farms', current: 'My Farms' };
  }

  if (pathname === '/finances') {
    return { parent: 'Farm Manager', parentPath: '/finances', current: 'Financial Tracker' };
  }

  if (pathname === '/guides') {
    return { parent: 'Community Hub', parentPath: '/community', current: 'Guides' };
  }

  if (pathname.startsWith('/community/posts')) {
    return { parent: 'Community Hub', parentPath: '/community', current: 'Post Discussion' };
  }

  if (pathname.startsWith('/community/profile')) {
    return { parent: 'Community Hub', parentPath: '/community', current: 'Profile' };
  }

  if (pathname.startsWith('/community')) {
    return { parent: 'Community Hub', parentPath: '/community', current: 'Feed' };
  }

  if (pathname === '/lgu/dashboard') {
    return { parent: 'LGU Monitoring', parentPath: '/lgu/dashboard', current: 'Regional Dashboard' };
  }

  if (pathname === '/admin/approvals') {
    return { parent: 'Platform Governance', parentPath: '/admin/approvals', current: 'Staff & Approvals' };
  }

  if (pathname === '/lgu/farms') {
    return { parent: 'LGU Governance', parentPath: '/lgu/farms', current: 'Farm Verification' };
  }

  if (pathname === '/lgu/approvals') {
    return { parent: 'LGU Governance', parentPath: '/lgu/approvals', current: 'Account Approvals' };
  }

  if (pathname === '/admin/audit') {
    return { parent: 'Platform Governance', parentPath: '/admin/approvals', current: 'Audit Trail' };
  }

  if (pathname === '/lgu/audit') {
    return { parent: 'LGU Governance', parentPath: '/lgu/approvals', current: 'Audit Trail' };
  }

  if (pathname === '/profile') {
    return { parent: 'Account', parentPath: '/profile', current: 'Profile' };
  }

  if (pathname === '/settings') {
    return { parent: 'Account', parentPath: '/settings', current: 'Settings' };
  }

  const segment = pathname.replace(/^\//, '').split('/')[0];
  const capitalized = segment ? segment.charAt(0).toUpperCase() + segment.slice(1) : 'Dashboard';
  return { parent: capitalized, parentPath: pathname, current: 'Overview' };
};

export const BreadcrumbTrail: React.FC = () => {
  const { user } = useAuth();
  const location = useLocation();
  const breadcrumb = getBreadcrumbs(location.pathname, user?.role);

  // Each page has its own title, so a screen reader (and the browser tab and history) says where you are (WCAG 2.4.2).
  const pageName = breadcrumb.title ?? breadcrumb.current;
  useEffect(() => {
    document.title = pageName ? `${pageName} · AgriConnect` : 'AgriConnect';
  }, [pageName]);

  return (
    <div className={`breadcrumb-trail-wrapper${breadcrumb.parent === 'Community Hub' ? ' breadcrumb-community' : ''}`}>
      <div className="breadcrumb-trail-container">
        <nav aria-label="Breadcrumb" className="breadcrumb-trail-nav">
          <Link
            to={breadcrumb.parentPath || '/dashboard'}
            className="breadcrumb-trail-parent"
            style={{ minHeight: 'unset', display: 'inline-flex', alignItems: 'center', whiteSpace: 'nowrap' }}
          >
            {breadcrumb.parent}
          </Link>

          <span
            className="breadcrumb-trail-separator"
            aria-hidden="true"
            style={{ display: 'inline-flex', alignItems: 'center', margin: '0 6px', userSelect: 'none' }}
          >
            ›
          </span>

          <span
            className="breadcrumb-trail-current"
            aria-current="page"
            style={{ display: 'inline-flex', alignItems: 'center', whiteSpace: 'nowrap' }}
          >
            {breadcrumb.current}
          </span>
        </nav>
      </div>
    </div>
  );
};
