import { describe, expect, it } from 'vitest';
import { flattenCatalog, parseExplainPayload, parseIntrospectPayload } from './catalog';

describe('mcp catalog parsing', () => {
	it('keeps only catalog statistics and drops row-shaped fields', () => {
		const parsed = parseIntrospectPayload(
			JSON.stringify({
				databases: [
					{
						name: 'oltp_pg',
						dialect: 'postgres',
						secret: 'ignored',
						schemas: [
							{
								name: 'public',
								tables: [
									{
										name: 'orders',
										rows: 10,
										pageSize: 8192,
										sample_rows: [{ id: 1 }],
										columns: [{ name: 'id', distinct: 10, indexed: true, note: 'drop me' }]
									}
								]
							}
						]
					}
				]
			})
		);
		expect(parsed).toEqual({
			databases: [
				{
					name: 'oltp_pg',
					dialect: 'postgres',
					schemas: [
						{
							name: 'public',
							tables: [
								{
									name: 'orders',
									rows: 10,
									pageSize: 8192,
									columns: [{ name: 'id', distinct: 10, indexed: true }]
								}
							]
						}
					]
				}
			]
		});
	});

	it('accepts a flat table list as one default schema', () => {
		const parsed = parseIntrospectPayload(
			JSON.stringify({ name: 'warehouse', tables: [{ name: 't', rows: 1, columns: [{ name: 'c' }] }] })
		);
		expect('error' in parsed).toBe(false);
		if ('error' in parsed) return;
		expect(parsed.databases[0].schemas[0].name).toBe('public');
	});

	it('fails closed when no table metadata is returned', () => {
		expect(parseIntrospectPayload(JSON.stringify({ databases: [] }))).toMatchObject({
			error: expect.stringContaining('no catalog metadata')
		});
	});

	it('flattens 3-level databases and avoids duplicate table names', () => {
		const catalog = flattenCatalog([
			{
				name: 'a',
				schemas: [
					{ name: 's1', tables: [{ name: 't', rows: 1, columns: [{ name: 'c' }] }] },
					{ name: 's2', tables: [{ name: 't', rows: 2, columns: [{ name: 'c' }] }] }
				]
			}
		]);
		expect(catalog.tables.map((table) => table.name)).toEqual(['t', 's2.t']);
	});

	it('keeps explain metadata and strips row payloads', () => {
		const parsed = parseExplainPayload(
			JSON.stringify({
				plan: { node_type: 'Seq Scan', total_cost: 20 },
				cost_before: 100,
				rows_data: [{ secret: 'row' }]
			})
		);
		expect('error' in parsed).toBe(false);
		if ('error' in parsed) return;
		expect(parsed.plan).toMatchObject({ cost_before: 100, plan: { node_type: 'Seq Scan', total_cost: 20 } });
		expect(JSON.stringify(parsed)).not.toContain('row');
	});
});
