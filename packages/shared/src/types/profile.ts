import type { Role } from './auth';

export type ProfileVisibility = 'members' | 'municipality';

/** What a member wrote about themselves; sent to the owner only, for the edit form. */
export interface ProfileSettings {
  headline: string;
  bio: string;
  crops: string[];
  showBarangay: boolean;
  visibility: ProfileVisibility;
  coverUrl: string;
  openTo: string[];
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
  coverUrl?: string;
  openTo?: string[];
  followers: number;
  following: number;
  isFollowing: boolean;
  /** You blocked this person. */
  isBlocked: boolean;
  /** Which "open to" chips your role may switch on (yours only). */
  openToChoices?: string[];
  settings?: ProfileSettings;
}

export const OPEN_TO_LABEL: Record<string, string> = {
  selling_produce: 'Selling produce',
  buying_supplies: 'Buying farm supplies',
  buying_produce: 'Looking to buy produce',
  selling_supplies: 'Selling supplies',
};

export interface ProfileOffer {
  id: string;
  kind: 'crop' | 'product';
  name: string;
  category?: string;
  price: number;
  unit: string;
  quantity: number;
  image?: string;
}

export interface PersonResult {
  id: string;
  name: string;
  role: Role;
  photoUrl?: string;
  municipality?: string;
  headline?: string;
}

export interface BlockedPerson {
  id: string;
  name: string;
  photoUrl?: string;
}

export type ReportReason = 'spam' | 'harassment' | 'fake' | 'inappropriate' | 'other';
export const REPORT_REASONS: { key: ReportReason; label: string }[] = [
  { key: 'spam', label: 'Spam or scam' },
  { key: 'harassment', label: 'Harassment or bullying' },
  { key: 'fake', label: 'Fake account or false information' },
  { key: 'inappropriate', label: 'Inappropriate content' },
  { key: 'other', label: 'Something else' },
];

export interface MemberReport {
  id: string;
  reporterId: string;
  reporterName: string;
  targetId: string;
  targetName: string;
  targetRole: Role;
  reason: ReportReason;
  note?: string;
  status: 'open' | 'resolved';
  resolutionNote?: string;
  createdAt: string;
  resolvedAt?: string;
}

export type ProfilePayload = Partial<ProfileSettings>;
