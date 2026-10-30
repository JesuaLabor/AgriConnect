import { defineConfig } from '@playwright/test';

const web = process.env.E2E_WEB_URL ?? 'http://localhost:4181';
const mobile = process.env.E2E_MOBILE_URL ?? 'http://localhost:4182';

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
  // Two apps, one API: the web app on a desktop screen, the mobile PWA on a phone screen (tests/mobile/). They run one after the other.
  projects: [
    { name: 'web', testIgnore: '**/mobile/**' },
    { name: 'mobile', testMatch: '**/mobile/**/*.spec.ts', use: { baseURL: mobile, viewport: { width: 390, height: 844 }, hasTouch: true } },
  ],
  use: {
    baseURL: web,
    viewport: { width: 1280, height: 900 },
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
    // Locally E2E_CHANNEL=chrome uses the installed Chrome; CI uses the downloaded Chromium.
    channel: process.env.E2E_CHANNEL || undefined,
  },
});
