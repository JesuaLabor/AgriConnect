// The crop rotation planner (GET /api/rotation-planner/crops, POST .../suggest, POST .../apply). Mirrors backend/internal/models/rotation.go.

export type RotationGoal = 'save_water' | 'build_soil' | 'lower_risk' | 'earn_more' | 'save_labor';

export interface RotationSuggestPayload {
  /** One to three goals, most important first. */
  goals: RotationGoal[];
  /** Calendar month 1 to 12 the plan starts in. */
  startMonth: number;
  /** Key of the crop just harvested (from the crops list); its plant family cannot come first. */
  previousCrop?: string;
}

export interface RotationApplyPayload {
  startMonth: number;
  previousCrop?: string;
  /** Crop keys in order; the server works out the dates. */
  crops: string[];
}

export interface RotationCrop {
  key: string;
  name: string;
  localNames: string[];
}

export interface RotationCropsResponse {
  crops: RotationCrop[];
  reviewed: boolean;
  note: string;
  disclaimer: string;
}

export interface RotationStep {
  crop: string;
  name: string;
  /** Months after the plan's first month. */
  startIdx: number;
  months: number;
  /** Calendar months 1 to 12. */
  plantMonth: number;
  harvestMonth: number;
}

/** Relative levels 1 (low) to 3 (high). For waterUse, climateRisk and labor lower is easier; for soilHealth and income higher is better. */
export interface RotationLevels {
  waterUse: number;
  soilHealth: number;
  climateRisk: number;
  labor: number;
  income: number;
}

export interface RotationOption {
  steps: RotationStep[];
  levels: RotationLevels;
  score: number;
  why: string[];
  families: number;
}

export interface RotationSuggestResponse {
  startMonth: number;
  startYear: number;
  options: RotationOption[];
  /** False until an agronomist has signed the data off: the screen must say so. */
  reviewed: boolean;
  note: string;
  disclaimer: string;
}

export interface RotationApplyResponse {
  created: import('./farmCalendar').FarmActivity[];
  /** Activities that were already on the calendar. */
  skipped: number;
}
