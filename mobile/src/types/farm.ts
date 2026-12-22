// Copy of packages/shared/src/types/farm.ts
export type FarmStatus = 'draft' | 'submitted' | 'verified' | 'rejected';

/** A photo or PDF attached to a farm. `url` is a signed link that works for thirty minutes (open it, never store it). */
export interface FarmEvidence {
  url: string;
  name: string;
  kind: 'photo' | 'document';
  addedAt: string;
}

export const MAX_FARM_EVIDENCE = 5;

/** A farmer's own view of a marked farm. */
export interface Farm {
  id: string;
  farmerId: string;
  name: string;
  /** [longitude, latitude] corners. */
  ring: [number, number][];
  areaHa: number;
  barangay?: string;
  crops?: string[];
  status: FarmStatus;
  version: number;
  submittedAt?: string;
  decidedAt?: string;
  decisionNote?: string;
  visited?: string;
  evidence?: FarmEvidence[];
  /** True when a municipality verifier drew it with the farmer. The farmer still checks and sends it. */
  assisted?: boolean;
  /** Set on the verifier's own list of assisted drafts. */
  farmerName?: string;
  createdAt: string;
  updatedAt: string;
}

export interface FarmPayload {
  name: string;
  ring: [number, number][];
  crops: string[];
  /** The files to keep. Leave it out to change nothing; the list replaces the attached files. */
  evidence?: { url: string; name: string }[];
}

/** The pilot funnel in numbers: farms by stage and program applications (never names, people or outlines). */
export interface FarmFunnel {
  submitted: number;
  verified: number;
  sentBack: number;
  applications: number;
  applicationsWithFarm: number;
  decided30d: number;
  /** Median hours from sending to the team's decision, farms decided in the last 30 days; null when none. */
  medianDecisionHours: number | null;
}

/** The municipality's verified farms in numbers (never names or outlines). */
export interface FarmStats {
  /** Days the municipality aims to decide a sent farm in (1 to 30). */
  targetDays?: number;
  funnel?: FarmFunnel;
  farms: number;
  areaHa: number;
  byBarangay: { code?: string; name: string; farms: number; areaHa: number }[];
  byCrop: { crop: string; farms: number }[];
}

export type CheckResult = 'ok' | 'flag' | 'unavailable';

export interface FarmCheck {
  key: 'valid_shape' | 'overlap' | 'size' | 'shape' | 'boundary';
  result: CheckResult;
  message: string;
}

/** What the municipality's verifiers see of a submitted farm. */
export interface TeamFarm {
  id: string;
  farmerId: string;
  farmerName: string;
  name: string;
  ring: [number, number][];
  centroid: [number, number];
  areaHa: number;
  barangay?: string;
  crops?: string[];
  status: FarmStatus;
  version: number;
  submittedAt?: string;
  decidedAt?: string;
  decisionNote?: string;
  visited?: string;
  checks: FarmCheck[];
  evidence?: FarmEvidence[];
}
