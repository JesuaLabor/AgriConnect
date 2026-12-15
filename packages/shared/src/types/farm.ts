export type FarmStatus = 'draft' | 'submitted' | 'verified' | 'rejected';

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
  createdAt: string;
  updatedAt: string;
}

export interface FarmPayload {
  name: string;
  ring: [number, number][];
  crops: string[];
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
}
