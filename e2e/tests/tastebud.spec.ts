import { test, expect } from '@playwright/test';
import { spawn } from 'child_process';
import { unlink } from 'fs/promises';

test.use({ baseURL: process.env.STAGING_URL || 'http://localhost:8080' });

test.describe('TasteBud live voice profile', () => {

  test.beforeEach(async ({ page }) => {
    await page.goto('/', { waitUntil: 'domcontentloaded' });
    await page.waitForTimeout(1500);
  });

  test('page loads with initial state', async ({ page }) => {
    await expect(page.locator('h1')).toContainText('TasteBud');
    await expect(page.locator('.badge[data-text="$statusText"]')).toContainText('Ready to talk');
    await expect(page.locator('#micToggle')).toHaveText(/Start Voice Session/);
    await expect(page.locator('#transcript')).toBeEmpty();
    // Fresh profile shows the share prompt; a persisted one (SSE snapshot on
    // load) renders its Age instead — accept either source branch
    await expect(page.locator('#health-card')).toContainText(/Share your date of birth|Age:/);
  });

  test('start voice session turns button red and status live', async ({ page }) => {
    const btn = page.locator('#micToggle');
    await btn.click();

    await expect(btn).toHaveClass(/live/);
    // Status may be 'Live' (mic OK) or 'Text mode — mic unavailable' (headless)
    await expect(page.locator('.badge[data-text="$statusText"]')).toContainText(/Live|Text mode/, { timeout: 5000 });

    // Stop the session
    await btn.click();
    await expect(btn).not.toHaveClass(/live/);
    await expect(page.locator('.badge[data-text="$statusText"]')).toContainText('Ready to talk');
    await expect(page.locator('#micToggle')).toHaveText(/Start Voice Session/);
  });

  test('model greeting appears in transcript after starting session', async ({ page }) => {
    await page.locator('#micToggle').click();

    // Wait for model output transcription in transcript panel
    await expect(page.locator('.transcript-entry.who-model').first()).toBeVisible({ timeout: 20000 });
    await expect(page.locator('.transcript-entry.who-model .who').first()).toContainText('TasteBud');
    await expect(page.locator('.transcript-entry.who-model .text').last()).not.toBeEmpty();

    await page.locator('#micToggle').click();
  });

  test('text fallback sends user message and model responds', async ({ page }) => {
    await page.locator('#micToggle').click();

    // Wait for greeting to settle
    await page.waitForTimeout(3000);

    // Send text message
    await page.fill('#textFallback', 'My date of birth is 1962-06-28 and I have high blood pressure');
    await page.press('#textFallback', 'Enter');

    // User transcription should appear
    await expect(page.locator('.transcript-entry.who-input .text').last()).toContainText(
      'My date of birth is 1962-06-28 and I have high blood pressure',
      { timeout: 10000 }
    );

    // Model should respond
    await expect(page.locator('.transcript-entry.who-model .text').last()).not.toBeEmpty(
      { timeout: 20000 }
    );

    await page.locator('#micToggle').click();
  });

  test('health baseline updates profile card via SSE', async ({ page }) => {
    await page.locator('#micToggle').click();
    await page.waitForTimeout(3000);

    await page.fill('#textFallback', 'My date of birth is 1962-06-28 and I have high blood pressure');
    await page.press('#textFallback', 'Enter');

    // Profile card should update with age 64 (DOB 1962-06-28, today 2026-12-11) and conditions
    await expect(page.locator('#health-card')).toContainText('64', { timeout: 20000 });
    await expect(page.locator('#health-card')).toContainText('high blood pressure', {
      timeout: 20000,
    });

    await page.locator('#micToggle').click();
  });

  test('palate anchor appears after confirming a dish', async ({ page }) => {
    test.setTimeout(120_000);
    await page.locator('#micToggle').click();

    // Wait for the model greeting (step 0 asks for a typed profile ID next)
    await expect(page.locator('.transcript-entry.who-model').first()).toBeVisible({ timeout: 20000 });

    // Step 0/1: provide the profile ID (typed input only, per system instruction)
    await page.fill('#textFallback', 'My profile ID is taste-bud-profile');
    await page.press('#textFallback', 'Enter');
    await page.waitForTimeout(3000);

    // Step 2: set baseline first; sync on the model reply + card update
    const modelEntriesBefore = await page.locator('.transcript-entry.who-model').count();
    await page.fill('#textFallback', 'My date of birth is 1962-06-28 and I have high blood pressure');
    await page.press('#textFallback', 'Enter');
    await expect
      .poll(async () => page.locator('.transcript-entry.who-model').count(), { timeout: 30000 })
      .toBeGreaterThan(modelEntriesBefore);
    await expect(page.locator('#health-card')).toContainText('64', { timeout: 20000 });

    // Step 3: ask for dish examples - model should call search_contrasting_examples
    const modelEntriesBeforeExamples = await page.locator('.transcript-entry.who-model').count();
    await page.fill('#textFallback', 'I like lamb biriyani');
    await page.press('#textFallback', 'Enter');

    // Wait for the model to present the 3 contrasting dish options
    await expect
      .poll(async () => page.locator('.transcript-entry.who-model').count(), { timeout: 30000 })
      .toBeGreaterThan(modelEntriesBeforeExamples);
    await page.waitForTimeout(5000);

    // Explicitly confirm with authentic_match role
    await page.fill('#textFallback', 'The authentic match please — please save it as my palate anchor');
    await page.press('#textFallback', 'Enter');

    // Wait for record_palate_anchor to save the confirmed dish
    await expect(page.locator('#anchors-card')).toContainText(
      /authentic_match/, { timeout: 30000 }
    );

    await page.locator('#micToggle').click();
  });

  test('remove palate anchor removes it from UI', async ({ page }) => {
    await page.locator('#micToggle').click();
    await page.waitForTimeout(3000);

    // Set baseline and add an anchor
    await page.fill('#textFallback', 'My date of birth is 1962-06-28');
    await page.press('#textFallback', 'Enter');
    await page.waitForTimeout(3000);

    await page.fill('#textFallback', 'I like steamed fish');
    await page.press('#textFallback', 'Enter');
    await page.waitForTimeout(4000);

    // Verify anchor exists
    await expect(page.locator('#anchors-card')).not.toBeEmpty();

    // Ask to remove it
    await page.fill('#textFallback', 'Remove the steamed fish anchor');
    await page.press('#textFallback', 'Enter');

    // Anchor should be removed
    await expect(page.locator('#anchors-card')).not.toContainText('steamed fish', {
      timeout: 15000,
    });

    await page.locator('#micToggle').click();
  });

  test('tavily web search returns results', async ({ page }) => {
    await page.locator('#micToggle').click();
    await page.waitForTimeout(3000);

    await page.fill('#textFallback', 'What are the health benefits of steamed fish?');
    await page.press('#textFallback', 'Enter');

    // Model should use tavily_search and return web results
    await expect(page.locator('.transcript-entry.who-model .text').last()).not.toBeEmpty(
      { timeout: 25000 }
    );

    await page.locator('#micToggle').click();
  });

  test('stop session clears transcript and resets profile', async ({ page }) => {
    test.setTimeout(120_000);
    await page.locator('#micToggle').click();

    // Wait for model greeting to appear in transcript (same pattern as the
    // greeting test: wait for the entry to exist/visible first — asserting
    // not.toBeEmpty() on a not-yet-rendered .text element times out with
    // "element(s) not found" when Live greeting latency spikes)
    await expect(page.locator('.transcript-entry.who-model').first()).toBeVisible({ timeout: 30000 });
    await expect(page.locator('.transcript-entry.who-model .text').first()).not.toBeEmpty({
      timeout: 10000,
    });

    await page.fill('#textFallback', 'Hello');
    await page.press('#textFallback', 'Enter');

    // Verify transcript has content
    const count = await page.locator('.transcript-entry').count();
    expect(count).toBeGreaterThan(0);

    // Stop session
    await page.locator('#micToggle').click();

    // Transcript should be cleared
    await expect(page.locator('#transcript')).toBeEmpty();
    await expect(page.locator('.badge[data-text="$statusText"]')).toContainText('Ready to talk');
  });

  test('profile persists across sessions', async ({ page }) => {
    test.setTimeout(120_000);
    // Start first session
    await page.locator('#micToggle').click();
    await expect(page.locator('.transcript-entry.who-model').first()).toBeVisible({ timeout: 20000 });

    // Step 0/1: typed profile ID (the default profile the SSE snapshot renders)
    await page.fill('#textFallback', 'My profile ID is taste-bud-profile');
    await page.press('#textFallback', 'Enter');
    await page.waitForTimeout(3000);

    // Step 2: set health baseline to create profile data
    const modelEntriesBefore = await page.locator('.transcript-entry.who-model').count();
    await page.fill('#textFallback', 'My date of birth is 1962-06-28 and I have high blood pressure');
    await page.press('#textFallback', 'Enter');
    await expect
      .poll(async () => page.locator('.transcript-entry.who-model').count(), { timeout: 30000 })
      .toBeGreaterThan(modelEntriesBefore);

    // Wait for SSE to update profile card
    await expect(page.locator('#health-card')).toContainText('64', { timeout: 20000 });
    await expect(page.locator('#health-card')).toContainText('high blood pressure', {
      timeout: 10000,
    });

    // Stop session - UI should clear but profile store should persist
    await page.locator('#micToggle').click();
    await page.waitForTimeout(1000);

    // Start a new session
    await page.locator('#micToggle').click();
    await expect(page.locator('.transcript-entry.who-model').first()).toBeVisible({ timeout: 20000 });

    // Re-enter the profile ID: get_user_profile republishes the stored
    // profile to the UI (session start DOM-clears the cards)
    await page.fill('#textFallback', 'My profile ID is taste-bud-profile');
    await page.press('#textFallback', 'Enter');

    // Profile data should still be present in UI (persisted across sessions)
    await expect(page.locator('#health-card')).toContainText('64', { timeout: 20000 });
    await expect(page.locator('#health-card')).toContainText('high blood pressure', {
      timeout: 10000,
    });

    // Stop session
    await page.locator('#micToggle').click();
  });
});

test.describe('SQLite persistence across server restarts', () => {
  const DB_PATH = '/tmp/tastebud-e2e-store.db';
  const SERVER_PORT = 8081;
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

    const env = { ...process.env, PORT: String(SERVER_PORT), TASTEBUD_DB_PATH: DB_PATH };
    const serverBin = '/tmp/tastebud-host';
    serverProc = spawn(serverBin, [], {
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
      await new Promise((r) => setTimeout(r, 500));
    }
    throw new Error(`Server did not become ready on ${SERVER_URL}`);
  }

  async function stopServer(): Promise<void> {
    if (serverProc) {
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
    }
  }

  test('profile data persists across server restart via SQLite', async ({ page }) => {
    test.setTimeout(180_000);
    await startServer();

    try {
      await page.goto(SERVER_URL, { waitUntil: 'domcontentloaded' });
      await page.waitForTimeout(1500);

      // Start voice session to establish WebSocket connection
      await page.locator('#micToggle').click();

      // Wait for the model greeting (step 0 asks for a typed profile ID next)
      await expect(page.locator('.transcript-entry.who-model').first()).toBeVisible({ timeout: 20000 });

      // Provide a profile ID first (step 0 of system instruction). Must be
      // the default profile ID: /events renders Snapshot("taste-bud-profile")
      // on page load, so data under any other ID is not shown after restart.
      await page.fill('#textFallback', 'My profile ID is taste-bud-profile');
      await page.press('#textFallback', 'Enter');
      await page.waitForTimeout(3000);

      // Set health baseline to create profile data in SQLite
      const modelEntriesBefore = await page.locator('.transcript-entry.who-model').count();
      await page.fill('#textFallback', 'My date of birth is 1962-06-28 and I have high blood pressure');
      await page.press('#textFallback', 'Enter');
      await expect
        .poll(async () => page.locator('.transcript-entry.who-model').count(), { timeout: 30000 })
        .toBeGreaterThan(modelEntriesBefore);

      // Wait for SSE to update profile card
      await expect(page.locator('#health-card')).toContainText('64', { timeout: 20000 });
      await expect(page.locator('#health-card')).toContainText('high blood pressure', {
        timeout: 10000,
      });

      // Capture the profile_id the baseline was actually saved under — the
      // model may not echo the typed ID into set_health_baseline, and the
      // SSE initial snapshot only renders the default "taste-bud-profile".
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

      // Navigate to a fresh page
      await page.goto(SERVER_URL, { waitUntil: 'domcontentloaded' });
      await page.waitForTimeout(1500);

      // Post-restart recovery follows the source flow (step 0/1): start a
      // session and re-enter the saved profile ID — get_user_profile then
      // republishes that profile to the UI. (Page-load SSE alone only
      // renders the default profile, which may not be the saved one.)
      await page.locator('#micToggle').click();
      await expect(page.locator('.transcript-entry.who-model').first()).toBeVisible({ timeout: 20000 });
      await page.fill('#textFallback', `My profile ID is ${savedProfileId}`);
      await page.press('#textFallback', 'Enter');

      // Profile data should still be present (persisted via SQLite across restart)
      await expect(page.locator('#health-card')).toContainText('64', { timeout: 20000 });
      await expect(page.locator('#health-card')).toContainText('high blood pressure', {
        timeout: 10000,
      });
    } finally {
      await stopServer();
    }
  });
});
