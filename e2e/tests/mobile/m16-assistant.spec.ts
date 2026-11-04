import AxeBuilder from '@axe-core/playwright';
import { expect, test, signIn } from '../../helpers/fixtures';
import { call, FAKE_KEY, PASSWORD } from '../../helpers/api';
import { readState } from '../../helpers/state';

// AgriBot on the phone, for the roles a municipality switched on. It runs against the fake provider (e2e/fake-ai.mjs) in
// municipality B and puts every setting it changed back, so the web assistant specs see the state they expect.
const FAKE = `http://127.0.0.1:${process.env.E2E_AI_PORT ?? 8099}`;

test('a buyer uses AgriBot on the phone: notice, a streamed answer, history, withdrawing consent; a supplier does not see it', async ({ page, context }) => {
  const s = readState();
  const plans = (await call('GET', '/platform/plans', undefined, s.tokens.super)).body as { code: string; disabledFeatures?: string[] }[];
  const cityHadAi = !(plans.find((p) => p.code === 'city')?.disabledFeatures ?? []).includes('ai_assistant');
  const before = (await call('GET', '/tenant/ai/settings', undefined, s.tokens.adminB)).body;
  try {
    if (!cityHadAi) expect((await call('PUT', '/platform/plans/city', { aiAssistant: true }, s.tokens.super)).status).toBe(200);
    expect((await call('PUT', '/tenant/ai/settings', { preset: 'custom', baseUrl: `${FAKE}/v1`, model: 'fake-model', apiKey: FAKE_KEY }, s.tokens.adminB)).status).toBe(200);
    expect((await call('POST', '/tenant/ai/test', undefined, s.tokens.adminB)).body).toMatchObject({ ok: true });
    expect((await call('PUT', '/tenant/ai/settings', { enabled: true }, s.tokens.adminB)).status).toBe(200);
    expect((await call('PUT', '/tenant/ai/settings', { memberRoles: ['buyer'], memberDailyTokenCap: 5000 }, s.tokens.adminB)).status).toBe(200);

    const invite = async (role: string, name: string) => {
      const inv = await call('POST', '/tenant/invites', { email: `m16.${name}.${Date.now()}@e2e.test`, firstName: name, lastName: 'Phone', role }, s.tokens.adminB);
      return (await call('POST', '/auth/accept-invite', { token: new URL(inv.body.inviteLink).searchParams.get('token'), password: PASSWORD, acceptPrivacy: true })).body.token as string;
    };
    const buyer = await invite('buyer', 'Bea');
    const supplier = await invite('supplier', 'Sup');

    await signIn(context, buyer);
    await page.goto('/dashboard');
    await page.getByRole('button', { name: /AgriBot/ }).click();
    await expect(page.getByText('Before you start')).toBeVisible();
    const bad = (await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa']).analyze()).violations
      .filter((v) => v.impact === 'serious' || v.impact === 'critical').map((v) => `${v.id}: ${v.nodes[0]?.html.slice(0, 120)}`);
    expect(bad).toEqual([]);
    await page.getByRole('button', { name: 'I understand, continue' }).click();

    await page.getByLabel('Ask AgriBot').fill('what programs are open now?');
    await page.getByRole('button', { name: 'Send' }).click();
    const log = page.getByRole('log', { name: 'Conversation with AgriBot' });
    await expect(log.getByText('Looked up open programs')).toBeVisible();
    await expect(log.getByText(/openPrograms/)).toBeVisible();

    // a hostile answer is shown as text: no script runs, no picture loads
    await page.getByLabel('Ask AgriBot').fill('hostile html please');
    await page.getByRole('button', { name: 'Send' }).click();
    await expect(log.getByText('bold words')).toBeVisible();
    expect(await page.evaluate(() => (window as unknown as { __pwned?: number }).__pwned)).toBeUndefined();
    await expect(log.locator('img')).toHaveCount(0);

    await page.getByRole('button', { name: 'History' }).click();
    await expect(page.getByRole('dialog', { name: 'Earlier conversations' }).getByRole('button', { name: /^Delete / })).toBeVisible();
    await page.keyboard.press('Escape');

    await page.getByRole('button', { name: 'Delete my conversations and withdraw my consent' }).click();
    await page.getByRole('button', { name: 'Delete and withdraw' }).click();
    await expect(page.getByText('Before you start')).toBeVisible();
    expect((await call('GET', '/ai/conversations', undefined, buyer)).body ?? []).toHaveLength(0);

    // a role the municipality did not switch on gets nothing
    await signIn(context, supplier);
    await page.goto('/dashboard');
    await expect(page.getByRole('button', { name: /AgriBot/ })).toHaveCount(0);
    await page.goto('/assistant');
    await expect(page.getByText('AgriBot is not available')).toBeVisible();
  } finally {
    await call('PUT', '/tenant/ai/settings', { memberRoles: before.memberRoles ?? [] }, s.tokens.adminB);
    if (!before.connected) await call('DELETE', '/tenant/ai/settings', undefined, s.tokens.adminB);
    else if (before.enabled === false) await call('PUT', '/tenant/ai/settings', { enabled: false }, s.tokens.adminB);
    if (!cityHadAi) await call('PUT', '/platform/plans/city', { aiAssistant: false }, s.tokens.super);
  }
});
