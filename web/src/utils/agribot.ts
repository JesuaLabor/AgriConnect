import type { AiInviteDraft, AiProgramDraft } from '../types/ai';

/**
 * Where each AgriBot page button goes. The server sends only a key from its own list; the path comes from this map, so a message
 * can never send someone to an address of its choosing. A key that is not here does nothing.
 */
export const AGRIBOT_PAGES: Record<string, string> = {
  dashboard: '/dashboard',
  profile: '/profile',
  settings: '/settings',
  market_prices: '/market-prices',
  marketplace: '/produce',
  community: '/community',
  messages: '/messages',
  account_approvals: '/lgu/approvals',
  audit_trail: '/lgu/audit',
  manage_programs: '/programs/manage',
  record_prices: '/market-prices/manage',
  team: '/team',
  billing: '/billing',
  programs: '/programs',
  my_listings: '/produce/manage',
  farm_manager: '/finances',
  orders: '/produce/orders',
  manage_products: '/supply/manage',
  customer_orders: '/supply/orders',
  platform_tenants: '/platform/tenants',
  platform_billing: '/platform/billing',
  crop_catalog: '/platform/crops',
  unmatched_places: '/platform/places',
  platform_audit: '/admin/audit',
  staff_approvals: '/admin/approvals',
};

const DRAFT_KEY = 'agribot_program_draft';

/** Keeps a draft for the program form to pick up on the next page. */
export const storeProgramDraft = (draft: AiProgramDraft): void => {
  try {
    sessionStorage.setItem(DRAFT_KEY, JSON.stringify(draft));
  } catch {
    /* storage blocked: the form opens empty */
  }
};

const strings = (v: unknown, max: number): string[] => (Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string').slice(0, 8).map((x) => x.slice(0, max)) : []);

/** Reads the draft once and removes it. Whatever is stored is checked again here; anything that does not fit is dropped. */
export const takeProgramDraft = (): AiProgramDraft | null => {
  try {
    const raw = sessionStorage.getItem(DRAFT_KEY);
    sessionStorage.removeItem(DRAFT_KEY);
    if (!raw) return null;
    const d = JSON.parse(raw);
    if (!d || typeof d.title !== 'string' || !d.title.trim()) return null;
    return {
      title: d.title.slice(0, 120),
      description: typeof d.description === 'string' ? d.description.slice(0, 1000) : '',
      agency: typeof d.agency === 'string' ? d.agency.slice(0, 100) : '',
      type: d.type === 'beneficiary_list' ? 'beneficiary_list' : 'application',
      deadline: typeof d.deadline === 'string' && /^\d{4}-\d{2}-\d{2}$/.test(d.deadline) ? d.deadline : '',
      eligibility: strings(d.eligibility, 160),
      requiredDocuments: strings(d.requiredDocuments, 160),
    };
  } catch {
    return null;
  }
};

const INVITE_KEY = 'agribot_invite_draft';

/** Keeps an invitation draft (one person) for the Team page to pick up. */
export const storeInviteDraft = (draft: AiInviteDraft): void => {
  try {
    sessionStorage.setItem(INVITE_KEY, JSON.stringify(draft));
  } catch {
    /* storage blocked: the form opens empty */
  }
};

/** Reads the invitation draft once and removes it, checking it again. Anything that does not fit is dropped. */
export const takeInviteDraft = (): AiInviteDraft | null => {
  try {
    const raw = sessionStorage.getItem(INVITE_KEY);
    sessionStorage.removeItem(INVITE_KEY);
    if (!raw) return null;
    const d = JSON.parse(raw);
    const text = (v: unknown, max: number): string => (typeof v === 'string' ? v.trim().slice(0, max) : '');
    const email = text(d?.email, 200);
    if (!/^\S+@\S+\.\S+$/.test(email) || !['farmer', 'buyer', 'supplier'].includes(d?.role)) return null;
    const firstName = text(d.firstName, 60);
    const lastName = text(d.lastName, 60);
    if (!firstName || !lastName) return null;
    return { email, firstName, lastName, role: d.role, barangay: text(d.barangay, 100) };
  } catch {
    return null;
  }
};
