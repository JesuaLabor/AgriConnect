import { expect } from '@playwright/test';
import type { Page } from '@playwright/test';

/** Picks a crop in the searchable crop picker of the price page. */
export async function pickCrop(page: Page, name: string) {
  const crop = page.getByRole('combobox', { name: 'Crop' });
  await crop.fill(name);
  await page.getByRole('option', { name: new RegExp(name) }).first().click();
  await expect(crop).toHaveValue(name); // the chosen crop is shown in the field
}

/** The price page's "Record a price" form. */
export async function publishPrice(page: Page, opts: { crop: string; price: string; market?: string }) {
  await pickCrop(page, opts.crop);
  await page.getByLabel('Price (₱)').fill(opts.price);
  if (opts.market) await page.getByLabel('Market / trading post').fill(opts.market);
  await page.getByRole('button', { name: 'Publish price' }).click();
}

export const dayOffset = (days: number): string => {
  const d = new Date();
  d.setDate(d.getDate() + days);
  return d.toLocaleDateString('en-CA');
};
