import * as os from 'node:os';
import * as path from 'node:path';

// Shared constants for the deterministic E2E setup (config, global setup, specs).
export const E2E_DIR = path.dirname(__filename);
export const REPO_ROOT = path.resolve(E2E_DIR, '..');

export const APP_PORT = 8080;
export const APP_URL = `http://localhost:${APP_PORT}`;

export const TAVILY_STUB_PORT = 18099;
export const TAVILY_STUB_URL = `http://127.0.0.1:${TAVILY_STUB_PORT}/search`;

export const SERVER_BIN = path.join(E2E_DIR, '.bin', 'tastebud-host');
export const MAIN_DB_PATH = path.join(os.tmpdir(), 'tastebud-e2e-main.db');
export const SQLITE_TEST_DB_PATH = path.join(os.tmpdir(), 'tastebud-e2e-store.db');
