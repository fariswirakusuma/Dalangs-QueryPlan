import { defineConfig, devices } from '@playwright/test';

// `E2E_BROWSERS=chromium,firefox` selects the matrix; default is Chromium so a
// quick local run does not download Firefox.
const requested = (process.env.E2E_BROWSERS ?? 'chromium')
	.split(',')
	.map((name) => name.trim())
	.filter(Boolean);

const projects = [];
if (requested.includes('chromium')) projects.push({ name: 'chromium', use: { ...devices['Desktop Chrome'] } });
if (requested.includes('firefox')) projects.push({ name: 'firefox', use: { ...devices['Desktop Firefox'] } });

// Runs against the real stack: the nginx-served static build on 3030 and the
// capped Go proxy on 9090. scripts/e2e.sh starts it (or reuses a running one).
export default defineConfig({
	testDir: '.',
	testMatch: ['e2e/**/*.spec.ts', 'tests/e2e/**/*.spec.ts'],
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
	projects,
	webServer: {
		command: 'node ../scripts/peer_site.cjs',
		url: 'http://localhost:3031/agent-manifest.json',
		reuseExistingServer: true,
		timeout: 15_000,
		env: { PEER_PORT: '3031' }
	}
});
