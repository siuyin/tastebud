# TasteBud E2E Tests (Playwright)

## Default suite — deterministic (no real model)

```bash
cd e2e
npm install                 # one-time
npx playwright install chromium   # one-time
npm test                    # run all deterministic tests
npm test -- -g "health baseline updates"   # single test by title
```

Playwright auto-starts everything (`webServer` in `playwright.config.ts`):

- builds the Go binary via docker into `e2e/.bin/tastebud-host` (`build-server.mjs`),
- starts a local Tavily stub (`stub-tavily.mjs`, port 18099),
- starts the server with `TASTEBUD_FAKE_LIVE=1` — a scripted in-process fake
  Live model (`internal/agent/fake_live.go`) — against a temp SQLite DB.

**No API keys, network, or Gemini quota needed.** Each test resets profile
state (`POST /profile/reset`) and waits on observable UI state (helpers in
`tests/helpers.ts`) instead of fixed sleeps, so tests are order-independent.

## Real-model smoke suite (manual only)

```bash
# Terminal 1: start the real server with real keys (port 8080)
# Terminal 2:
cd e2e && npm run test:live
```

`E2E_LIVE=1` runs `tests-live/smoke.spec.ts` against the manually started
server at `STAGING_URL` or `http://localhost:8080`. Subject to model
latency/nondeterminism and API quota — not gating.

## Notes

- Tests use **text fallback only** (no microphone/audio).
- The header status badge must be selected as `.badge[data-text="$statusText"]`:
  condition badges in `#health-card` also use class `badge`.
- Traces/screenshots are captured on failure (`test-results/`, gitignored).
