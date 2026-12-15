// Answer of POST /api/field-report/analyze (backend/internal/models/field_report.go and fieldreport/analysis.go).
export type FieldCrop = 'rice' | 'corn' | 'sugarcane' | 'unclear';
export type FieldConfidence = 'low' | 'medium' | 'high' | '';
export type FieldHealthStatus = 'good' | 'needs_a_look' | 'stressed' | 'resting' | 'unknown';
export type FieldWatchStatus = 'none' | 'watch' | 'alert' | 'no_data';

export interface FieldObservation {
  date: string;
  cloud: number;
  clearPct: number;
  ndvi: number;
  waterPct: number;
  barePct: number;
  pixels: number;
  spread: number;
  edgeOnly?: boolean;
}

/** Present when the field was read pixel by pixel (about 1.2 ha and up). Shares are 0 to 1 of the readable pixels. */
export interface FieldPixels {
  verdict: 'field' | 'partly' | 'mixed' | 'unclear';
  cells: number;
  readable: number;
  shares: Partial<Record<'rice' | 'corn' | 'sugarcane', number>>;
  /** The field's pixels as rows of letters, north at the top: r rice, c corn, s sugarcane, u read but no crop, . not read, space outside. A shape, never a place. */
  map?: { rows: string[] };
}

export interface FieldAnalysis {
  pixels?: FieldPixels;
  /** Whether the outline can be read as one field: ok, small (few pixels away from its edge) or mixed (it seems to cover more than one kind of land). */
  outline: { status: 'ok' | 'small' | 'mixed'; pixels: number; message?: string };
  crop: { crop: FieldCrop; name: string; confidence: FieldConfidence; reasons: string[] };
  health: { status: FieldHealthStatus; basis: string };
  stage?: { current: string; timeline: { date: string; stage: string; ndvi: number }[] };
  watch: { status: FieldWatchStatus; message: string; from?: string; to?: string };
  harvest?: { from: string; to: string; note: string };
  rotation: { previousCrop?: string; note: string };
}

export interface FieldReport {
  areaHa: number;
  from: string;
  to: string;
  pixelMeters: number;
  scenesFound: number;
  scenesRead: number;
  scenesUsed: number;
  scenesCloudy: number;
  scenesFailed: number;
  observations: FieldObservation[];
  analysis: FieldAnalysis | null;
  reviewed: boolean;
  note: string;
  disclaimer: string;
}
