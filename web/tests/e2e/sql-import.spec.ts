import { test, expect, type Page } from '@playwright/test';
import { readFileSync, writeFileSync } from 'node:fs';
import { ready, panel, runPlan } from '../../e2e/support';

// Schema files are copied into the per-test output dir, so the repo stays clean.
const sample = (name: string) =>
	readFileSync(new URL(`../../../samples/${name}`, import.meta.url), 'utf8');

// Uploaded DuckDB star-schema CTAS: the table must land in `mart`, not `public`.
const CTAS = `CREATE SCHEMA IF NOT EXISTS mart;
CREATE OR REPLACE TABLE mart.dim_date AS SELECT date_key, EXTRACT(YEAR FROM date_key)::INTEGER AS year FROM (SELECT CAST(order_date AS DATE) AS date_key FROM raw.orders) d;`;

async function importFiles(page: Page, path: string): Promise<void> {
	const catalog = panel(page, 'Catalog');
	await catalog.getByText('Import or attach schema').click();
	await catalog.getByRole('tab', { name: 'Upload files' }).click();
	await catalog.locator('#catalog-files').setInputFiles(path);
	await catalog.getByRole('button', { name: 'Import files' }).click();
}

test('imports a MySQL schema by file and runs its query', async ({ page }, testInfo) => {
	const schemaPath = testInfo.outputPath('tmp_schema.sql');
	const queryPath = testInfo.outputPath('tmp_query.sql');
	writeFileSync(schemaPath, sample('mysql_restaurant_schema.sql'));
	writeFileSync(queryPath, sample('mysql_restaurant_query.sql'));

	await ready(page);
	await importFiles(page, schemaPath);

	const catalog = panel(page, 'Catalog');
	await expect(catalog.getByRole('button', { name: /\.public\.orders/ }).first()).toBeVisible();
	await expect(catalog.getByRole('button', { name: /\.public\.customer/ }).first()).toBeVisible();
	await expect(catalog.getByRole('status')).toContainText('MySQL (InnoDB)');

	await page.locator('#query-file').setInputFiles(queryPath);
	await expect(page.locator('#sql')).toHaveValue(/FROM orders o/);

	await page.getByRole('button', { name: 'Compute Plan' }).click();
	await expect(page.getByRole('button', { name: 'Stop Run' })).toHaveCount(0);
	await expect(page.getByRole('alert')).toHaveCount(0);
	await expect(panel(page, 'Plan cost')).toContainText(/% cheaper|No change proposed/);
	// The imported stats make the join selective: a real candidate and DDL.
	await expect(panel(page, 'Plan cost')).toContainText('Ranked index candidates');
	await expect(panel(page, 'Plan cost')).toContainText('CREATE INDEX');
	await expect(page.getByTestId('dialect-pill')).toContainText(/MySQL \(InnoDB\)/i);

	// Add to catalog: a same-engine file only adds its new table.
	const mergePath = testInfo.outputPath('tmp_merge.sql');
	writeFileSync(
		mergePath,
		'CREATE TABLE shift_log (id INT NOT NULL AUTO_INCREMENT, PRIMARY KEY (id)) ENGINE=InnoDB;'
	);
	await catalog.getByRole('button', { name: 'Add to catalog' }).click();
	await catalog.locator('#catalog-files').setInputFiles(mergePath);
	await catalog.getByRole('button', { name: 'Import files' }).click();
	await expect(catalog.getByRole('button', { name: /\.public\.shift_log/ }).first()).toBeVisible();
	await expect(catalog.getByRole('button', { name: /\.public\.orders/ }).first()).toBeVisible();

	// A merge of a different engine fails with the actionable reason, not a
	// generic parse failure.
	const ctasPath = testInfo.outputPath('tmp_ctas.sql');
	writeFileSync(ctasPath, CTAS);
	await catalog.locator('#catalog-files').setInputFiles(ctasPath);
	await catalog.getByRole('button', { name: 'Import files' }).click();
	await expect(catalog.getByRole('alert')).toContainText('active catalog is MySQL (InnoDB)');
});

test('places a DuckDB CTAS table under its declared schema', async ({ page }, testInfo) => {
	const path = testInfo.outputPath('tmp_ctas.sql');
	writeFileSync(path, CTAS);

	await ready(page);
	await importFiles(page, path);

	const catalog = panel(page, 'Catalog');
	await expect(catalog.getByRole('status')).toContainText('Imported 1 table');
	await expect(catalog.getByRole('status')).toContainText('DuckDB (columnar)');
	await expect(catalog.getByRole('status')).toContainText('DuckDB (columnar)');
});

test('imports a DuckDB star schema with COUNT(DISTINCT) and computes', async ({ page }, testInfo) => {
	const schemaPath = testInfo.outputPath('tmp_duckdb_star.sql');
	const queryPath = testInfo.outputPath('tmp_duckdb_query.sql');
	writeFileSync(schemaPath, sample('duckdb_star_schema.sql'));
	writeFileSync(queryPath, sample('duckdb_events_query.sql'));

	await ready(page);
	await importFiles(page, schemaPath);

	const catalog = panel(page, 'Catalog');
	await expect(catalog.getByRole('status')).toContainText('Imported 5 tables');
	await expect(catalog.getByRole('status')).toContainText('DuckDB (columnar)');
	await expect(catalog.getByRole('status')).toContainText('DuckDB (columnar)');

	await page.locator('#query-file').setInputFiles(queryPath);
	await expect(page.locator('#sql')).toHaveValue(/COUNT\(DISTINCT f\.order_id\)/);
	await runPlan(page);

	await expect(page.getByRole('alert')).toHaveCount(0);
	await expect(panel(page, 'Plan cost')).toContainText('FULL SCAN OPTIMAL');
});

test('imports a CSV as one table', async ({ page }, testInfo) => {
	const path = testInfo.outputPath('tmp_readings.csv');
	writeFileSync(path, 'device_id,status,value\n1,ok,10\n2,warn,20\n3,ok,30\n');

	await ready(page);
	await importFiles(page, path);

	const catalog = panel(page, 'Catalog');
	await expect(catalog.getByRole('button', { name: /\.public\.tmp_readings/ }).first()).toBeVisible();
	await expect(catalog.getByRole('status')).toContainText('Imported 1 table');
});

test('imports views and ignores manipulation statements', async ({ page }, testInfo) => {
	const path = testInfo.outputPath('tmp_views.sql');
	writeFileSync(
		path,
		`CREATE TABLE base_orders (id INT PRIMARY KEY, status TEXT);
CREATE VIEW v_orders AS SELECT id, status FROM base_orders;
CREATE MATERIALIZED VIEW m_orders AS SELECT id, status FROM base_orders;
UPDATE base_orders SET status = 'PAID' WHERE id = 1;`
	);

	await ready(page);
	await importFiles(page, path);

	const catalog = panel(page, 'Catalog');
	await expect(catalog.getByRole('status')).toContainText('Imported 3 tables');
	await expect(catalog.getByRole('status')).toContainText('ignored');

	await page.locator('#sql').fill('SELECT id FROM v_orders;');
	await runPlan(page);
	await expect(page.getByRole('alert')).toHaveCount(0);
	await expect(panel(page, 'Plan cost')).toContainText('v_orders');
});
