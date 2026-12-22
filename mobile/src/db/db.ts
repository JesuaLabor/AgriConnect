import Dexie, { type EntityTable } from 'dexie';

export interface OfflineQueueItem {
  id?: number;
  type: 'FINANCIAL_ENTRY' | 'PRODUCE_LISTING';
  payload: any;
  timestamp: string;
}

export interface CachedFinancialEntry {
  id: string;
  type: 'income' | 'expense';
  category: string;
  amount: number;
  title: string;
  notes?: string;
  relatedCrop?: string;
  date: string;
  pendingSync?: boolean;
}

export interface CachedProduceListing {
  id: string;
  farmerId?: string;
  farmerName: string;
  cropName: string;
  category: string;
  quantity: number;
  unit: string;
  pricePerUnit: number;
  location: string;
  description?: string;
  photos?: string[];
  status?: string;
  createdAt: string;
  pendingSync?: boolean;
}

export interface CachedPriceRecord {
  id: string;
  commodity: string;
  category: string;
  region: string;
  price: number;
  unit: string;
  updatedAt: string;
}

/** Keeps only the fields the app shows from a crop listing. Other people's details that an answer once carried (a phone number, say)
 *  must not be kept on the phone. Used when listings are saved and by the v3 clean-up below. */
export function slimListing(r: Record<string, any>): CachedProduceListing {
  return {
    id: r.id, farmerId: r.farmerId, farmerName: r.farmerName, cropName: r.cropName, category: r.category, quantity: r.quantity, unit: r.unit,
    pricePerUnit: r.pricePerUnit, location: r.location, description: r.description, photos: r.photos, status: r.status, createdAt: r.createdAt,
    pendingSync: r.pendingSync,
  };
}

/** A farm outline the farmer could not save for lack of connection: ONE per farm being edited ('new' for a farm not on the server yet).
 *  Private to the person (wiped with their other offline data); never put in apiCache. */
export interface FarmDraft { key: string; name: string; cropsText: string; ring: [number, number][]; savedAt: number; /** the server copy's version when this was saved (an existing farm), to notice a newer one later */ version?: number }

// Initialize Dexie IndexedDB instance
export const db = new Dexie('AgriConnectDB') as Dexie & {
  offlineQueue: EntityTable<OfflineQueueItem, 'id'>;
  financialCache: EntityTable<CachedFinancialEntry, 'id'>;
  produceCache: EntityTable<CachedProduceListing, 'id'>;
  pricesCache: EntityTable<CachedPriceRecord, 'id'>;
  meta: EntityTable<{ key: string; value: string }, 'key'>;
  apiCache: EntityTable<{ key: string; json: string; savedAt: number }, 'key'>;
  farmDrafts: EntityTable<FarmDraft, 'key'>;
};

db.version(1).stores({
  offlineQueue: '++id, type, timestamp',
  financialCache: 'id, type, date, pendingSync',
  produceCache: 'id, category, cropName, pendingSync',
  pricesCache: 'id, commodity, region',
});

// v2: a small key-value table; it remembers whose data the offline tables hold, so one person's offline data is never shown or
// sent as another's on a shared phone.
db.version(2).stores({ meta: 'key' });

// v3: crop listings saved by older versions may hold fields that are no longer kept (a seller's phone number, for example): rewrite
// every saved listing with only the fields the app uses.
db.version(3).stores({}).upgrade((tx) => tx.table('produceCache').toCollection().modify((row, ref) => { ref.value = slimListing(row); }));

// v4: saved copies of the last answers for supplies, orders and conversations (see apiCache.ts), so they stay readable offline.
db.version(4).stores({ apiCache: 'key' });

// v5: a farm drawn offline waits here (see FarmDraft); it is only ever sent to the server as a draft farm, by the farmer's press.
db.version(5).stores({ farmDrafts: 'key' });
