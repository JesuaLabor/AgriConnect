import { expect, test, signInAs } from '../helpers/fixtures';
import { call } from '../helpers/api';
import { readState } from '../helpers/state';

// Messages: an open chat fills the phone screen down to the bottom bar (no empty strip), quick replies fill the box instead of sending,
// a quick run of messages from one person shows one timestamp, and nothing scrolls sideways.
test.describe.configure({ mode: 'serial' });
let farmerId = '';
let conv = '';
const run = Date.now().toString(36);

test('seed: a supplier writes three messages in a row, the farmer one', async () => {
  const s = readState();
  farmerId = (await call('GET', '/users/me', undefined, s.tokens.farmerA)).body.id;
  conv = (await call('POST', '/chat/conversations', { recipientId: farmerId }, s.tokens.supplierA)).body.id;
  for (const t of ['one', 'two', 'three']) await call('POST', `/chat/conversations/${conv}/messages`, { content: `${t} ${run}` }, s.tokens.supplierA);
  await call('POST', `/chat/conversations/${conv}/messages`, { content: `reply ${run}` }, s.tokens.farmerA);
});

test('on a phone the chat reaches the bottom bar, and nothing scrolls sideways at any width', async ({ browser }) => {
  for (const width of [360, 390, 768, 1280]) {
    const ctx = await browser.newContext({ viewport: { width, height: 800 }, isMobile: width < 700, hasTouch: width < 700 });
    await signInAs(ctx, 'farmerA');
    const page = await ctx.newPage();
    await page.goto('/messages');
    if (width <= 768) await page.locator('.msg-col-sidebar').getByText(`reply ${run}`).first().click(); // a phone opens on the list
    await expect(page.locator('.msg-bubble', { hasText: `reply ${run}` })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), `${width}px wide`).toBe(true);
    if (width < 700) {
      const area = (await page.locator('.msg-input-area').boundingBox())!;
      const nav = (await page.locator('.mobile-bottom-nav').boundingBox())!;
      expect(Math.abs(area.y + area.height - nav.y), 'no empty strip between the composer and the bottom bar').toBeLessThanOrEqual(2);
    }
    await ctx.close();
  }
});

test('a quick reply fills the box and sends nothing; a run of messages has one timestamp; the details toggle works from the keyboard', async ({ browser }) => {
  const ctx = await browser.newContext({ viewport: { width: 1280, height: 800 } });
  await signInAs(ctx, 'farmerA');
  const page = await ctx.newPage();
  await page.goto('/messages');
  await expect(page.locator('.msg-bubble', { hasText: `three ${run}` })).toBeVisible();

  const bubbles = page.locator('.msg-bubble');
  const before = await bubbles.count();
  await page.getByRole('button', { name: 'Quick replies' }).click();
  const first = page.getByRole('menuitem').first();
  const text = (await first.innerText()).trim();
  await first.click();
  await expect(page.getByLabel('Message', { exact: true })).toHaveValue(text);
  expect(await bubbles.count(), 'choosing a quick reply must not send it').toBe(before);

  const wrap = (t: string) => page.locator('.msg-item-wrap').filter({ hasText: `${t} ${run}` });
  expect(await wrap('one').innerText(), 'no timestamp inside a run').not.toMatch(/\d{1,2}:\d{2}/);
  expect(await wrap('two').innerText()).not.toMatch(/\d{1,2}:\d{2}/);
  expect(await wrap('three').innerText(), 'the last of the run shows the time').toMatch(/\d{1,2}:\d{2}/);

  const details = page.getByRole('button', { name: 'Details' });
  const was = await details.getAttribute('aria-pressed');
  await details.focus();
  await page.keyboard.press('Enter');
  expect(await details.getAttribute('aria-pressed')).not.toBe(was);
  await ctx.close();
});

test('on a phone the Back arrow returns to the list and stays there, and Details opens a panel that Close and Escape dismiss', async ({ browser }) => {
  const ctx = await browser.newContext({ viewport: { width: 390, height: 800 }, isMobile: true, hasTouch: true });
  await signInAs(ctx, 'farmerA');
  const page = await ctx.newPage();
  await page.goto('/messages');
  await expect(page.locator('.msg-input-area'), 'a phone opens on the list').toHaveCount(0);
  await page.locator('.msg-col-sidebar').getByText(`reply ${run}`).first().click();
  await expect(page.locator('.msg-bubble', { hasText: `reply ${run}` })).toBeVisible();

  // Details: a real, visible panel above the chat and clear of the bottom bar
  const panel = page.getByRole('dialog', { name: 'Chat details' });
  await page.getByRole('button', { name: 'Details' }).click();
  await expect(panel).toBeVisible();
  await expect(panel.getByText('Participant & Deal Info')).toBeVisible();
  const box = (await panel.boundingBox())!;
  const nav = (await page.locator('.mobile-bottom-nav').boundingBox())!;
  expect(Math.abs(box.y + box.height - nav.y), 'the panel ends at the bottom bar').toBeLessThanOrEqual(2);
  await page.getByRole('button', { name: 'Close inspector' }).click();
  await expect(panel).toBeHidden();
  await page.getByRole('button', { name: 'Details' }).click();
  await expect(panel).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(panel).toBeHidden();

  // Back: the list shows and the chat does not come back by itself
  await page.getByRole('button', { name: 'Back to conversations' }).click();
  await expect(page.locator('.msg-input-area')).toHaveCount(0);
  await page.waitForTimeout(1500);
  await expect(page.locator('.msg-input-area'), 'Back must not re-open a chat').toHaveCount(0);
  await expect(page.locator('.msg-col-sidebar')).toBeVisible();
  await ctx.close();
});
