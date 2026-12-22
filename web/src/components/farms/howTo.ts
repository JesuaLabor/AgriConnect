const KEY = 'agriconnect_farm_howto_seen';

type Store = Pick<Storage, 'getItem' | 'setItem'>;
const local = (): Store | null => {
  try {
    return window.localStorage;
  } catch {
    return null;
  }
};

/** Has this device already shown the walkthrough? A blocked store counts as seen only for the session, so we never nag twice in a row. */
export function howToSeen(store: Store | null = local()): boolean {
  try {
    return store?.getItem(KEY) === '1';
  } catch {
    return false;
  }
}

export function markHowToSeen(store: Store | null = local()): void {
  try {
    store?.setItem(KEY, '1');
  } catch {
    /* private mode: it will show again next visit, which is harmless */
  }
}
