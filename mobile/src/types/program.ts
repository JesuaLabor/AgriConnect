// Copy of packages/shared/src/types/program.ts
/** A draft is unpublished: only the municipality's team sees it (see /api/programs/drafts). */
export type ProgramStatus = 'open' | 'closed' | 'draft';

/** 'application' (default; missing means the same) or a PDF list of beneficiaries. */
export type ProgramType = 'application' | 'beneficiary_list';

/** The PDF attached to a beneficiary-list program (the file itself is fetched with programApi.downloadList). */
export interface ProgramList {
  fileName: string;
  size: number;
  version: number;
  uploadedAt: string;
}

export type ApplicationStatus = 'submitted' | 'under_review' | 'approved' | 'rejected';

export interface GovernmentProgram {
  id: string;
  title: string;
  description: string;
  agency: string;
  imageUrl?: string;
  municipality?: string;
  province?: string;
  region?: string;
  /** PSGC codes of the program's place (no municipality code = open to every municipality). */
  municipalityCode?: string;
  regionCode?: string;
  eligibilityCriteria: string[];
  requiredDocuments: string[];
  deadline: string;
  status: ProgramStatus;
  type?: ProgramType;
  list?: ProgramList;
  /** Applicants must apply with a farm their municipality has verified. */
  requireVerifiedFarm?: boolean;
  createdBy?: string;
  createdAt: string;
  updatedAt: string;
}

export interface ProgramApplication {
  id: string;
  programId: string;
  farmerId: string;
  farmerName: string;
  farmerPhone?: string;
  farmerRegion?: string;
  farmerProvince?: string;
  farmerMunicipality?: string;
  farmSizeHectares: number;
  cropsGrown: string[];
  rsbsaNumber?: string;
  submittedDocs: string[];
  status: ApplicationStatus;
  remarks?: string;
  reviewedBy?: string;
  submittedAt: string;
  createdAt: string;
  updatedAt: string;
  programTitle?: string;
  /** Set when the applicant applied with a farm: whether it was verified then, and (for reviewers) what it is now. Never an outline. */
  farmVerifiedAtApply?: boolean;
  farm?: { name: string; areaHa: number; barangay?: string; crops?: string[]; verified: boolean };
}

export interface CreateProgramPayload {
  title: string;
  description: string;
  agency: string;
  imageUrl?: string;
  eligibilityCriteria: string[];
  requiredDocuments: string[];
  deadline?: string;
  type?: ProgramType;
  requireVerifiedFarm?: boolean;
}

export interface SubmitApplicationPayload {
  rsbsaNumber?: string;
  farmSizeHectares: number;
  cropsGrown: string[];
  submittedDocs: string[];
  /** Apply with one of my farms: its size and crops replace the two fields above. */
  farmId?: string;
}

export interface ReviewApplicationPayload {
  status: ApplicationStatus;
  remarks: string;
}
