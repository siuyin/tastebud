# TasteBud — AGENTS.md

## Project Overview

TasteBud is a voice-guided palate & nutrition profile app for older adults. It uses Gemini Live (audio) with voice model Aoede, allowing users to build a personal food preference profile via voice conversation.

**Tech stack:** Go backend, vanilla HTML/CSS/JS frontend (embedded via `//go:embed`), Datastar SSE for reactive UI updates, WebSocket for bidirectional audio/text.

## Key Directories

| Directory | Contents |
|-----------|----------|
| `cmd/tastebud/` | Go HTTP server (main entry point, WebSocket + SSE handlers) |
| `internal/agent/` | Gemini Live session management, tool declarations, RunLive loop |
| `internal/tools/` | Store + tool handlers (baseline, search examples, palate anchors, exceptions, confirm, tavily search, get profile) |
| `internal/profile/` | Profile data model, validation, age computation |
| `content/web/` | Frontend HTML/CSS/JS (embedded into binary) |
| `e2e/` | Playwright E2E tests (gitignored, `node_modules` gitignored) |

## Environment Variables

| Variable | Purpose | Example |
|----------|---------|---------|
| `GEMINI_API_KEY` | Gemini Live API key | Required |
| `TAVILY_API_KEY` | Tavily web search API key | Optional (enables web search tool) |
| `TASTEBUD_LIVE_MODEL` | Override live model | `gemini-4-live` |
| `TASTEBUD_LIVE_VOICE` | Override voice name | `Aoede` |
| `TAVILY_BASE_URL` | Override Tavily endpoint (testing) | `http://localhost:9999` |
| `TASTEBUD_DB_PATH` | SQLite store path | `store.db` |
| `TASTEBUD_FAKE_LIVE` | Use scripted fake Live session instead of Gemini (E2E tests) | `1` |
| `PORT` | HTTP listen port | `8080` |

## Build & Run

```bash
# Build
go build ./cmd/tastebud/

# Run
GEMINI_API_KEY=your-key TAVILY_API_KEY=your-key go run ./cmd/tastebud/

# With docker (per AGENTS.md at ~/.config/opencode/AGENTS.md)
docker exec -w "/h${PWD#$HOME}" nvim bash -lc "go run ./cmd/tastebud/"
```

## Code Style

- Add a blank line after `return nil, err` / `return nil, fmt.Errorf(...)` before the next statement to visually separate error handling from normal flow.

## Testing Guidelines

### Unit Tests — Mandatory for All Public Functions

**Every public function** (exported, capitalized name) in every package **must** have a corresponding unit test. This includes:

- All `Store` methods (e.g., `HandleSetHealthBaseline`, `HandleGetProfile`, `HandleTavilySearch`)
- All agent functions (e.g., `ResolveLiveConfig`, `liveTools`)
- All profile functions (e.g., `ComputeAge`, `Validate`)

**Test patterns used in this project:**

- Use `httptest.NewServer` to mock external HTTP calls (Tavily API)
- Use `os.Setenv`/`os.Unsetenv` with `defer` for env var manipulation
- Use table-driven tests where appropriate
- Tests live in `*_test.go` files next to the code they test

**Run tests:**
```bash
go test ./...
go test ./internal/tools/ -v
go test ./internal/agent/ -v
go test ./internal/profile/ -v
```

### E2E Tests

Playwright tests live in `e2e/`. The default suite (`e2e/tests/`) is **fully deterministic**: Playwright's `webServer` config builds the Go binary (via docker, into `e2e/.bin/`), starts it with `TASTEBUD_FAKE_LIVE=1` (scripted in-process fake session, `internal/agent/fake_live.go`) against a local Tavily stub (`e2e/stub-tavily.mjs`) and a temp DB. No API keys, network, or quota. Each test resets state via `POST /profile/reset` and synchronizes on model-transcript/card updates via helpers in `e2e/tests/helpers.ts` (no fixed sleeps). Tests use text fallback only (no microphone).

```bash
cd e2e && npm test                                    # all deterministic tests
cd e2e && npm test -- -g "health baseline updates"    # single test by title
cd e2e && npx playwright test --repeat-each=3         # repeatability check
```

`npm run test:live` (`E2E_LIVE=1`) instead runs `e2e/tests-live/` smoke tests against a **manually started real server** (real `GEMINI_API_KEY`/`TAVILY_API_KEY`, on `STAGING_URL` or `http://localhost:8080`). Those are subject to model latency/nondeterminism and quota — manual/nightly only, not gating.

## WebSocket Concurrency

All writes to the Gemini Live `*genai.Session` WebSocket connection **must** be serialized with `LiveSession.mu` (`sync.Mutex`). This includes:

- `SendRealtimeInput` (pump goroutine)
- `SendClientContent` (pump goroutine)  
- `SendToolResponse` (main loop)

Never call these methods concurrently without holding the mutex.

## Profile State

The `Store` is created once at server startup and shared across all WebSocket connections. Profile data **persists across sessions** — stopping a WS connection clears the UI (transcript, button state) but **not** the store. A new WS connection reuses the same store with existing profile data intact.

## Gitignore

- `e2e/` directory (Playwright + node_modules)
- `node_modules/` (general catch-all)
- `*secret*` (secret.env etc.)
- `bin/`, `*.test`, `coverage.*`, `vendor/`

## Tools Available (8 total)

1. `set_health_baseline` — Records DOB, conditions, guardrails
2. `search_contrasting_examples` — Tavily-powered dish alternatives
3. `record_palate_anchor` — Saves confirmed dish
4. `record_scoped_exception` — Records guardrail exceptions
5. `confirm_profile_complete` — Finalizes profile
6. `tavily_search` — Web search
7. `get_user_profile` — Retrieves existing profile by ID