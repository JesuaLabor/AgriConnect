import React, { createContext, useContext, useState, useEffect, useCallback, useRef } from 'react';
import { db, type OfflineQueueItem } from '../db/db';
import { api } from '../api';
import { isRefusal, refusalText } from '../utils/offlineQueue';
import { SIGNED_IN_EVENT, useAuth } from './AuthContext';

interface OfflineContextType {
  isOnline: boolean;
  pendingCount: number;
  syncing: boolean;
  toastMessage: string | null;
  triggerSync: () => Promise<void>;
  enqueueOfflineItem: (type: OfflineQueueItem['type'], payload: any) => Promise<void>;
}

const OfflineContext = createContext<OfflineContextType | undefined>(undefined);

export const OfflineProvider: React.FC<{ children: React.ReactNode }> = ({ children }) => {
  const [isOnline, setIsOnline] = useState<boolean>(navigator.onLine);
  const [pendingCount, setPendingCount] = useState<number>(0);
  const [syncing, setSyncing] = useState<boolean>(false);
  const [toastMessage, setToastMessage] = useState<string | null>(null);
  const { token } = useAuth();
  const tokenRef = useRef(token); // nothing is sent before the session is restored (it would be answered 401)
  tokenRef.current = token;
  const adoptedRef = useRef(false); // ...and not before the phone has decided whose queue it is (SIGNED_IN_EVENT comes after adoptUser)
  if (!token) adoptedRef.current = false;
  const syncingRef = useRef(false); // one send at a time, whatever triggers it (coming online, opening the app, signing in)

  // Update pending queue count
  const refreshPendingCount = useCallback(async () => {
    try {
      const count = await db.offlineQueue.count();
      setPendingCount(count);
    } catch (e) {
      console.error('Failed to count offline queue:', e);
    }
  }, []);

  // Show temporary toast notification
  const showToast = (msg: string, ms = 3500) => {
    setToastMessage(msg);
    setTimeout(() => setToastMessage(null), ms);
  };

  // Perform background synchronization of queued items
  const triggerSync = useCallback(async () => {
    if (!navigator.onLine || !tokenRef.current || !adoptedRef.current || syncingRef.current) return;
    syncingRef.current = true;
    try {
      const queue = await db.offlineQueue.orderBy('id').toArray();
      if (queue.length === 0) return;

      setSyncing(true);
      let syncedCount = 0;
      const refused: string[] = [];
      const notes: string[] = [];

      for (const item of queue) {
        try {
          // tempId is local bookkeeping (it names the placeholder row in the cache): it is never part of the request. Queued items
          // from before this rule still carry it, which is why it is dropped here, at send time.
          const { tempId: _local, ...body } = item.payload ?? {};
          if (item.type === 'FINANCIAL_ENTRY') {
            await api.createFinancialEntry(body as Parameters<typeof api.createFinancialEntry>[0]);
            // Remove pending item from cache and queue
            if (item.payload.tempId) {
              await db.financialCache.delete(item.payload.tempId);
            }
          } else if (item.type === 'PRODUCE_LISTING') {
            const listing = body as Parameters<typeof api.createProduceListing>[0];
            // A photo kept on the phone (a data: address) is uploaded first and replaced by the server's address. No answer or 5xx: the
            // error leaves the item queued; the photo being refused (4xx) must not lose the listing, so it is sent without it.
            let photoNote = '';
            const photos = await Promise.all((listing.photos ?? []).map(async (ph: string) => {
              if (!/^data:image\//i.test(ph)) return ph;
              try { const blob = await (await fetch(ph)).blob(); return (await api.uploadImage(blob, `photo.${blob.type.split('/')[1]?.replace('jpeg', 'jpg') || 'jpg'}`)).url; } // the server checks the name against the bytes
              catch (e) { if (isRefusal(e)) { photoNote = refusalText(e); return ''; } throw e; }
            }));
            // Keep the uploaded addresses on the queued item, so a retry after a later failure does not upload again.
            if (item.id && photos.some((ph, i) => ph !== (listing.photos ?? [])[i])) await db.offlineQueue.update(item.id, { payload: { ...item.payload, photos: photos.filter(Boolean) } });
            if (photoNote) notes.push(`Listing for ${listing.cropName} was published without its photo: ${photoNote}`);
            await api.createProduceListing({ ...listing, photos: photos.filter(Boolean) });
            if (item.payload.tempId) {
              await db.produceCache.delete(item.payload.tempId);
            }
          }

          if (item.id) {
            await db.offlineQueue.delete(item.id);
            syncedCount++;
          }
        } catch (err) {
          console.error(`Sync error for queue item ${item.id}:`, err);
          if (isRefusal(err) && item.id) {
            // The server said no and will say no again: drop it (and its placeholder row) so it cannot block the rest, and tell the person.
            const temp = item.payload?.tempId;
            if (temp) await (item.type === 'FINANCIAL_ENTRY' ? db.financialCache : db.produceCache).delete(temp);
            await db.offlineQueue.delete(item.id);
            refused.push(refusalText(err));
          }
          // anything else (no answer, 5xx, rate limit) stays queued and is tried again later; the rest of the queue is still tried
          continue;
        }
      }

      await refreshPendingCount();
      const parts = [
        syncedCount > 0 ? `Synced ${syncedCount} offline item${syncedCount > 1 ? 's' : ''} to AgriConnect Cloud.` : '',
        refused.length > 0 ? `${refused.length} saved item${refused.length > 1 ? 's were' : ' was'} refused and removed: ${refused[0]}` : '',
        ...notes,
      ].filter(Boolean);
      if (parts.length) showToast(parts.join(' '), refused.length || notes.length ? 9000 : 3500);
    } catch (e) {
      console.error('Error during triggerSync:', e);
    } finally {
      syncingRef.current = false;
      setSyncing(false);
    }
  }, [refreshPendingCount]);

  // A person signing in sends the offline work they left queued when their session ended.
  useEffect(() => {
    const onSignedIn = () => { adoptedRef.current = true; void refreshPendingCount().then(triggerSync); };
    window.addEventListener(SIGNED_IN_EVENT, onSignedIn);
    return () => window.removeEventListener(SIGNED_IN_EVENT, onSignedIn);
  }, [triggerSync, refreshPendingCount]);

  // Listen to network status changes
  useEffect(() => {
    const handleOnline = () => {
      setIsOnline(true);
      triggerSync();
    };

    const handleOffline = () => {
      setIsOnline(false);
    };

    window.addEventListener('online', handleOnline);
    window.addEventListener('offline', handleOffline);

    // Initial count
    refreshPendingCount();

    // Auto-sync if online and items exist on mount
    if (navigator.onLine) {
      triggerSync();
    }

    return () => {
      window.removeEventListener('online', handleOnline);
      window.removeEventListener('offline', handleOffline);
    };
  }, [triggerSync, refreshPendingCount]);

  // Enqueue item for offline sync
  const enqueueOfflineItem = async (type: OfflineQueueItem['type'], payload: any) => {
    await db.offlineQueue.add({
      type,
      payload,
      timestamp: new Date().toISOString(),
    });
    await refreshPendingCount();
    if (navigator.onLine) {
      triggerSync();
    }
  };

  return (
    <OfflineContext.Provider
      value={{
        isOnline,
        pendingCount,
        syncing,
        toastMessage,
        triggerSync,
        enqueueOfflineItem,
      }}
    >
      {children}
    </OfflineContext.Provider>
  );
};

export const useOffline = () => {
  const ctx = useContext(OfflineContext);
  if (!ctx) throw new Error('useOffline must be used within an OfflineProvider');
  return ctx;
};
