import { db, type FarmDraft } from '../db/db';

// One saved copy per farm being edited ('new' for a farm not on the server yet). Storage may be blocked: then there is simply no draft.
export const draftKey = (id?: string): string => id || 'new';
export const getDraft = (key: string): Promise<FarmDraft | undefined> => db.farmDrafts.get(key).catch(() => undefined);
export const listDrafts = (): Promise<FarmDraft[]> => db.farmDrafts.toArray().catch(() => []);
export const putDraft = (d: Omit<FarmDraft, 'savedAt'>): Promise<boolean> => db.farmDrafts.put({ ...d, savedAt: Date.now() }).then(() => true, () => false);
export const dropDraft = (key: string): Promise<void> => db.farmDrafts.delete(key).catch(() => undefined);
