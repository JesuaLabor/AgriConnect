import { expect, test } from '../helpers/fixtures';
import { call, PASSWORD } from '../helpers/api';
import { newDevice, open, startPushService, waitFor } from '../helpers/push';
import { readState } from '../helpers/state';

// Notifications on a device (Web Push) through the real API, with a push service on this machine: a chat message wakes the device with
// one generic line, nothing else does, and turning it off stops it.
test.describe.configure({ mode: 'serial' });

async function member(token: string, role: string, name: string) {
  const inv = await call('POST', '/tenant/invites', { email: `push.${name}.${Date.now()}@e2e.test`, firstName: name, lastName: 'Push', role }, token);
  const acc = await call('POST', '/auth/accept-invite', { token: new URL(inv.body.inviteLink).searchParams.get('token'), password: PASSWORD, acceptPrivacy: true });
  const token2 = acc.body.token as string;
  return { token: token2, id: (await call('GET', '/users/me', undefined, token2)).body.id as string };
}

test('a chat message wakes a subscribed device with one generic, encrypted line; turning it off stops it', async () => {
  const s = readState();
  const service = await startPushService();
  try {
    const cfg = (await call('GET', '/push/config', undefined, s.tokens.farmerA)).body;
    expect(cfg.enabled).toBe(true);
    expect(cfg.publicKey).toMatch(/^[A-Za-z0-9_-]{87}$/);

    const farmer = await member(s.tokens.adminA, 'farmer', 'Fara');
    const buyer = await member(s.tokens.adminB, 'buyer', 'Bea');
    const device = newDevice();
    const endpoint = `${service.url}/push/${Date.now()}`;

    // broken keys and a missing address are refused (the address allow-list is lifted in this stack so the push service can be on this machine;
    // its checks are covered by the Go test TestSubscribingValidatesTheDeviceAddressAndKeys)
    for (const bad of [
      { endpoint: '', keys: device.keys },
      { endpoint, keys: { p256dh: 'AAAA', auth: device.keys.auth } },
      { endpoint, keys: { p256dh: device.keys.p256dh, auth: 'AAAA' } },
    ]) expect((await call('POST', '/push/subscriptions', bad, farmer.token)).status).toBe(400);
    expect((await call('POST', '/push/subscriptions', { endpoint, keys: device.keys })).status).toBe(401);
    expect((await call('POST', '/push/subscriptions', { endpoint, keys: device.keys }, farmer.token)).status).toBe(204);

    const conv = (await call('POST', '/chat/conversations', { recipientId: farmer.id }, buyer.token)).body.id as string;
    expect((await call('POST', `/chat/conversations/${conv}/messages`, { content: 'My secret price is 42 pesos, Zephyrina' }, buyer.token)).status).toBeLessThan(300);
    await waitFor(service.received, 1);

    const got = service.received[0];
    expect(got.path).toBe(new URL(endpoint).pathname);
    expect(got.headers['content-encoding']).toBe('aes128gcm');
    expect(got.headers['authorization']).toMatch(/^vapid t=.+, k=/);
    expect(got.headers['authorization']).toContain(`k=${cfg.publicKey}`);
    expect(got.body.toString('latin1')).not.toContain('new message'); // encrypted on the wire
    const message = JSON.parse(open(device, got.body));
    expect(message).toMatchObject({ title: 'AgriConnect', body: 'You have a new message.', url: '/messages' });
    expect(JSON.stringify(message)).not.toMatch(/secret|42|Zephyrina|Bea/);

    // a person turns it off: the next message does not wake the device
    expect((await call('DELETE', '/push/subscriptions', { endpoint }, farmer.token)).status).toBe(204);
    await new Promise((r) => setTimeout(r, 3300)); // past the burst window
    await call('POST', `/chat/conversations/${conv}/messages`, { content: 'second message' }, buyer.token);
    await new Promise((r) => setTimeout(r, 2500));
    expect(service.received).toHaveLength(1);

    // nobody else can remove a device: another person's DELETE leaves it
    expect((await call('POST', '/push/subscriptions', { endpoint, keys: device.keys }, farmer.token)).status).toBe(204);
    expect((await call('DELETE', '/push/subscriptions', { endpoint }, buyer.token)).status).toBe(204);
    await new Promise((r) => setTimeout(r, 3300));
    await call('POST', `/chat/conversations/${conv}/messages`, { content: 'third message' }, buyer.token);
    await waitFor(service.received, 2);
  } finally {
    await service.close();
  }
});
