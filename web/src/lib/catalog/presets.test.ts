import { describe, expect, it } from 'vitest';
import { resolveLocalRefs } from '#lib/agents/batchClient';
import { validateAgainst } from '#lib/agents/validator';
import type { CatalogTable } from '#lib/types/catalog';
import batchSchema from '../../../static/schemas/batch-request.schema.json';
import warehouseMesh from '../../../static/presets/warehouse_mesh.json';
import duckdbMesh from '../../../static/presets/duckdb_20db_800tables.json';
import { presetFacts, presetTables, type FederatedPreset } from './presets';

const preset = warehouseMesh as unknown as FederatedPreset & {
	databases: NonNullable<FederatedPreset['databases']>;
};
const tableSchema = resolveLocalRefs(batchSchema.$defs.table, batchSchema);

describe('duckdb_20db_800tables preset', () => {
	const mesh = duckdbMesh as unknown as FederatedPreset;

	it('flattens 20 databases and 800 unique tables from the published tree', () => {
		expect(mesh.databases).toHaveLength(20);
		expect(presetTables(mesh)).toHaveLength(800);
		expect(new Set(presetTables(mesh).map((table) => table.name)).size).toBe(800);
	});

	it('reports the 20-DB / 800-table federation for Quick Launch', () => {
		const facts = presetFacts(mesh);
		expect(facts.badge).toBe('MULTI-DB · DUCKDB FEDERATION');
		expect(facts.databaseCount).toBe(20);
		expect(facts.schemaCount).toBe(20);
		expect(facts.tableCount).toBe(800);
	});
});

describe('warehouse_mesh preset', () => {
	it('is a real three-database federation with the declared dialects', () => {
		expect(preset.databases.map((database) => database.name)).toEqual([
			'oltp_pg',
			'dw_duckdb',
			'parquet_lake'
		]);
		expect(preset.databases.map((database) => database.dialect)).toEqual([
			'postgres',
			'duckdb',
			'duckdb'
		]);
		expect(preset.databases.every((database) => database.schemas.length > 0)).toBe(true);
	});

	it('keeps every table in the published table shape with statistics', () => {
		const tables = preset.databases.flatMap((database) =>
			database.schemas.flatMap((schema) => schema.tables)
		);
		expect(tables.length).toBeGreaterThan(0);

		for (const table of tables) {
			expect(validateAgainst(tableSchema, table)).toEqual([]);
			expect(table.columns.length).toBeGreaterThan(0);
			expect(table.rows).toBeGreaterThan(0);
		}
	});

	it('flattens to the union the session catalog reads, without duplicates', () => {
		const federation = preset.databases.flatMap((database) =>
			database.schemas.flatMap((schema) => schema.tables.map((table) => table.name))
		);
		const flat = (preset.tables as CatalogTable[]).map((table) => table.name);

		expect([...federation].sort()).toEqual([...flat].sort());
		expect(new Set(federation).size).toBe(federation.length);
	});

	it('reports the federation counts and badge for Quick Launch', () => {
		const facts = presetFacts(preset);

		expect(facts.badge).toBe('MULTI-DB · DUCKDB FEDERATION');
		expect(facts.databaseCount).toBe(3);
		expect(facts.schemaCount).toBe(6);
		expect(facts.tableCount).toBe(67);
		expect(facts.summary).toBe(
			'3 DBs (oltp_pg, dw_duckdb, parquet_lake) · 6 schemas · 67 tables'
		);
	});

	it('describes a plain preset as a single Postgres database', () => {
		const facts = presetFacts({
			name: 'ecommerce',
			display_name: 'E-Commerce Scale',
			tables: [
				{
					name: 'orders',
					rows: 5000000,
					pageSize: 8192,
					columns: [{ name: 'id', distinct: 5000000, indexed: true }]
				}
			]
		});

		expect(facts.badge).toBe('SINGLE DB · POSTGRES');
		expect(facts.summary).toBe('1 DB (ecommerce) · 1 schema · 1 table');
	});
});
