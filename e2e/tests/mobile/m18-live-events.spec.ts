import { expect, test, signIn } from '../../helpers/fixtures';
import { call, PASSWORD } from '../../helpers/api';
import { readState } from '../../helpers/state';

// Phase 2 of SCALING_PLAN.md on the phone: the Chat tab's unread badge updates from the event stream. With the stream open the badge poll
// waits 8 times its usual 30 s, so a badge that shows up within a few seconds can only have come from an event.
test('a message makes the Chat badge appear without waiting for a poll', async ({ page, context }) => {
  const s = readState();
  const inv = await call('POST', '/tenant/invites', { email: `m18.${Date.now()}@e2e.test`, firstName: 'Live', lastName: 'Buyer', role: 'buyer' }, s.tokens.adminB);
  const buyer = (await call('POST', '/auth/accept-invite', { token: new URL(inv.body.inviteLink).searchParams.get('token'), password: PASSWORD, acceptPrivacy: true })).body.token as string;
  const buyerId = (await call('GET', '/users/me', undefined, buyer)).body.id as string;

  await signIn(context, buyer, { liveEvents: true }); // the real stream (a signed-in test browser otherwise answers it with 403)
  await page.goto('/dashboard');
  await expect(page.getByRole('button', { name: /^Chat/ })).toBeVisible();
  await expect(page.getByRole('button', { name: /^Chat ?, ?\d+ unread$/ })).toHaveCount(0);

  const made = await call('POST', '/chat/conversations', { recipientId: buyerId, initialMessage: 'Welcome to the platform' }, s.tokens.adminB);
  expect(made.status, JSON.stringify(made.body)).toBeLessThan(300);
  await expect(page.getByRole('button', { name: /^Chat ?, ?1 unread$/ })).toBeVisible({ timeout: 8000 });
});
