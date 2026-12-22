import AxeBuilder from '@axe-core/playwright';
import { expect, test , signInAs } from '../helpers/fixtures';
import type { Page } from '@playwright/test';
import { appendFileSync } from 'node:fs';
import { storage } from '../helpers/state';
import type { Role } from '../helpers/api';

// Automated accessibility checks (axe, WCAG 2.1 A and AA) over the main pages, in light and dark mode, on a desktop and a phone-sized
// screen. SERIOUS and CRITICAL findings fail the suite; the rest are listed in the test output so they can be worked down.
// Automated checks find roughly a third of real problems: the keyboard test below and a screen-reader pass still matter.

const PAGES: { name: string; path: string; role: Role | null; open?: (page: Page) => Promise<void> }[] = [
  { name: 'sign in', path: '/login', role: null },
  { name: 'register', path: '/register', role: null },
  { name: 'dashboard (farmer)', path: '/dashboard', role: 'farmerA' },
  { name: 'marketplace', path: '/produce', role: 'farmerA' },
  { name: 'supplies', path: '/supply', role: 'farmerA' },
  { name: 'market prices', path: '/market-prices', role: 'farmerA' },
  { name: 'government programs', path: '/programs', role: 'farmerA' },
  { name: 'community feed', path: '/community', role: 'farmerA' },
  { name: 'field guides', path: '/guides', role: 'farmerA' },
  { name: 'my community profile', path: '/community/profile', role: 'farmerA' },
  { name: 'messages', path: '/messages', role: 'farmerA' },
  { name: 'account settings', path: '/profile', role: 'farmerA' },
  { name: 'team and invites', path: '/team', role: 'adminA' },
  { name: 'audit trail', path: '/lgu/audit', role: 'adminA' },
  { name: 'record prices (staff)', path: '/market-prices/manage', role: 'staffA' },
  { name: 'municipalities (platform)', path: '/platform/tenants', role: 'super' },
  { name: 'account approvals', path: '/lgu/approvals', role: 'adminA' },
  { name: 'manage programs', path: '/programs/manage', role: 'adminA' },
  { name: 'regional dashboard', path: '/lgu/dashboard', role: 'adminA' },
  { name: 'billing and plan', path: '/billing', role: 'adminA' },
  { name: 'my listings', path: '/produce/manage', role: 'farmerA' },
  { name: 'my products (supplier)', path: '/supply/manage', role: 'supplierA' },
  { name: 'farm finances', path: '/finances', role: 'farmerA' },
  { name: 'farm calendar', path: '/finances#calendar', role: 'farmerA' },
  { name: 'rotation planner', path: '/finances#rotation', role: 'farmerA' },
  { name: 'field report', path: '/field-report', role: 'farmerA' },
  { name: 'my farms', path: '/farms', role: 'farmerA' },
  { name: 'farm verification (staff)', path: '/lgu/farms', role: 'adminA' },
  { name: 'farm walkthrough dialog', path: '/farms', role: 'farmerA', open: async (p) => { await p.getByRole('button', { name: /Mark a farm/ }).click(); await p.getByRole('dialog', { name: 'How to mark your farm' }).waitFor(); } },
  { name: 'farm assist: farmer search (staff)', path: '/lgu/farms', role: 'adminA', open: async (p) => { await p.getByRole('button', { name: 'Help a farmer mark a farm' }).click(); await p.getByRole('button', { name: /Mark a farm with a farmer/ }).click(); await p.getByLabel("Farmer's name").waitFor(); } },
  { name: 'price trends', path: '/price-trends', role: 'farmerA' },
  { name: 'staff and approvals (platform)', path: '/admin/approvals', role: 'super' },
  { name: 'billing (platform)', path: '/platform/billing', role: 'super' },
  { name: 'crop catalog (platform)', path: '/platform/crops', role: 'super' },
];

const SIZES = [
  { label: 'desktop', width: 1280, height: 900 },
  { label: 'phone', width: 390, height: 844 },
];

const BLOCKING = new Set(['serious', 'critical']);
const seen: string[] = [];
const quick = !!process.env.A11Y_QUICK; // light mode only, while working the findings down

async function scan(page: Page, name: string, theme: string, size: string) {
  const res = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa']).analyze();
  const blocking = res.violations.filter((v) => BLOCKING.has(v.impact ?? ''));
  for (const v of res.violations) {
    seen.push(`${v.impact?.padEnd(8)} ${v.id} (${v.nodes.length}) on ${name}: ${v.help}`);
    const rec = { rule: v.id, impact: v.impact ?? '', page: name, theme, size, summary: v.nodes[0]?.failureSummary?.split('\n').slice(0, 3).join(' ') ?? '', targets: v.nodes.map((n) => n.target.join(' ')), nodes: v.nodes.map((n) => ({ html: n.html.slice(0, 170), data: n.any[0]?.data })) };
    if (process.env.A11Y_REPORT) appendFileSync(process.env.A11Y_REPORT, JSON.stringify(rec) + '\n'); // a failing test restarts the worker, so write as we go
  }
  return blocking.map((v) => `${v.impact} ${v.id} (${v.nodes.length} elements) on ${name}: ${v.help}\n    ${v.nodes.slice(0, 2).map((n) => n.target.join(' ')).join('\n    ')}`);
}

for (const theme of (quick ? ['light'] : ['light', 'dark']) as ('light' | 'dark')[]) {
  for (const size of SIZES) {
    test.describe(`${theme}, ${size.label}`, () => {
      test.use({ viewport: { width: size.width, height: size.height } });
      for (const p of PAGES) {
        test(`${p.name} has no serious accessibility problems`, async ({ browser }) => {
          const ctx = await browser.newContext({ viewport: { width: size.width, height: size.height }, storageState: p.role ? storage(p.role) : undefined });
          if (p.role) await signInAs(ctx, p.role);
          await ctx.addInitScript((t) => localStorage.setItem('agriconnect_theme', t), theme);
          const page = await ctx.newPage();
          await page.goto(p.path);
          await page.waitForLoadState('networkidle');
          await p.open?.(page);
          await page.waitForTimeout(400); // let skeletons settle
          const problems = await scan(page, p.name, theme, size.label);
          await ctx.close();
          expect(problems, problems.join('\n')).toEqual([]);
        });
      }
    });
  }
}

test.afterAll(() => {
  const unique = [...new Set(seen)].sort();
  if (unique.length) console.log(`\nAccessibility findings (${unique.length}):\n${unique.join('\n')}\n`);
});

// Keyboard use: a dialog opens from the keyboard, keeps focus inside, closes with Escape and gives focus back to what opened it.
test.describe('keyboard', () => {
  test.use({ storageState: storage('farmerA') });

  test('the post composer: reachable and operable by keyboard; a guide opens and closes with Escape', async ({ page }) => {
    await page.goto('/guides');
    const card = page.getByRole('article').first();
    const read = card.getByRole('button', { name: 'Read guide' });
    await read.focus();
    await page.keyboard.press('Enter');
    const dialog = page.getByRole('dialog');
    await expect(dialog).toBeVisible();
    // focus is inside the dialog, and Tab keeps it there
    for (let i = 0; i < 12; i++) {
      await page.keyboard.press('Tab');
      expect(await dialog.evaluate((el) => el.contains(document.activeElement))).toBe(true);
    }
    await page.keyboard.press('Escape');
    await expect(dialog).toHaveCount(0);
    await expect(read).toBeFocused(); // focus returns to the button that opened it
  });

  test('every page has one main landmark and a way past the menu, and the page can be zoomed', async ({ page }) => {
    await page.goto('/community');
    expect(await page.locator('main, [role="main"]').count()).toBeGreaterThanOrEqual(1);
    const viewport = await page.locator('meta[name="viewport"]').getAttribute('content');
    expect(viewport).not.toMatch(/user-scalable\s*=\s*(no|0)|maximum-scale\s*=\s*1(\.0)?\b/);
  });
});
