export type CropCategory =
  | 'grains_cereals' | 'vegetables' | 'fruits' | 'root_crops' | 'livestock_poultry' | 'fish' | 'spices' | 'other';

/** Same list and order as the server's fixed category list. */
export const CROP_CATEGORIES: { value: CropCategory; label: string }[] = [
  { value: 'grains_cereals', label: 'Grains & Cereals' },
  { value: 'vegetables', label: 'Vegetables' },
  { value: 'fruits', label: 'Fruits' },
  { value: 'root_crops', label: 'Root Crops' },
  { value: 'livestock_poultry', label: 'Livestock & Poultry' },
  { value: 'fish', label: 'Fish' },
  { value: 'spices', label: 'Spices' },
  { value: 'other', label: 'Other' },
];

export const categoryLabel = (c: string): string => CROP_CATEGORIES.find((x) => x.value === c)?.label ?? c;

/** Units the server accepts for a crop. */
export const CROP_UNITS = ['kg', 'sack', 'bag', 'ton', 'piece', 'bundle', 'dozen', 'liter', 'crate'] as const;

export interface Crop {
  id: string;
  name: string;
  localNames: string[];
  category: CropCategory;
  defaultUnit: string;
  units: string[];
  emoji?: string;
  active: boolean;
  createdAt: string;
  updatedAt: string;
  retiredAt?: string;
}

/** A crop with the number of price records that use it (Platform Admin view). */
export interface CropListItem extends Crop {
  priceCount: number;
}

export interface CropInput {
  name?: string;
  localNames?: string[];
  category?: CropCategory;
  defaultUnit?: string;
  units?: string[];
  emoji?: string; // empty string clears it
}

export type CropRequestStatus = 'pending' | 'approved' | 'rejected';

export interface CropRequest {
  id: string;
  tenantId: string;
  tenantName: string;
  requestedBy: string;
  requestedByName: string;
  name: string;
  suggestedCategory: CropCategory;
  suggestedUnit?: string;
  notes?: string;
  status: CropRequestStatus;
  decidedAt?: string;
  decisionNote?: string;
  cropId?: string;
  createdAt: string;
}

export interface CreateCropRequestPayload {
  name: string;
  category: CropCategory;
  unit?: string;
  notes?: string;
}

export interface UnmatchedPriceName {
  name: string;
  count: number;
}
