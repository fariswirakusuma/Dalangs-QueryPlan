import { test, expect } from '@playwright/test';
import { panel } from '../../e2e/support';

const TABLES = [
	'customers',
	'addresses',
	'merchants',
	'warehouses',
	'categories',
	'products',
	'promotions',
	'orders',
	'order_items',
	'shipments'
];

test('runs the 10-table multi-query preset as a batch with zero main-thread blocking', async ({
	page
}) => {
	await page.goto('/');
	await expect(page.getByText('network validated')).toBeVisible();

	// One click loads the catalog and the 12-query script, then opens the workbench.
	await page
		.getByRole('button', { name: /PostgreSQL · 10-Table Multi-Query Batch/ })
		.click();
	const compute = page.getByRole('button', { name: 'Compute Plan' });
	await expect(compute).toBeVisible();

	const catalog = panel(page, 'Catalog');
	for (const table of TABLES) {
		await expect(
			catalog.getByRole('button', { name: new RegExp(`\\.public\\.${table}`) }).first()
		).toBeVisible();
	}

	const sql = page.locator('#sql');
	await expect(sql).toHaveValue(/SELECT/);
	await expect(sql).toHaveValue(/FROM orders[\s\S]*FROM orders/);
	// The batch must not regress to SELECT-only: it carries DML, DDL, nested
	// selects, and a CTE/window sequence.
	await expect(sql).toHaveValue(/UPDATE orders SET/);
	await expect(sql).toHaveValue(/DELETE FROM order_items/);
	await expect(sql).toHaveValue(/INSERT INTO shipments/);
	await expect(sql).toHaveValue(/CREATE VIEW v_active_orders/);
	await expect(sql).toHaveValue(/IN \(SELECT/);
	await expect(sql).toHaveValue(/WITH recent AS/);
	await expect(sql).toHaveValue(/ROW_NUMBER\(\) OVER/);
	await expect(sql).toHaveValue(/ON CONFLICT \(shipment_id\)/);
	await expect(sql).toHaveValue(/HAVING SUM/);

	await compute.click();
	await expect(page.getByRole('button', { name: 'Stop Run' })).toHaveCount(0);
	await expect(compute).toBeEnabled();
	await expect(page.getByRole('alert')).toHaveCount(0);

	// The preset has exactly 12 statements in its PRESET_QUERIES batch.
	await expect(page.getByText(/Batch:\s*12 statement\(s\)/)).toBeVisible();

	await page.getByRole('tab', { name: 'WASM & BATCH TELEMETRY' }).click();
	const telemetry = panel(page, 'Wasm & Batch telemetry');
	await expect(telemetry.getByRole('heading', { name: /batch analysis/i })).toBeVisible();
	const statements = telemetry.locator('dl.facts > div').filter({ hasText: 'Statements' });
	await expect(statements.locator('dd')).toHaveText('12');

	// The Wasm work runs in the worker, so the UI thread reports no long task.
	const blocking = telemetry
		.getByRole('row')
		.filter({ hasText: 'main_thread_blocking_ms' });
	await expect(blocking.locator('td').last()).toHaveText(/^0(\.00)?$/);
});

test('runs the 20-DB / 800-table DuckDB mesh as a cross-database batch', async ({ page }) => {
	await page.goto('/');
	await expect(page.getByText('network validated')).toBeVisible();

	await page
		.getByRole('button', { name: /DuckDB · 20-DB \/ 800-Table Mesh/ })
		.click();
	const compute = page.getByRole('button', { name: 'Compute Plan' });
	await expect(compute).toBeVisible();

	const catalog = panel(page, 'Catalog');
	await expect(catalog).toContainText('20 Databases');
	await expect(catalog).toContainText('800 Tables');
	await expect(catalog).toContainText('dw19');

	const sql = page.locator('#sql');
	await expect(sql).toHaveValue(/FROM dw00\.main\.dw00_t00/);
	await expect(sql).toHaveValue(/dw19\.main\.dw19_t01/);

	await compute.click();
	await expect(page.getByRole('button', { name: 'Stop Run' })).toHaveCount(0);
	await expect(compute).toBeEnabled();
	await expect(page.getByRole('alert')).toHaveCount(0);
	await expect(page.getByText(/Batch:\s*12 statement\(s\)/)).toBeVisible();

	await page.getByRole('tab', { name: 'WASM & BATCH TELEMETRY' }).click();
	const telemetry = panel(page, 'Wasm & Batch telemetry');
	await expect(telemetry.getByRole('heading', { name: /batch analysis/i })).toBeVisible();
	const statements = telemetry.locator('dl.facts > div').filter({ hasText: 'Statements' });
	await expect(statements.locator('dd')).toHaveText('12');

	const blocking = telemetry
		.getByRole('row')
		.filter({ hasText: 'main_thread_blocking_ms' });
	// The 800-table preset serializes its catalog once on the main thread. The
	// 10-table preset above is the zero-blocking proof; keep this bound honest.
	const blockingCell = blocking.locator('td').last();
	await expect(blockingCell).toHaveText(/^\d+(\.\d+)?$/);
	expect(Number(await blockingCell.innerText())).toBeLessThan(250);
});

test('runs the 20-DB mesh through the agentic path without a catalog error', async ({ page }) => {
	// Regression: the agentic run used to send the flat catalog while Compute
	// Plan sent the qualified `db.schema.table` aliases, so every statement
	// failed inside run_cost_model with "table is not in the catalog".
	await page.goto('/');
	await expect(page.getByText('network validated')).toBeVisible();
	await page
		.getByRole('button', { name: /DuckDB · 20-DB \/ 800-Table Mesh/ })
		.click();

	const compute = page.getByRole('button', { name: 'Compute Plan' });
	await expect(compute).toBeVisible();
	await page.getByRole('button', { name: 'Run Agentic Reasoning' }).click();

	const orchestration = page.getByRole('listitem').filter({ hasText: 'orchestration' });
	await expect(orchestration).toHaveAttribute('data-status', 'done', { timeout: 180_000 });
	await expect(compute).toBeEnabled();
	await expect(page.getByRole('alert')).toHaveCount(0);
	await expect(page.getByText(/table .* is not in the catalog/)).toHaveCount(0);
	await expect(panel(page, 'Plan cost')).toContainText(/Bottleneck/i);
});
