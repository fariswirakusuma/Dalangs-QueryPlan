import { test, expect } from '@playwright/test';
import { panel, runPlan } from '../../e2e/support';

/** The four rewrite verdicts the Wasm classifier must surface, in statement order. */
const VERDICTS = [
	'CORRELATED SUBQUERY',
	'REDUNDANT JOIN',
	'REPEATED SUBQUERY SCAN',
	'UNGUARDED UPSERT'
];

/** The deterministic SQL rewrite each statement must show. */
const REWRITTEN = [
	'LEFT JOIN (SELECT',
	'JOIN order_items',
	'AS MATERIALIZED',
	'IS DISTINCT FROM EXCLUDED'
];

test('surfaces all four PostgreSQL antipattern rewrites with a visible verdict', async ({ page }) => {
	await page.goto('/');
	await expect(page.getByText('network validated')).toBeVisible();

	// The Quick Launch card names the preset, its badge, and every rewrite the
	// batch is expected to report.
	const card = page.getByRole('button', { name: /PostgreSQL · Antipattern Rewrites/ });
	await expect(card).toBeVisible();
	for (const text of ['REWRITE · POSTGRES', 'CORRELATED SUBQUERY', 'REDUNDANT JOIN', 'UNGUARDED UPSERT']) {
		await expect(card).toContainText(text);
	}

	// One click loads the catalog and the 4-statement batch, then opens the workbench.
	await card.click();
	await expect(page.getByRole('tab', { name: 'Query & Batch Workbench' })).toHaveAttribute(
		'aria-selected',
		'true'
	);

	const select = page.locator('#statement-select');
	await expect(select.locator('option')).toHaveCount(4);

	const sql = page.locator('#sql');
	await expect(sql).toHaveValue(/CORRELATED_SUBQUERY/);
	await expect(sql).toHaveValue(/REDUNDANT_JOIN/);
	await expect(sql).toHaveValue(/REPEATED_SUBQUERY_SCAN/);
	await expect(sql).toHaveValue(/ON CONFLICT \(order_item_id\) DO UPDATE/);

	// The whole script is grounded as a batch; the selected statement is planned.
	await runPlan(page);
	await expect(page.getByRole('alert')).toHaveCount(0);
	await expect(page.getByText(/Batch:\s*4 statement\(s\)/)).toBeVisible();

	const cost = panel(page, 'Plan cost');
	for (const [index, verdict] of VERDICTS.entries()) {
		await select.selectOption(String(index));
		await runPlan(page);

		// "BOTTLENECK · <LABEL>" is the visible heading the rewrite must report;
		// "already optimal" would mean the classifier missed it.
		await expect(cost.getByRole('heading', { name: `BOTTLENECK · ${verdict}` })).toBeVisible();
		await expect(cost).not.toContainText(/already optimal/i);

		// Compute Plan renders both deterministic drafts, with no agent turn.
		await expect(cost.getByRole('heading', { name: 'Rewrite options' })).toBeVisible();
		await expect(cost.locator('.rewrite-option.safe')).toContainText('SAFE');
		await expect(cost.locator('.rewrite-option.advanced')).toContainText('ADVANCED');
		await expect(cost).toContainText(REWRITTEN[index]);
		await expect(cost).toContainText('safe:');
		await expect(cost).toContainText('advanced:');

		if (index < VERDICTS.length - 1) {
			// Every SELECT has a cheaper projected plan, not just a note.
			await expect(cost).toContainText('cheaper');
		} else {
			// The upsert cannot be costed lower; it still needs a guard.
			await expect(cost).toContainText('Rewrite recommended');
		}
	}

	// The batch summaries carry the uppercase kinds, proving the raw PlanSummary
	// payload agrees with the four visible verdicts.
	await cost.getByText('Inspect raw PlanSummary JSON').click();
	const raw = cost.locator('details pre');
	for (const kind of ['CORRELATED_SUBQUERY', 'REDUNDANT_JOIN', 'REPEATED_SUBQUERY_SCAN', 'UNGUARDED_UPSERT']) {
		await expect(raw).toContainText(kind);
	}
});
