// 'super_admin' is the Platform Admin (the stored value is kept); 'tenant_admin' is a municipality's or city's own admin.
export type Role = 'farmer' | 'buyer' | 'supplier' | 'lgu_staff' | 'tenant_admin' | 'super_admin';

export interface User {
  id: string;
  email: string;
  role: Role;
  firstName: string;
  lastName: string;
  phone?: string;
  region?: string;
  province?: string;
  municipality?: string;
  barangay?: string;
  regionCode?: string;
  provinceCode?: string;
  municipalityCode?: string;
  barangayCode?: string;
  address?: string;
  photoUrl?: string;
  // Payment receiving accounts
  gcashNumber?: string;
  gcashName?: string;
  gcashQrUrl?: string;
  mayaNumber?: string;
  mayaName?: string;
  mayaQrUrl?: string;
  bankName?: string;
  bankAccountNo?: string;
  bankAccountName?: string;
  bankQrUrl?: string;
  isVerified?: boolean;
  // Multi-tenant: the municipality/city the account belongs to, and (LGU staff only) what it may do.
  tenantId?: string;
  permissions?: string[];
  /** Job title in the LGU, for example "Municipal Agriculturist". A label only; it grants nothing. */
  position?: string;
  mustSetPassword?: boolean;
  /** The password came from someone else (the first Platform Admin): only changing it is possible until it has been. */
  mustChangePassword?: boolean;
  /** The person has not accepted the current privacy notice. */
  privacyRequired?: boolean;
  status: 'pending' | 'approved' | 'rejected' | 'suspended' | 'deactivated';
  createdAt: string;
  updatedAt: string;
}

export interface AuthResponse {
  token: string;
  user: User;
  /** Two-step sign-in: the password was right but there is no session yet (token is empty). */
  mfaRequired?: boolean;
  challengeToken?: string;
  enrollmentRequired?: boolean;
  enrollmentToken?: string;
}

export interface SessionInfo { id: string; device: string; ip?: string; createdAt: string; lastUsedAt: string; current: boolean }
export interface MfaSetup { secret: string; otpauthUrl: string; qrCode: string }
export interface MfaStatus { enabled: boolean; required: boolean; recoveryCodesLeft: number }

export interface RegisterPayload {
  email: string;
  password: string;
  role: Role;
  firstName: string;
  lastName: string;
  region?: string;
  province?: string;
  municipality?: string;
  barangay?: string;
  /** PSGC code of the most specific place chosen; the server fills the names and codes of every level from it. */
  locationCode?: string;
  /** The person ticked "I accept the privacy notice". */
  acceptPrivacy: boolean;
}

export interface LoginPayload {
  email: string;
  password: string;
}

export interface UpdateProfilePayload {
  firstName?: string;
  lastName?: string;
  position?: string; // applied only to a Municipal/City Admin's own profile
  phone?: string;
  region?: string;
  province?: string;
  municipality?: string;
  barangay?: string;
  /** PSGC code of the most specific place chosen; the server fills the names and codes of every level from it. */
  locationCode?: string;
  address?: string;
  gcashNumber?: string;
  gcashName?: string;
  gcashQrUrl?: string;
  mayaNumber?: string;
  mayaName?: string;
  mayaQrUrl?: string;
  bankName?: string;
  bankAccountNo?: string;
  bankAccountName?: string;
  bankQrUrl?: string;
}

export interface PublicUserProfile {
  id: string;
  firstName: string;
  lastName: string;
  role: Role;
  phone?: string;
  region?: string;
  province?: string;
  municipality?: string;
  barangay?: string;
  /** PSGC code of the most specific place chosen; the server fills the names and codes of every level from it. */
  locationCode?: string;
  address?: string;
  gcashNumber?: string;
  gcashName?: string;
  gcashQrUrl?: string;
  mayaNumber?: string;
  mayaName?: string;
  mayaQrUrl?: string;
  bankName?: string;
  bankAccountNo?: string;
  bankAccountName?: string;
  bankQrUrl?: string;
  /** Which payment methods the person accepts (always sent; the numbers above only to the person and the other side of an order). */
  hasGcash: boolean;
  hasMaya: boolean;
  hasBank: boolean;
}

