import type { Role, User } from '../types/auth';

/** Permissions of a municipality's team (mirrors backend models/permissions.go). */
export const PERM = {
  usersApprove: 'users.approve',
  usersInvite: 'users.invite',
  programsManage: 'programs.manage',
  applicationsReview: 'applications.review',
  pricesRecord: 'prices.record',
  auditView: 'audit.view',
  staffManage: 'staff.manage',
  guidesManage: 'guides.manage',
  farmsVerify: 'farms.verify',
  aiUse: 'ai.use',
  billingView: 'billing.view',
  dataExport: 'data.export',
} as const;

/** True for a municipality's own team: its admin and its LGU staff. */
export const isLguRole = (role?: Role | string | null): boolean => role === 'lgu_staff' || role === 'tenant_admin';

/**
 * Whether the user may use a feature. The Platform Admin and a Municipal/City Admin hold every permission;
 * LGU staff only the ones assigned to them. The server enforces the same rules, this only hides controls.
 */
export const hasPermission = (user: User | null | undefined, perm: string): boolean => {
  if (!user) return false;
  if (user.role === 'super_admin' || user.role === 'tenant_admin') return true;
  return user.role === 'lgu_staff' && (user.permissions ?? []).includes(perm);
};

export const ROLE_LABELS: Record<string, string> = {
  farmer: 'Farmer',
  buyer: 'Buyer',
  supplier: 'Supplier',
  lgu_staff: 'LGU Staff',
  tenant_admin: 'Municipal / City Admin',
  super_admin: 'Platform Admin',
};

export const roleLabel = (role?: Role | string | null): string => (role ? ROLE_LABELS[role] ?? role : '');

/** What each staff permission lets a person do, in plain words (the order is the order shown in forms). */
export const STAFF_PERMISSIONS: { key: string; label: string; help: string }[] = [
  { key: PERM.usersApprove, label: 'Approve accounts', help: 'Approve, reject and suspend farmers, buyers and suppliers' },
  { key: PERM.usersInvite, label: 'Invite people', help: 'Invite farmers, buyers and suppliers by email' },
  { key: PERM.programsManage, label: 'Manage programs', help: 'Post programs and upload beneficiary lists' },
  { key: PERM.applicationsReview, label: 'Review applications', help: 'Approve or reject program applications' },
  { key: PERM.pricesRecord, label: 'Record market prices', help: 'Record daily crop prices' },
  { key: PERM.auditView, label: 'View audit trail', help: 'See who did what in this municipality' },
  { key: PERM.guidesManage, label: 'Publish field guides', help: 'Write and publish Learn & Field Guides for this municipality’s members' },
  { key: PERM.farmsVerify, label: 'Verify farm locations', help: 'See the farms farmers marked on the map and verify or send them back' },
  { key: PERM.aiUse, label: 'Use the AI assistant', help: 'Ask the assistant about the platform and this municipality (it never sees members’ personal data)' },
];

export const PERMISSION_LABELS: Record<string, string> = Object.fromEntries(STAFF_PERMISSIONS.map((p) => [p.key, p.label]));

/** Named bundles of permissions (mirrors backend models.PermissionPresets). */
export const STAFF_PRESETS: { key: string; label: string; help: string; permissions: string[] }[] = [
  { key: 'approver', label: 'Approver', help: 'Approves accounts and invites people', permissions: [PERM.usersApprove, PERM.usersInvite] },
  { key: 'program_officer', label: 'Program officer', help: 'Runs programs and reviews applications', permissions: [PERM.programsManage, PERM.applicationsReview] },
  { key: 'price_encoder', label: 'Price encoder', help: 'Records market prices', permissions: [PERM.pricesRecord] },
  { key: 'guide_editor', label: 'Guide editor', help: 'Writes and publishes field guides', permissions: [PERM.guidesManage] },
  { key: 'farm_verifier', label: 'Farm verifier', help: 'Verifies the farms farmers mark on the map', permissions: [PERM.farmsVerify] },
  { key: 'viewer', label: 'Viewer', help: 'Can read the audit trail', permissions: [PERM.auditView] },
  { key: 'full', label: 'Full staff access', help: 'Everything except managing staff and the AI assistant', permissions: STAFF_PERMISSIONS.map((p) => p.key).filter((k) => k !== PERM.aiUse) },
];

/**
 * Common LGU positions offered as suggestions. A position is only a label: picking one pre-selects the matching
 * permission preset when nothing is chosen yet, and the admin can change it. Nothing is granted by the title.
 */
export const STAFF_POSITIONS: { label: string; preset: string }[] = [
  { label: 'Municipal Agriculturist', preset: 'full' },
  { label: 'City Agriculturist', preset: 'full' },
  { label: 'Assistant Agriculturist', preset: 'full' },
  { label: 'Agricultural Program Coordinator', preset: 'program_officer' },
  { label: 'Agricultural Technologist', preset: 'program_officer' },
  { label: 'Agricultural Technician', preset: 'approver' },
  { label: 'Administrative Aide', preset: 'approver' },
  { label: 'Market Price Encoder', preset: 'price_encoder' },
  { label: 'Data Encoder', preset: 'price_encoder' },
  { label: 'Records Officer', preset: 'viewer' },
  { label: 'Municipal Planning Officer', preset: 'viewer' },
];

export const MAX_POSITION_LENGTH = 80;

/** "Municipal / City Admin · Municipal Agriculturist": the role, followed by the job title when there is one. */
export const roleWithPosition = (role?: Role | string | null, position?: string): string =>
  [roleLabel(role), position].filter(Boolean).join(' · ');
