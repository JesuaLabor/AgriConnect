import { defineConfig } from '@playwright/test';

const web = process.env.E2E_WEB_URL ?? 'http://localhost:4181';

export default defineConfig({
  testDir: './tests',
  globalSetup: './global-setup.ts',
  // The tests share one database, so they run one at a time, in file order. Each file uses its own crops.
  workers: 1,
  fullyParallel: false,
  retries: process.env.CI ? 1 : 0,
  timeout: 40_000,
  expect: { timeout: 8_000 },
  reporter: process.env.CI ? [['list'], ['html', { open: 'never' }]] : 'list',
  use: {
    baseURL: web,
    viewport: { width: 1280, height: 900 },
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
    // Locally E2E_CHANNEL=chrome uses the installed Chrome; CI uses the downloaded Chromium.
    channel: process.env.E2E_CHANNEL || undefined,
  },
});
