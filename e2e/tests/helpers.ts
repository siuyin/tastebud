import { expect, type Page } from '@playwright/test';

// Condition badges in #health-card also use class "badge" (main.go fragment
// template), so the header status badge must be selected by its data-text
// binding to $statusText (index.html) to avoid strict-mode violations.
export function statusBadge(page: Page) {
  return page.locator('.badge[data-text="$statusText"]');
}

// Clears the default profile in the store (POST /profile/reset) so each
// test starts from the empty initial state regardless of execution order.
export async function resetStore(page: Page): Promise<void> {
  const res = await page.request.post('/profile/reset');
  if (!res.ok()) {
    throw new Error(`profile reset failed: HTTP ${res.status()}`);
  }
}

export async function startSession(page: Page): Promise<void> {
  await page.locator('#micToggle').click();
  await expect(page.locator('.transcript-entry.who-model').first()).toBeVisible({
    timeout: 30000,
  });
}

export async function stopSession(page: Page): Promise<void> {
  await page.locator('#micToggle').click();
  await expect(statusBadge(page)).toContainText('Ready to talk', { timeout: 10000 });
}

export async function sendText(page: Page, text: string): Promise<void> {
  await page.fill('#textFallback', text);
  await page.press('#textFallback', 'Enter');
}

async function modelTurnCount(page: Page): Promise<number> {
  return page.locator('.transcript-entry.who-model').count();
}

// Sends a message, then waits until the model produces a new transcript
// entry (i.e. its turn — including any tool call — has completed).
export async function sendAndWaitForModelTurn(page: Page, text: string): Promise<void> {
  const before = await modelTurnCount(page);
  await sendText(page, text);
  await expect
    .poll(async () => modelTurnCount(page), { timeout: 30000 })
    .toBeGreaterThan(before);
}

// Step 0/1 of the system instruction: typed profile ID entry, which makes
// the model call get_user_profile. Returns once the model replies.
export async function identify(page: Page, profileId = 'taste-bud-profile'): Promise<void> {
  await sendAndWaitForModelTurn(page, `My profile ID is ${profileId}`);
}

// Step 2: health baseline via a DOB + condition message. Also syncs on the
// SSE-updated #health-card (age 64 for DOB 1962-06-28).
export async function setBaseline(page: Page): Promise<void> {
  await sendAndWaitForModelTurn(
    page,
    'My date of birth is 1962-06-28 and I have high blood pressure',
  );
  await expect(page.locator('#health-card')).toContainText('64', { timeout: 20000 });
  await expect(page.locator('#health-card')).toContainText('high_blood_pressure', {
    timeout: 10000,
  });
}
