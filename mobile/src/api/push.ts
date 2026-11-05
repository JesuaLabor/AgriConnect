import { Capacitor } from '@capacitor/core';
import { apiClient } from './index';

/** Notifications on the phone (Web Push). Only in the installed app or browser, not the Android shell (a WebView has no push service). */
export const pushSupported = (): boolean =>
  !Capacitor.isNativePlatform() && typeof navigator !== 'undefined' && 'serviceWorker' in navigator && 'PushManager' in window && 'Notification' in window;

export const pushApi = {
  config: async (): Promise<{ enabled: boolean; publicKey?: string }> => (await apiClient.get('/api/push/config')).data,
  subscribe: async (sub: PushSubscriptionJSON): Promise<void> => { await apiClient.post('/api/push/subscriptions', sub); },
  unsubscribe: async (endpoint: string): Promise<void> => { await apiClient.delete('/api/push/subscriptions', { data: { endpoint } }); },
};

function keyBytes(b64url: string): Uint8Array<ArrayBuffer> {
  const pad = '='.repeat((4 - (b64url.length % 4)) % 4);
  const raw = atob((b64url + pad).replace(/-/g, '+').replace(/_/g, '/'));
  const out = new Uint8Array(new ArrayBuffer(raw.length));
  for (let i = 0; i < raw.length; i++) out[i] = raw.charCodeAt(i);
  return out;
}

/** This device's browser subscription, if notifications are on. */
export async function currentSubscription(): Promise<PushSubscription | null> {
  if (!pushSupported()) return null;
  // getRegistration answers at once (ready would wait for a worker that may never come), and no worker means no subscription.
  const reg = await navigator.serviceWorker.getRegistration();
  return reg ? reg.pushManager.getSubscription() : null;
}

export type EnableResult = 'on' | 'denied' | 'unavailable';

/** Asks permission, subscribes this device and tells the server. Nothing is kept on the server unless every step worked. */
export async function enablePush(): Promise<EnableResult> {
  if (!pushSupported()) return 'unavailable';
  const cfg = await pushApi.config();
  if (!cfg.enabled || !cfg.publicKey) return 'unavailable';
  if ((await Notification.requestPermission()) !== 'granted') return 'denied';
  const reg = await navigator.serviceWorker.ready;
  const sub = (await reg.pushManager.getSubscription()) ?? (await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: keyBytes(cfg.publicKey) }));
  try {
    await pushApi.subscribe(sub.toJSON());
  } catch (e) {
    await sub.unsubscribe().catch(() => undefined); // the server did not take it: do not leave a half-on device
    throw e;
  }
  return 'on';
}

/** Turns notifications off for this device: the server forgets it, then the browser does. */
export async function disablePush(): Promise<void> {
  const sub = await currentSubscription();
  if (!sub) return;
  await pushApi.unsubscribe(sub.endpoint).catch(() => undefined);
  await sub.unsubscribe().catch(() => undefined);
}

/** Called at sign-out: never throws and never waits long, so signing out is never held up by it. */
export async function forgetThisDevice(): Promise<void> {
  if (!pushSupported()) return;
  await Promise.race([disablePush().catch(() => undefined), new Promise<void>((r) => setTimeout(r, 3000))]);
}
