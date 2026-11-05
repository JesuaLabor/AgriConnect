import { expect, test, signIn } from '../../helpers/fixtures';
import { call, PASSWORD } from '../../helpers/api';
import { newDevice, startPushService, waitFor } from '../../helpers/push';
import { readState } from '../../helpers/state';

// The notifications switch on the phone, end to end: turning it on subscribes this device (a browser's push API is replaced by a small
// stand-in, because a real push service is not reachable from a test), and a chat message then reaches the push service on this machine.
test('the phone turns notifications on and off, and signing out stops them', async ({ page, context }) => {
  const s = readState();
  const service = await startPushService();
  try {
    const inv = await (async (role: string, name: string, admin: string) => {
      const i = await call('POST', '/tenant/invites', { email: `m17.${name}.${Date.now()}@e2e.test`, firstName: name, lastName: 'Phone', role }, admin);
      const t = (await call('POST', '/auth/accept-invite', { token: new URL(i.body.inviteLink).searchParams.get('token'), password: PASSWORD, acceptPrivacy: true })).body.token as string;
      return { token: t, id: (await call('GET', '/users/me', undefined, t)).body.id as string };
    });
    const me = await inv('buyer', 'Mia', s.tokens.adminB);
    const other = await inv('farmer', 'Ola', s.tokens.adminA);
    const device = newDevice();
    const endpoint = `${service.url}/ui-device`;

    await page.addInitScript(({ keys, endpoint }) => {
      let current: unknown = null;
      const sub = { endpoint, toJSON: () => ({ endpoint, keys }), unsubscribe: async () => { current = null; return true; } };
      const reg = { pushManager: { getSubscription: async () => current, subscribe: async () => { current = sub; return sub; } } };
      Object.defineProperty(window, 'PushManager', { value: function PushManager() {}, configurable: true });
      const N = function Notification() {} as unknown as { permission: string; requestPermission: () => Promise<string> };
      N.permission = 'default';
      N.requestPermission = async () => { N.permission = 'granted'; return 'granted'; };
      Object.defineProperty(window, 'Notification', { value: N, configurable: true });
      Object.defineProperty(navigator, 'serviceWorker', { value: { ready: Promise.resolve(reg), register: async () => reg, getRegistration: async () => reg, addEventListener: () => {}, controller: null }, configurable: true });
    }, { keys: device.keys, endpoint });

    await signIn(context, me.token);
    await page.goto('/profile');
    const toggle = page.getByRole('switch', { name: /Turn notifications on/ });
    await expect(page.getByRole('heading', { name: 'Notifications on this phone' })).toBeVisible();
    await expect(toggle).toHaveAttribute('aria-checked', 'false');
    await toggle.click();
    await expect(page.getByText('Notifications are on for this phone.')).toBeVisible();
    await expect(page.getByRole('switch', { name: /Turn notifications off/ })).toHaveAttribute('aria-checked', 'true');

    const conv = (await call('POST', '/chat/conversations', { recipientId: me.id }, other.token)).body.id as string;
    await call('POST', `/chat/conversations/${conv}/messages`, { content: 'hello Mia' }, other.token);
    await waitFor(service.received, 1);
    expect(service.received[0].path).toBe('/ui-device');

    // off: the device is forgotten on the server
    await page.getByRole('switch', { name: /Turn notifications off/ }).click();
    await expect(page.getByText('Notifications are off on this phone.')).toBeVisible();
    await new Promise((r) => setTimeout(r, 3300));
    await call('POST', `/chat/conversations/${conv}/messages`, { content: 'again' }, other.token);
    await new Promise((r) => setTimeout(r, 2000));
    expect(service.received).toHaveLength(1);

    // on again, then signing out must stop notifications for the next person on this phone
    await page.getByRole('switch', { name: /Turn notifications on/ }).click();
    await expect(page.getByText('Notifications are on for this phone.')).toBeVisible();
    await page.getByRole('button', { name: 'Home', exact: true }).click(); // inside the app, so the device's subscription survives, as in a real browser
    await page.getByRole('button', { name: 'Sign out of AgriConnect' }).click();
    await expect(page).toHaveURL(/\/login/);
    await new Promise((r) => setTimeout(r, 3300));
    await call('POST', `/chat/conversations/${conv}/messages`, { content: 'after sign-out' }, other.token);
    await new Promise((r) => setTimeout(r, 2500));
    expect(service.received).toHaveLength(1);
  } finally {
    await service.close();
  }
});
