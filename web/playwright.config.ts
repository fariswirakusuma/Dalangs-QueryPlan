import { defineConfig, devices } from '@playwright/test';

// Runs against the real stack: the nginx-served static build on 3030 and the
// capped Go proxy on 9090. scripts/e2e.sh starts it (or reuses a running one).
export default defineConfig({
	testDir: './e2e',
	// The stack is shared and the wasm worker is per-page: one worker keeps the
	// timings honest and avoids six Chromium instances on a small runner.
	fullyParallel: false,
	workers: 1,
	timeout: 45_000,
	expect: { timeout: 15_000 },
	forbidOnly: Boolean(process.env.CI),
	retries: process.env.CI ? 1 : 0,
	reporter: process.env.CI ? [['list'], ['html', { open: 'never' }]] : [['list']],
	use: {
		baseURL: process.env.DALANGS_E2E_BASE ?? 'http://localhost:3030',
		trace: 'retain-on-failure',
		video: 'off'
	},
	projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'] } }]
});
