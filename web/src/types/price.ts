export interface MarketPrice {
  id: string;
  /** Catalog crop; older records have none until the Platform Admin links them. */
  cropId?: string;
  tenantId?: string;
  cropName: string;
  category: string;
  unit: string;
  price: number;
  region: string;
  marketLocation: string;
  recordedAt: string;
  source: string;
  recordedBy?: string;
  /** True once the record was changed after it was recorded (every change is in the audit trail). */
  edited?: boolean;
  lastEditedAt?: string;
  /** What the record was when first published, kept after the first edit (absent on records edited before this existed). */
  originalPrice?: number;
  originalUnit?: string;
  editCount?: number;
  /** The recorder confirmed this price after a warning that it was far from the usual price. */
  outlierConfirmed?: boolean;
  createdAt: string;
  updatedAt: string;
}

/** The server takes crop name, category and region from the catalog and the recorder's municipality. */
export interface CreateMarketPricePayload {
  cropId: string;
  unit: string;
  price: number;
  marketLocation: string;
  recordedAt: string;
  source: string;
  confirmOutlier?: boolean;
}

export interface UpdateMarketPricePayload {
  price?: number;
  unit?: string;
  marketLocation?: string;
  recordedAt?: string;
  source?: string;
  confirmOutlier?: boolean;
}

/** The usual price of a crop in a region (median of the last windowDays days) and the band that counts as normal. */
export interface PriceReference {
  median: number;
  count: number;
  low: number;
  high: number;
  enough: boolean;
  windowDays: number;
}

export interface BulkPriceItem {
  cropId: string;
  unit: string;
  price: number;
  confirmOutlier?: boolean;
  confirmDuplicate?: boolean;
}

export interface BulkPricePayload {
  recordedAt: string;
  marketLocation: string;
  source: string;
  items: BulkPriceItem[];
}

export interface BulkPriceResult {
  index: number;
  status: 'saved' | 'error' | 'confirm';
  id?: string;
  error?: string;
  reasons?: ('outlier' | 'duplicate')[];
  median?: number;
  count?: number;
}

export interface LatestPriceResponse {
  cropName: string;
  region: string;
  price: number;
  unit: string;
  marketLocation: string;
  recordedAt: string;
  source: string;
}
