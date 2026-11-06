export type WatchDirection = 'any' | 'up' | 'down';

/** The percentages a person can choose, same as the server's presets. */
export const WATCH_THRESHOLDS = [5, 10, 20, 30] as const;
export const MAX_WATCHES = 20;

export interface PriceWatch {
  id: string;
  cropId: string;
  cropName: string;
  cropEmoji?: string;
  unit: string;
  region: string;
  thresholdPct: number;
  direction: WatchDirection;
  baselinePrice?: number;
  lastAlertAt?: string;
  /** The regional price right now, when there is data. */
  currentPrice?: number;
  createdAt: string;
}

export interface CreatePriceWatchPayload {
  cropId: string;
  unit?: string;
  region?: string;
  thresholdPct?: number;
  direction?: WatchDirection;
}
