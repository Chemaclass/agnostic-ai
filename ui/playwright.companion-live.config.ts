import { defineConfig, devices } from '@playwright/test'

// The companion's real pages, served by the live harness (companion/e2elive_harness.go:
// the companion's own Go handlers) with a real agnostic-ai serve behind it.
// make companion-e2e-live seeds and starts both, then runs this; the specs
// need that run's folder, so they do not start on their own. Specs run in file order.
const run = process.env.COMPANION_LIVE_DIR
const port = Number(process.env.COMPANION_LIVE_PORT ?? 4340)
const executablePath = process.env.E2E_CHROMIUM_PATH

export default defineConfig({
  testDir: './e2e/companion-live',
  testMatch: /\d\d-.*\.spec\.ts/,
  timeout: 90_000,
  expect: { timeout: 15_000 },
  fullyParallel: false,
  workers: 1,
  retries: 0,
  reporter: [['list']],
  outputDir: `${run ?? 'test-results'}/state/test-results`,
  use: {
    baseURL: `http://127.0.0.1:${port}`,
    viewport: { width: 432, height: 624 },
    contextOptions: { reducedMotion: 'reduce' },
    trace: 'retain-on-failure',
    launchOptions: executablePath ? { executablePath } : {},
  },
  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'], viewport: { width: 432, height: 624 } } }],
})
