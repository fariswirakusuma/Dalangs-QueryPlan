import { expect, test, type Page } from '@playwright/test';

// End-to-end coverage of the published app: the contracts load and validate,
// the Wasm module runs in its worker, a plan is projected, a catalog is parsed,
// and the consent gate actually blocks a cross-site call.
//
// Everything here crosses real HTTP against the built image; unit tests already
// cover the runtime in isolation.

/** Waits until the app has loaded the network and the worker is usable. */
async function ready(page: Page) {
	await page.goto('/');
	await expect(page.getByText('network validated')).toBeVisible();
	await expect(page.getByRole('button', { name: 'Run plan' })).toBeEnabled();
}

// Match on the panel heading, not on any text: "Run a query…" in the plan panel
// would otherwise collide with the Query panel.
const panel = (page: Page, heading: string) =>
	page.locator('section.panel').filter({ has: page.getByRole('heading', { name: heading, exact: true }) });

async function runPlan(page: Page) {
	await page.getByRole('button', { name: 'Run plan' }).click();
	await expect(page.getByRole('button', { name: 'Cancel' })).toHaveCount(0);
}

test('loads the published network and reports the inference mode', async ({ page }) => {
	await ready(page);
	// No credential is configured in the composed stack, so the app must say so
	// instead of pretending a model ran.
	await expect(page.getByText('deterministic · no credential')).toBeVisible();
	await expect(page.locator('section.panel')).toHaveCount(5);

	const catalog = panel(page, 'Catalog');
	await expect(catalog.getByRole('row', { name: /orders/ })).toContainText('5,000,000');
});

test('computes the plan in the worker and projects a missing index', async ({ page }) => {
	await ready(page);
	await runPlan(page);

	const plan = panel(page, 'Estimated plan');
	await expect(plan).toContainText('99.9% cheaper');
	await expect(plan).toContainText('NestedLoop');
	// The DDL is exported from the Wasm result untouched.
	await expect(plan).toContainText('CREATE INDEX idx_orders_total_cents');
	await expect(plan).toContainText('"filterColumn": "total_cents"');

	await expect(panel(page, 'Agent loop')).toContainText('3 invocations · 1 tools');

	// The panel is contract-driven: a wasm_worker metric with a real value.
	const execRow = panel(page, 'Runtime telemetry').getByRole('row', { name: /wasm_exec_duration_ms/ });
	await expect(execRow).toBeVisible();
	await expect(execRow).not.toContainText('—');
});

test('parses DDL into the catalog inside the worker', async ({ page }) => {
	await ready(page);

	await page.locator('#source').fill(
		'CREATE TABLE events (id BIGINT PRIMARY KEY, visitor_id BIGINT NOT NULL, kind TEXT NOT NULL);'
	);
	await page.getByRole('button', { name: 'Parse catalog' }).click();

	const catalog = panel(page, 'Catalog');
	await expect(catalog.getByRole('row', { name: /events/ })).toBeVisible();
	await expect(catalog).not.toContainText('orders');
});

test('refuses the cross-site peer call when consent is denied', async ({ page }) => {
	await ready(page);
	await runPlan(page);
	await page.getByRole('button', { name: 'Ask the peer' }).click();

	// The dialog must name the exact target and the fields that would travel.
	const dialog = page.getByRole('alertdialog');
	await expect(dialog).toBeVisible();
	await expect(dialog).toContainText('dalangs-dba-policy.vercel.app/agent-manifest.json');
	await expect(dialog).toContainText('sly_data_in');

	await dialog.getByRole('button', { name: 'Deny' }).click();

	await expect(dialog).toHaveCount(0);
	await expect(panel(page, 'Query')).toContainText('peer · refused');

	const consentRow = panel(page, 'Runtime telemetry').getByRole('row', { name: /consent_decision/ });
	await expect(consentRow).toContainText('denied');
});

test('reports an out-of-catalog query with a source position', async ({ page }) => {
	await ready(page);

	await page.locator('#sql').fill('SELECT * FROM warehouses WHERE id = 1');
	await runPlan(page);

	const alert = page.getByRole('alert').filter({ hasText: 'catalog' });
	await expect(alert).toBeVisible();
	await expect(alert).toContainText('line 1, column');
	await expect(panel(page, 'Estimated plan')).toContainText('Run a query');
});
