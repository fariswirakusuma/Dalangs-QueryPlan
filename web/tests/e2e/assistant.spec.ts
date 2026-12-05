import { expect, test } from '@playwright/test';
import { ready } from '../../e2e/support';

// A catalog-grounded assistant reply over a mocked BYOK endpoint. The key is
// synthetic; the route answers the same SSE shape the real client expects.
const KEY = 'sk-test-assistant-dummy';
const ENDPOINT = '/mock-assistant';
const SSE = `data: {"choices":[{"delta":{"content":"Here is a testing query:\\n\\n\`\`\`sql\\nSELECT id, customer_id FROM orders WHERE customer_id = 42;\\n\`\`\`\\n"}}]}

data: [DONE]

`;

test('SQL Assistant answers with catalog SQL and loads it into the editor', async ({ page }) => {
	const bodies: string[] = [];
	await page.route(`**${ENDPOINT}`, async (route) => {
		bodies.push(route.request().postData() ?? '');
		await route.fulfill({ status: 200, contentType: 'text/event-stream', body: SSE });
	});

	await ready(page);

	// The assistant reuses the active inference slot, exactly like the agent loop.
	await page.getByRole('button', { name: 'Inference' }).click();
	const dialog = page.getByRole('dialog');
	await dialog.getByRole('radio', { name: 'BYOK' }).check();
	await dialog.locator('#byok-endpoint').fill(ENDPOINT);
	await dialog.locator('#byok-key').fill(KEY);
	await dialog.getByRole('button', { name: 'Save' }).click();
	await expect(page.getByText('inference · byok')).toBeVisible();

	await page.locator('details.assistant summary').click();
	await page.getByRole('textbox', { name: 'Ask the SQL assistant' }).fill('Buat query testing untuk catalog ini');
	await page.getByRole('button', { name: 'Send' }).click();

	await expect(page.getByText(/customer_id = 42/)).toBeVisible();
	expect(bodies.join('\n')).not.toContain(KEY);
	await page.getByRole('button', { name: 'Load into SQL Editor' }).first().click();
	await expect(page.locator('#sql')).toHaveValue(/customer_id = 42/);
});
