import { defineConfig, devices } from '@playwright/test';

import {
  APP_PORT,
  APP_URL,
  E2E_DIR,
  MAIN_DB_PATH,
  TAVILY_STUB_PORT,
  TAVILY_STUB_URL,
} from './e2e-env';

// Default suite (tests/): fully deterministic — in-process fake Live model
// (TASTEBUD_FAKE_LIVE=1) and a local Tavily stub. No API keys, network, or
// quota involved. The app webServer entry first runs build-server.mjs
// (docker Go build into e2e/.bin/, clears the temp DB; Playwright starts
// webServer before globalSetup, so the build lives there), then exec's
// the binary.
//
// Real-model smoke suite (tests-live/): run with E2E_LIVE=1 (npm run
// test:live). It expects a manually started real server (with real
// GEMINI_API_KEY/TAVILY_API_KEY) reachable at STAGING_URL or localhost:8080.
const live = !!process.env.E2E_LIVE;

export default defineConfig({
  testDir: live ? './tests-live' : './tests',
  fullyParallel: false,
  forbidOnly: !!process.env.CI,
  retries: process.env.CI ? 2 : 0,
  workers: 1,
  reporter: 'html',

  use: {
    baseURL: process.env.STAGING_URL || APP_URL,
    trace: 'on-first-retry',
    screenshot: 'only-on-failure',
    actionTimeout: 10000,
    navigationTimeout: 30000,
  },

  projects: [
    {
      name: 'chromium',
      use: { ...devices['Desktop Chrome'] },
    },
  ],

  webServer: live
    ? undefined
    : [
        {
          command: 'node stub-tavily.mjs',
          cwd: E2E_DIR,
          url: `http://127.0.0.1:${TAVILY_STUB_PORT}/`,
          reuseExistingServer: false,
          timeout: 30000,
        },
        {
          command: 'node build-server.mjs && exec .bin/tastebud-host',
          cwd: E2E_DIR,
          url: APP_URL,
          reuseExistingServer: false,
          timeout: 180000,
          env: {
            PORT: String(APP_PORT),
            TASTEBUD_DB_PATH: MAIN_DB_PATH,
            TASTEBUD_FAKE_LIVE: '1',
            GEMINI_API_KEY: 'unused-fake-live',
            TAVILY_API_KEY: 'stub-key',
            TAVILY_BASE_URL: TAVILY_STUB_URL,
          },
        },
      ],
});
