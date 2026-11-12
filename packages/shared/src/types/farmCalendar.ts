export type ActivityKind = 'planting' | 'irrigation' | 'fertilizing' | 'pest_control' | 'harvest' | 'other';

export interface FarmActivity {
  id: string;
  farmerId: string;
  kind: ActivityKind;
  title: string;
  date: string; // a calendar day, midnight UTC
  crop?: string;
  notes?: string;
  done: boolean;
  doneAt?: string;
  createdAt: string;
  updatedAt: string;
}

export interface FarmActivityPayload {
  kind: ActivityKind;
  title: string;
  date: string; // YYYY-MM-DD
  crop?: string;
  notes?: string;
}
