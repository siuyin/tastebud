import { test, expect } from '@playwright/test';

import {
  identify,
  resetStore,
  sendAndWaitForModelTurn,
  startSession,
  stopSession,
} from '../tests/helpers';

// Real-model smoke tests (manual/nightly only — NOT part of default
// `npm test`). Require a manually started server with real
// GEMINI_API_KEY/TAVILY_API_KEY (see playwright.config.ts E2E_LIVE mode).
// Subject to model latency/nondeterminism and API quota by design.

test.use({ baseURL: process.env.STAGING_URL || 'http://localhost:8080' });

test.describe('TasteBud live smoke (real model)', () => {
  test.beforeEach(async ({ page }) => {
    await resetStore(page);
    await page.goto('/', { waitUntil: 'domcontentloaded' });
    await expect(page.locator('h1')).toBeVisible();
  });

  test('live: model greeting appears in transcript', async ({ page }) => {
    test.setTimeout(120_000);
    await startSession(page);

    await expect(page.locator('.transcript-entry.who-model .who').first()).toContainText('TasteBud');
    await expect(page.locator('.transcript-entry.who-model .text').first()).not.toBeEmpty();

    await stopSession(page);
  });

  test('live: health baseline updates profile card', async ({ page }) => {
    test.setTimeout(180_000);
    await startSession(page);
    await identify(page);
    await sendAndWaitForModelTurn(
      page,
      'My date of birth is 1962-06-28 and I have high blood pressure',
    );

    await expect(page.locator('#health-card')).toContainText('64', { timeout: 30000 });
    // Real model may emit the enum or spaced form depending on the run
    await expect(page.locator('#health-card')).toContainText(/high[ _]blood[ _]pressure/, {
      timeout: 15000,
    });

    await stopSession(page);
  });

  test('live: stop session clears transcript', async ({ page }) => {
    test.setTimeout(120_000);
    await startSession(page);
    await sendAndWaitForModelTurn(page, 'Hello');

    const count = await page.locator('.transcript-entry').count();
    expect(count).toBeGreaterThan(0);

    await stopSession(page);
    await expect(page.locator('#transcript')).toBeEmpty();
  });
});
