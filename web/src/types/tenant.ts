import type { User } from './auth';
import type { Subscription } from './billing';

export type TenantStatus = 'trial' | 'active' | 'suspended' | 'cancelled';

export interface TenantContact {
  name?: string;
  email?: string;
  phone?: string;
}

export interface Tenant {
  id: string;
  name: string;
  type: 'municipality' | 'city';
  region: string;
  province?: string;
  municipality: string;
  status: TenantStatus;
  plan?: string;
  seatLimit: number; // 0 = unlimited
  trialEndsAt?: string;
  activatedAt?: string;
  suspendedAt?: string;
  contact: TenantContact;
  createdAt: string;
}

export interface TenantSummary extends Tenant {
  effectiveStatus: TenantStatus;
  staffCount: number;
  memberCount: number;
  pendingCount: number;
  adminEmail?: string;
  /** Billing arrangement (Platform Admin only). */
  subscription: Subscription;
  /** The Platform Admin switched the AI assistant off for this tenant. */
  aiDisabled?: boolean;
}

export interface TenantMe {
  tenant: Tenant;
  effectiveStatus: TenantStatus;
  seatsUsed: number;
  permissions: string[];
}

export interface InviteResult {
  email: string;
  status: 'invited' | 'approved' | 'failed';
  error?: string;
  userId?: string;
  /** Present only when no email could be delivered; share it with the person directly. */
  inviteLink?: string;
}

export interface CreateTenantPayload {
  name: string;
  type: 'municipality' | 'city';
  region: string;
  province: string;
  municipality: string;
  /** PSGC code of the city or municipality; the server fills the names and codes from it. */
  locationCode?: string;
  plan?: string;
  seatLimit?: number;
  status?: 'trial' | 'active';
  trialDays?: number;
  contact?: TenantContact;
  admin?: { email: string; firstName: string; lastName: string; position?: string };
}

export interface UpdateTenantPayload {
  name?: string;
  plan?: string;
  seatLimit?: number;
  extendTrialDays?: number;
  contact?: TenantContact;
}

export interface CreateStaffPayload {
  email: string;
  firstName: string;
  lastName: string;
  position?: string;
  preset?: string;
  permissions?: string[];
}

export interface InviteMemberPayload {
  email: string;
  firstName: string;
  lastName: string;
  role: 'farmer' | 'buyer' | 'supplier';
  barangay?: string;
}

export type StaffMember = User;
