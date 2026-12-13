import { test, expect } from '@playwright/test';
import { spawn } from 'child_process';
import { unlink } from 'fs/promises';

import {
  identify,
  resetStore,
  sendAndWaitForModelTurn,
  setBaseline,
  startSession,
  statusBadge,
  stopSession,
} from './helpers';
import {
  SERVER_BIN,
  SQLITE_TEST_DB_PATH,
  TAVILY_STUB_URL,
} from '../e2e-env';

test.use({ baseURL: process.env.STAGING_URL || 'http://localhost:8080' });

// Deterministic suite: the server under test runs the scripted fake Live
// model (TASTEBUD_FAKE_LIVE=1, set by playwright.config.ts webServer) and a
// local Tavily stub — no real model, network, or API keys. Real-model
// smoke tests live in tests-live/ (npm run test:live).

test.describe('TasteBud live voice profile', () => {
  test.beforeEach(async ({ page }) => {
    await resetStore(page);
    await page.goto('/', { waitUntil: 'domcontentloaded' });
    await expect(page.locator('h1')).toBeVisible();
  });

  test('page loads with initial state', async ({ page }) => {
    await expect(page.locator('h1')).toContainText('TasteBud');
    await expect(statusBadge(page)).toContainText('Ready to talk');
    await expect(page.locator('#micToggle')).toHaveText(/Start Voice Session/);
    await expect(page.locator('#transcript')).toBeEmpty();
    await expect(page.locator('#health-card')).toContainText('Share your date of birth');
  });

  test('start voice session turns button red and status live', async ({ page }) => {
    const btn = page.locator('#micToggle');
    await btn.click();

    await expect(btn).toHaveClass(/live/);
    // Status may be 'Live' (mic OK) or 'Text mode — mic unavailable' (headless)
    await expect(statusBadge(page)).toContainText(/Live|Text mode/, { timeout: 10000 });

    // Stop the session
    await btn.click();
    await expect(btn).not.toHaveClass(/live/);
    await expect(statusBadge(page)).toContainText('Ready to talk');
    await expect(page.locator('#micToggle')).toHaveText(/Start Voice Session/);
  });

  test('model greeting appears in transcript after starting session', async ({ page }) => {
    await startSession(page);

    await expect(page.locator('.transcript-entry.who-model .who').first()).toContainText('TasteBud');
    await expect(page.locator('.transcript-entry.who-model .text').first()).not.toBeEmpty();

    await page.locator('#micToggle').click();
  });

  test('text fallback sends user message and model responds', async ({ page }) => {
    await startSession(page);
    await identify(page);

    await sendAndWaitForModelTurn(
      page,
      'My date of birth is 1962-06-28 and I have high blood pressure',
    );

    // User transcription should appear
    await expect(page.locator('.transcript-entry.who-input .text').last()).toContainText(
      'My date of birth is 1962-06-28 and I have high blood pressure',
    );

    // Model should respond
    await expect(page.locator('.transcript-entry.who-model .text').last()).not.toBeEmpty();

    await page.locator('#micToggle').click();
  });

  test('health baseline updates profile card via SSE', async ({ page }) => {
    await startSession(page);
    await identify(page);
    await setBaseline(page);

    await page.locator('#micToggle').click();
  });

  test('palate anchor appears after confirming a dish', async ({ page }) => {
    await startSession(page);
    await identify(page);
    await setBaseline(page);

    // Step 3: dish affinity -> search_contrasting_examples (Tavily stub titles)
    await sendAndWaitForModelTurn(page, 'I like lamb biriyani');
    await expect(page.locator('.transcript-entry.who-model .text').last()).toContainText(
      'Stub Lamb Biriyani',
    );

    // Confirm the authentic match -> record_palate_anchor
    await sendAndWaitForModelTurn(page, 'The authentic match please — please save it as my palate anchor');

    await expect(page.locator('#anchors-card')).toContainText(/authentic_match/, {
      timeout: 10000,
    });
    await expect(page.locator('#anchors-card')).toContainText('Stub Lamb Biriyani');

    await page.locator('#micToggle').click();
  });

  test('remove palate anchor removes it from UI', async ({ page }) => {
    await startSession(page);
    await identify(page);
    await setBaseline(page);

    await sendAndWaitForModelTurn(page, 'I like lamb biriyani');
    await sendAndWaitForModelTurn(page, 'The authentic match please — please save it as my palate anchor');

    // Verify anchor exists (stub authentic dish title)
    await expect(page.locator('#anchors-card')).toContainText('Stub Lamb Biriyani', {
      timeout: 10000,
    });

    // Ask to remove it
    await sendAndWaitForModelTurn(page, 'Remove the Stub Lamb Biriyani anchor');

    // Anchor should be removed
    await expect(page.locator('#anchors-card')).not.toContainText('Stub Lamb Biriyani', {
      timeout: 10000,
    });

    await page.locator('#micToggle').click();
  });

  test('tavily web search returns results', async ({ page }) => {
    await startSession(page);
    await identify(page);

    await sendAndWaitForModelTurn(page, 'What are the health benefits of steamed fish?');

    // Model should use tavily_search (stub) and speak its answer
    await expect(page.locator('.transcript-entry.who-model .text').last()).toContainText(
      'omega-3',
    );

    await page.locator('#micToggle').click();
  });

  test('stop session clears transcript and resets profile', async ({ page }) => {
    await startSession(page);

    await sendAndWaitForModelTurn(page, 'Hello');

    // Verify transcript has content
    const count = await page.locator('.transcript-entry').count();
    expect(count).toBeGreaterThan(0);

    // Stop session
    await stopSession(page);

    // Transcript should be cleared
    await expect(page.locator('#transcript')).toBeEmpty();
  });

  test('profile persists across sessions', async ({ page }) => {
    // Session 1: identify + set baseline
    await startSession(page);
    await identify(page);
    await setBaseline(page);

    // Stop session - UI should clear but profile store should persist
    await stopSession(page);

    // Session 2: re-identify; get_user_profile republishes the stored
    // profile to the UI (session start DOM-clears the cards)
    await startSession(page);
    await identify(page);

    await expect(page.locator('#health-card')).toContainText('64', { timeout: 10000 });
    await expect(page.locator('#health-card')).toContainText('high_blood_pressure', {
      timeout: 10000,
    });

    await page.locator('#micToggle').click();
  });
});

test.describe('SQLite persistence across server restarts', () => {
  const DB_PATH = SQLITE_TEST_DB_PATH;
  const SERVER_PORT = 18081;
  const SERVER_URL = `http://localhost:${SERVER_PORT}`;

  let serverProc: ReturnType<typeof spawn> | null = null;

  async function startServer(cleanDb = true): Promise<void> {
    // Clean up any previous DB (first start only — a restart must keep it)
    if (cleanDb) {
      try {
        await unlink(DB_PATH);
      } catch {
        // ignore if not exists
      }
    }

    const env = {
      ...process.env,
      PORT: String(SERVER_PORT),
      TASTEBUD_DB_PATH: DB_PATH,
      TASTEBUD_FAKE_LIVE: '1',
      GEMINI_API_KEY: 'unused-fake-live',
      TAVILY_API_KEY: 'stub-key',
      TAVILY_BASE_URL: TAVILY_STUB_URL,
    };
    serverProc = spawn(SERVER_BIN, [], {
      env,
      cwd: '..',
      stdio: ['ignore', 'pipe', 'pipe'],
    });

    // Wait for server to be ready
    for (let i = 0; i < 50; i++) {
      try {
        const res = await fetch(`${SERVER_URL}/`);
        if (res.ok) {
          return;
        }
      } catch {
        // not ready yet
      }
      await new Promise((r) => setTimeout(r, 200));
    }
    throw new Error(`Server did not become ready on ${SERVER_URL}`);
  }

  async function waitForPortFree(): Promise<void> {
    for (let i = 0; i < 50; i++) {
      try {
        await fetch(`${SERVER_URL}/`);
      } catch {
        return;
      }
      await new Promise((r) => setTimeout(r, 200));
    }
  }

  async function stopServer(): Promise<void> {
    if (!serverProc) {
      return;
    }

    serverProc.kill('SIGTERM');
    try {
      await new Promise<void>((resolve) => {
        serverProc!.on('close', () => resolve());
        setTimeout(() => resolve(), 5000);
      });
    } catch {
      // ignore
    }
    serverProc = null;
    await waitForPortFree();
  }

  test('profile data persists across server restart via SQLite', async ({ page }) => {
    test.setTimeout(120_000);
    await startServer();

    try {
      await page.goto(SERVER_URL, { waitUntil: 'domcontentloaded' });

      await startSession(page);
      await identify(page);
      await setBaseline(page);

      // Capture the profile_id the baseline was actually saved under.
      let savedProfileId = 'taste-bud-profile';
      try {
        const raw = await page.locator('#raw-json').textContent();
        const pid = raw ? JSON.parse(raw).profile_id : null;
        if (pid) savedProfileId = pid;
      } catch {
        // fall back to the default profile ID
      }

      // Stop the server (simulates server restart)
      await stopServer();

      // Restart the server with the same SQLite DB (do not delete it)
      await startServer(false);

      await page.goto(SERVER_URL, { waitUntil: 'domcontentloaded' });

      // Post-restart recovery: start a session and re-enter the saved
      // profile ID — get_user_profile republishes that profile to the UI.
      // (Page-load SSE alone only renders the default profile, which may
      // not be the saved one.)
      await startSession(page);
      await identify(page, savedProfileId);

      await expect(page.locator('#health-card')).toContainText('64', { timeout: 10000 });
      await expect(page.locator('#health-card')).toContainText('high_blood_pressure', {
        timeout: 10000,
      });
    } finally {
      await stopServer();
    }
  });
});
