# TasteBud E2E Tests (Playwright)

End-to-end tests for the TasteBud live voice profile app, running against a local instance of the Go backend.

## Prerequisites

1. **Start the Go backend** (in a separate terminal):

```bash
# From /home/siuyin/exp/tastebud
docker exec -w "/home/siuyin/exp/tastebud" nvim bash -lc \
  "TAVILY_API_KEY=your-key go run ./cmd/tastebud/"
```

The server listens on `http://localhost:8080`.

2. **Install Playwright dependencies** (one-time):

```bash
cd e2e
npm install
npx playwright install chromium
```

3. **Set environment variables** (copy the example):

```bash
cp .env.example .env
# Edit .env with your TAVILY_API_KEY
```

## Running tests

```bash
cd e2e

# Run all tests
npm test

# Run with UI mode
npm run test:ui

# Run in debug mode
npm run test:debug

# Run against a different staging URL
STAGING_URL=http://localhost:8080 npm test
```

## Test coverage

| Test | What it verifies |
|------|-----------------|
| page loads with initial state | Header, badge, empty transcript, initial profile message |
| start voice session turns button red | Button class `live`, status "Live", text toggles |
| model greeting appears in transcript | Model output transcription panel populated |
| text fallback sends user message | User transcription + model response via text input |
| health baseline updates profile card | SSE updates age, conditions, rules in `#health-card` |
| palate anchor appears | Anchor dish shows in `#anchors-card` |
| remove palate anchor removes from UI | Anchor removed via `remove_palate_anchor` tool |
| tavily web search returns results | Model calls Tavily and speaks results |
| stop session clears transcript | Transcript emptied, profile reset, button green |

## Notes

- Tests use **text fallback only** (no microphone/audio). The WebSocket text path sends user messages and the model responds via audio + transcription.
- Playwright intercepts the WebSocket and SSE connections automatically; no additional configuration needed.
- Traces and screenshots are captured on failure for debugging.
