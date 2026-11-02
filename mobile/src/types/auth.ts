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
  status: 'pending' | 'approved' | 'rejected';
  /** The person has not accepted the current privacy notice. */
  privacyRequired?: boolean;
  createdAt: string;
  updatedAt: string;
}

export interface AuthResponse {
  token: string;
  user: User;
  /** Only the Android app receives this (the browser gets it as an httpOnly cookie). */
  refreshToken?: string;
  /** Two-step sign-in: the password was right but there is no session yet (token is empty). */
  mfaRequired?: boolean;
  challengeToken?: string;
  enrollmentRequired?: boolean;
  enrollmentToken?: string;
}

export interface MfaSetup { secret: string; otpauthUrl: string; qrCode: string }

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
  phone?: string;
  region?: string;
  province?: string;
  municipality?: string;
  barangay?: string;
  /** PSGC code of the most specific place chosen; the server fills the names and codes of every level from it. */
  locationCode?: string;
  address?: string;
}
