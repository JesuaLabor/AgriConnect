import type { Role } from './auth';

export type ProfileVisibility = 'members' | 'municipality';

/** What a member wrote about themselves; sent to the owner only, for the edit form. */
export interface ProfileSettings {
  headline: string;
  bio: string;
  crops: string[];
  showBarangay: boolean;
  visibility: ProfileVisibility;
}

/** What anyone signed in may see of a person. Contact details and payment details are never part of it. */
export interface PublicProfile {
  id: string;
  name: string;
  role: Role;
  position?: string;
  photoUrl?: string;
  isVerified: boolean;
  headline?: string;
  bio?: string;
  crops?: string[];
  province?: string;
  municipality?: string;
  barangay?: string;
  memberSince: string;
  postCount: number;
  isMe: boolean;
  settings?: ProfileSettings;
}

export type ProfilePayload = Partial<ProfileSettings>;
