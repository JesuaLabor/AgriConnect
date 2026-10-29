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
}

export interface UpdateMarketPricePayload {
  price?: number;
  unit?: string;
  marketLocation?: string;
  recordedAt?: string;
  source?: string;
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
