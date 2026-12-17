import { expect, test } from '@playwright/test';
import { writeFileSync } from 'node:fs';
import { openTab, panel, ready, runPlan } from './support';

// End-to-end coverage of the published app: the contracts load and validate,
// the Wasm module runs in its worker, a plan is projected, a catalog is parsed,
// and the consent gate actually blocks a cross-site call.
//
// Everything here crosses real HTTP against the built image; unit tests already
// cover the runtime in isolation.

test('loads the published network and reports the inference mode', async ({ page }) => {
	await ready(page);
	// The badge mirrors the proxy's /healthz: a configured router yields
	// "inference (router)", otherwise the honest "deterministic (no credential)".
	// Both are valid, so branch on the proxy rather than assuming a credential.
	const configured = await (await page.request.get('http://localhost:9090/healthz')).json().then((b: { upstream?: string }) => b.upstream === 'configured');
	if (configured) await expect(page.getByText('inference (router)')).toBeVisible();
	else await expect(page.getByText('deterministic (no credential)')).toBeVisible();
	// The status readout is flat monospace, not a pill or badge.
	const statusFont = await page
		.locator('.status-readout')
		.evaluate((el) => getComputedStyle(el).fontFamily);
	expect(statusFont).toContain('JetBrains Mono');
	// Named panels, not a total: the workspace owns the primary ones and the
	// telemetry tab adds more that stay mounted, so a count is brittle.
	for (const heading of ['Catalog', 'Query', 'Plan cost', 'Agent loop']) {
		await expect(panel(page, heading)).toBeVisible();
	}

	const catalog = panel(page, 'Catalog');
	// The tree is the primary view: the label is qualified and the node carries
	// the row count the Wasm cost model reads.
	await expect(catalog.getByText('ecommerce.public.orders')).toBeVisible();
	await expect(catalog.getByRole('button', { name: /\.public\.orders/ }).first()).toContainText('5,000,000 rows');
});

test('static deployment fails closed when no inference router answers healthz', async ({ page }) => {
	// A static host (nginx/Vercel) with no router at all: /healthz is the SPA's
	// index.html, not the proxy's JSON. The probe must treat that as "no router"
	// and run deterministically instead of surfacing a raw proxy 500.
	let chatCalls = 0;
	await page.route('**/healthz', (route) =>
		route.fulfill({ status: 200, contentType: 'text/html', body: '<!doctype html><title>app</title>' })
	);
	await page.route('**/api/chat', (route) => {
		chatCalls++;
		return route.fulfill({ status: 500, contentType: 'text/plain', body: 'Internal Error' });
	});

	await ready(page);
	// The probe could not parse JSON, so the honest badge is the no-credential one.
	await expect(page.getByText('deterministic (no credential)')).toBeVisible();

	await page.getByRole('button', { name: 'Run Agentic Reasoning' }).click();
	await expect(page.getByRole('button', { name: 'Stop' })).toHaveCount(0);
	await expect(page.getByRole('button', { name: 'Run Agentic Reasoning' })).toBeEnabled();

	// No raw upstream error leaked into the UI; the run reports its own fallback.
	await expect(page.getByText('Internal Error')).toHaveCount(0);
	await expect(page.getByText(/HTTP 500/)).toHaveCount(0);
	await expect(page.getByText('Deterministic fallback active')).toBeVisible();

	// No credential means no model turn: the router must never be contacted.
	expect(chatCalls).toBe(0);
});

test('exposes one endpoint slot per AI task', async ({ page }) => {
	await ready(page);
	await page.getByRole('button', { name: 'Inference' }).click();

	const dialog = page.getByRole('dialog');
	await expect(dialog).toBeVisible();
	// Three AI tasks, three agents, three slots.
	for (const agent of ['query_orchestrator', 'plan_detector', 'index_projector']) {
		await expect(dialog.getByText(agent, { exact: true })).toBeVisible();
	}

	await dialog.getByRole('button', { name: 'Cancel' }).click();
	await expect(dialog).toHaveCount(0);
});

test('computes the plan in the worker and projects a missing index', async ({ page }) => {
	await ready(page);
	await runPlan(page);

	const plan = panel(page, 'Plan cost');
	await expect(plan).toContainText('99.9% cheaper');
	await expect(plan).toContainText('NestedLoop');
	// The DDL is exported from the Wasm result with dialect-quoted identifiers.
	await expect(plan).toContainText(/CREATE INDEX "?idx_orders_total_cents"?/);
	await expect(plan).toContainText('"filterColumn": "total_cents"');

	await expect(panel(page, 'Agent loop')).toContainText('0 invocations · local Wasm only');
	await expect(page.getByRole('heading', { name: 'Architectural Rationale & Trade-Offs', exact: true })).toHaveCount(0);

	// The panel is contract-driven: a wasm_worker metric with a real value.
	await openTab(page, 'Telemetry');
	const execRow = panel(page, 'Telemetry').getByRole('row', { name: /wasm_exec_duration_ms/ });
	await expect(execRow).toBeVisible();
	await expect(execRow).not.toContainText('—');
});

test('names the detected dialect and honours an explicit override', async ({ page }) => {
	await ready(page);
	await page.locator('#preset').selectOption({ label: 'MySQL InnoDB · Secondary Index Lookup' });

	const pill = page.getByTestId('dialect-pill');
	await expect(pill).toContainText(/DETECTED: MYSQL \(INNODB\)|AUTO · MYSQL CATALOG/);

	await page.locator('#dialect-select').selectOption('sqlite');
	await expect(pill).toContainText('OVERRIDE: SQLITE');
});

test('attaches a database and creates a table from SQL', async ({ page }, testInfo) => {
	await ready(page);
	const catalog = panel(page, 'Catalog');

	// SQL attach: a DB plus one table.
	await catalog.getByRole('button', { name: /Attach DB/ }).click();
	await catalog.getByRole('group', { name: 'Attach mode' }).getByRole('button', { name: 'From SQL' }).click();
	await catalog
		.locator('#attach-sql')
		.fill('CREATE DATABASE staging;\nCREATE TABLE staging.public.audit_log (id INT PRIMARY KEY, note TEXT);');
	await catalog.getByRole('button', { name: 'Attach from SQL' }).click();
	await expect(catalog.getByRole('button', { name: /staging/ }).first()).toBeVisible();
	// The tree is collapsed with two databases; open staging to see its schema/table.
	await catalog.getByRole('button', { name: /staging/ }).first().click();
	await catalog.getByRole('button', { name: /^public/ }).first().click();
	await expect(catalog.getByRole('button', { name: /staging\.public\.audit_log/ }).first()).toBeVisible();

	// DB-only SQL must attach an empty database, not "no tables parsed".
	const dbFile = testInfo.outputPath('cold_store.sql');
	writeFileSync(dbFile, 'CREATE DATABASE cold_store;');
	await catalog.getByRole('button', { name: /Attach DB/ }).click();
	await catalog.getByRole('group', { name: 'Attach mode' }).getByRole('button', { name: 'From SQL' }).click();
	await catalog.locator('#attach-file').setInputFiles(dbFile);
	await expect(catalog.locator('#attach-sql')).toHaveValue('CREATE DATABASE cold_store;');
	await catalog.getByRole('button', { name: 'Attach from SQL' }).click();
	await expect(catalog.getByRole('button', { name: /cold_store/ }).first()).toBeVisible();

	// Add table from SQL under the selected schema.
	await catalog.getByRole('button', { name: /staging/ }).first().click();
	await catalog.getByRole('button', { name: /Add table/ }).first().click();
	await catalog.getByRole('group', { name: 'Add table mode' }).getByRole('button', { name: 'From SQL' }).click();
	const tableFile = testInfo.outputPath('shift_log.sql');
	writeFileSync(tableFile, 'CREATE TABLE staging.public.shift_log (id INT PRIMARY KEY, started_at TIMESTAMP);');
	await catalog.locator('#tree-new-file').setInputFiles(tableFile);
	const sqlField = catalog.locator('#tree-new-sql');
	await expect(sqlField).toHaveValue(/shift_log/);
	await sqlField.locator('xpath=ancestor::form').getByRole('button', { name: 'Add table' }).click();
	// The form closes only when the import result has no error; this is the
	// deterministic success signal, independent of tree expansion or scroll.
	await expect(catalog.locator('#tree-new-sql')).toHaveCount(0);
});

test('plans a manipulation statement without executing it', async ({ page }) => {
	await ready(page);
	await page.locator('#sql').fill("UPDATE orders SET status = 'PAID' WHERE customer_id = 42;");
	await runPlan(page);

	await expect(page.getByRole('alert')).toHaveCount(0);
	const plan = panel(page, 'Plan cost');
	await expect(plan).toContainText('Update');
	await expect(plan).toContainText(/simulated UPDATE/i);
});

test('plans the selected statement of a multi-statement script and batches all of them', async ({ page }) => {
	await ready(page);

	await page.locator('#sql').fill(
		'SELECT o.id FROM orders o WHERE o.id = 918273;\n' +
			'SELECT c.id, c.country FROM customers c WHERE c.id = 4242;'
	);
	const picker = page.locator('#statement-select');
	await expect(picker).toBeVisible();
	await expect(picker.locator('option')).toHaveCount(2);

	await picker.selectOption('1');
	await runPlan(page);

	const plan = panel(page, 'Plan cost');
	await expect(plan).toContainText(/on customers/);
	await expect(panel(page, 'Query')).toContainText('Batch: 2 statement(s)');
});

test('applies a ranked candidate to the catalog and recomputes', async ({ page }) => {
	await ready(page);
	await page.locator('#preset').selectOption({ label: 'MySQL InnoDB · Secondary Index Lookup' });
	await runPlan(page);

	const plan = panel(page, 'Plan cost');
	const row = plan.locator('tr').filter({ hasText: 'CREATE INDEX' }).first();
	await expect(row).toBeVisible();
	const ddl = await row.locator('code').innerText();
	// Identifiers are quoted per dialect (MySQL backticks here); the catalog
	// label is unquoted.
	const name = ddl.match(/CREATE INDEX\s+["`]?([^"`\s]+)["`]?/)?.[1] ?? '';
	expect(name).toContain('idx_order_lines');

	await row.getByRole('button', { name: 'Apply to Catalog' }).click();

	// The confirmation reports the recomputed plan's own costs, and the row
	// keeps the Applied badge instead of offering the same index twice.
	const feedback = plan.getByRole('status');
	await expect(feedback).toContainText(`added ${name} to catalog`);
	const costs = (await feedback.innerText()).match(/cost ([\d,.]+) → ([\d,.]+)/) ?? [];
	expect(Number(costs[1]?.replaceAll(',', ''))).toBeGreaterThan(Number(costs[2]?.replaceAll(',', '')));
	await expect(plan.getByText('Applied')).toBeVisible();
	// The recomputed baseline already contains the applied index, so the panel
	// reports no further change; the feedback above carries the real drop.
	await expect(plan).toContainText(/% cheaper|No change proposed/);
});

test('downloads the bundle as a zip from the six-item export menu', async ({ page }) => {
	await ready(page);
	await runPlan(page);

	await page.getByRole('button', { name: 'Export SQL & Audit Bundle' }).click();
	const menu = page.getByRole('menu', { name: 'Export options' });
	await expect(menu.getByRole('menuitem')).toHaveCount(6);
	for (const label of [
		'Bundle (.zip)',
		'Separate files',
		'migration_up.sql',
		'migration_down.sql',
		'audit_receipt.json',
		'schema.sql'
	]) {
		await expect(menu.getByRole('menuitem', { name: label })).toBeVisible();
	}

	const [download] = await Promise.all([
		page.waitForEvent('download'),
		menu.getByRole('menuitem', { name: 'Bundle (.zip)' }).click()
	]);
	expect(download.suggestedFilename()).toMatch(/\.zip$/);
	await expect(menu).toHaveCount(0);
});

test('runs the agentic optimizer with 3 agents and shows rationale', async ({ page }) => {
	// A real provider is slower than the deterministic path; the default 15s
	// expect timeout is for local Wasm, not for three model turns. A slow free
	// model can spend a full 120s turn cap and still finish the run.
	test.setTimeout(360_000);
	await ready(page);
	await page.getByRole('button', { name: 'Run Agentic Reasoning' }).click();
	await expect(page.getByRole('button', { name: 'Stop' })).toHaveCount(0, { timeout: 300_000 });
	await expect(page.getByRole('button', { name: 'Run Agentic Reasoning' })).toBeEnabled();

	await expect(panel(page, 'Agent loop')).toContainText('3 invocations');
	// Each agent reports its ordered trail, not just a verdict.
	await expect(panel(page, 'Agent loop')).toContainText('Detailed trace');
	await expect(page.getByRole('heading', { name: 'Architectural Rationale & Trade-Offs', exact: true })).toBeVisible();
});

test('every preset example query runs against its own catalog', async ({ page }) => {
	await ready(page);

	for (const preset of [
		'E-Commerce Scale',
		'PostgreSQL · Selective OLTP Join',
		'MySQL InnoDB · Secondary Index Lookup',
		'DuckDB · Star Schema Aggregation',
		'SQLite · Write-Heavy Telemetry',
		'SQL Server · Non-SARGable Filter',
		'PostgreSQL · Point Lookup',
		'Warehouse Mesh'
	]) {
		await page.locator('#preset').selectOption({ label: preset });
		await runPlan(page);
		await expect(page.getByRole('alert')).toHaveCount(0);
		await expect(panel(page, 'Plan cost')).toContainText(/% cheaper|No change proposed|Rewrite recommended/);
		if (preset === 'SQLite · Write-Heavy Telemetry') {
			await expect(panel(page, 'Plan cost')).toContainText('No change proposed');
			await expect(panel(page, 'Plan cost')).toContainText('WRITE AMPLIFICATION');
			await expect(panel(page, 'Plan cost')).toContainText('Current plan');
		}
	}
});

test('parsing a catalog replaces the query with one that fits it', async ({ page }) => {
	await ready(page);

	// The sample DDL creates "events"; the example query must follow the catalog
	// instead of still asking for the e-commerce tables.
	await page.getByText('Import or attach schema').click();
	await page.getByRole('button', { name: 'Use sample' }).click();
	await page.getByRole('button', { name: 'Import catalog' }).click();
	await expect(panel(page, 'Catalog')).toContainText('events');
	await expect(page.locator('#sql')).toHaveValue('SELECT * FROM events');

	await runPlan(page);
	await expect(page.getByRole('alert')).toHaveCount(0);
});

test('parses DDL into the catalog inside the worker', async ({ page }) => {
	await ready(page);

	await page.getByText('Import or attach schema').click();
	await page.locator('#source').fill(
		'CREATE TABLE events (id BIGINT PRIMARY KEY, visitor_id BIGINT NOT NULL, kind TEXT NOT NULL);'
	);
	await page.getByRole('button', { name: 'Import catalog' }).click();

	const catalog = panel(page, 'Catalog');
	// Preset becomes a custom draft, so assert the qualified suffix rather than
	// the database segment: the table survived the parse and orders did not.
	await expect(catalog.getByRole('button', { name: /\.public\.events/ }).first()).toBeVisible();
	await expect(catalog).not.toContainText('orders');
});

test('refuses the cross-site peer call when consent is denied', async ({ page }) => {
	await ready(page);
	await runPlan(page);
	// The published manifest advertises no default peer, so the visitor names
	// the second origin explicitly. The local peer server runs on 3031.
	await page.locator('#peer-url').fill('http://localhost:3031/dba_policy');
	await page.getByRole('button', { name: 'Consult Peer Agent' }).click();

	// The dialog must name the exact target and the fields that would travel.
	const dialog = page.getByRole('alertdialog');
	await expect(dialog).toBeVisible();
	await expect(dialog).toContainText('localhost:3031/agent-manifest.json');
	// Destination-scoped sly_data: an undeclared peer matches no allow rule, so
	// the dialog says deny-by-default instead of listing fields that travel.
	await expect(dialog).toContainText('deny by default');

	await dialog.getByRole('button', { name: 'Deny' }).click();

	await expect(dialog).toHaveCount(0);
	await expect(panel(page, 'Query')).toContainText('peer · refused');

	await openTab(page, 'Telemetry');
	const consentRow = panel(page, 'Telemetry').getByRole('row', { name: /consent_decision/ });
	await expect(consentRow).toContainText('denied');
});

test('fails closed on an invalid MCP endpoint before any consent or contact', async ({ page }) => {
	await ready(page);
	await page.getByRole('button', { name: 'MCP' }).click();

	const dialog = page.getByRole('dialog', { name: 'Discover MCP service' });
	await expect(dialog).toBeVisible();

	// Plaintext remote endpoint: rejected locally, nothing is contacted.
	await dialog.locator('#mcp-url').fill('http://tools.example/mcp');
	await dialog.getByRole('button', { name: 'Allow & discover' }).click();
	await expect(dialog.getByRole('alert')).toContainText('Fail-closed');
	await expect(dialog.getByRole('alert')).toContainText('HTTPS');

	// A denied request is reported and stays fail-closed.
	await dialog.locator('#mcp-url').fill('https://tools.example/mcp');
	await dialog.getByRole('button', { name: 'Deny' }).click();
	await expect(dialog.getByRole('status')).toContainText('denied');
});

test('reports an out-of-catalog query with a source position', async ({ page }) => {
	await ready(page);

	await page.locator('#sql').fill('SELECT * FROM warehouses WHERE id = 1');
	await runPlan(page);

	const alert = page.getByRole('alert').filter({ hasText: 'catalog' });
	await expect(alert).toBeVisible();
	await expect(alert).toContainText('line 1, column');
	await expect(panel(page, 'Plan cost')).toContainText('Run a query');
});
