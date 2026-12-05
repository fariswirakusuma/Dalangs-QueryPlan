import { describe, expect, it } from 'vitest';
import { zipFiles } from '#lib/export/zip';
import {
	declaredDatabases,
	declaredSchemas,
	declaredTableTargets,
	readCatalogFiles,
	stripAttachCredentials
} from './import';

describe('stripAttachCredentials', () => {
	it('removes userinfo and credential query params from ATTACH URIs', () => {
		const sql =
			"ATTACH 'postgresql://admin:s3cret@db.example:5432/app?sslmode=require&password=xyz&token=abc' AS app (TYPE POSTGRES);";
		const stripped = stripAttachCredentials(sql);

		expect(stripped).toBe(
			"ATTACH 'postgresql://db.example:5432/app?sslmode=require' AS app (TYPE POSTGRES);"
		);
		expect(stripped).not.toContain('s3cret');
		expect(stripped).not.toContain('xyz');
		expect(stripped).not.toContain('abc');
	});

	it('leaves a credential-free ATTACH and non-ATTACH text untouched', () => {
		const sql = "ATTACH 'analytics.duckdb' AS analytics (TYPE DUCKDB);\nCREATE TABLE t (id INT);";
		expect(stripAttachCredentials(sql)).toBe(sql);
	});

	it('strips userinfo from a URI without a scheme credential prefix', () => {
		expect(stripAttachCredentials("ATTACH '//user:pass@host/db' AS x")).toBe(
			"ATTACH '//host/db' AS x"
		);
	});
});

describe('declaredDatabases', () => {
	it('reads ATTACH aliases with their TYPE and CREATE DATABASE names', () => {
		const sql = [
			"ATTACH 'analytics.duckdb' AS analytics (TYPE DUCKDB);",
			'CREATE DATABASE oltp_pg;',
			"ATTACH 'mysql://user:pass@host/app' AS app (TYPE MYSQL);"
		].join('\n');

		expect(declaredDatabases(sql)).toEqual([
			{ name: 'analytics', dialect: 'duckdb' },
			{ name: 'oltp_pg', dialect: 'postgres' },
			{ name: 'app', dialect: 'mysql' }
		]);
	});

	it('deduplicates a database declared twice', () => {
		const sql = "ATTACH 'a.duckdb' AS lake;\nCREATE DATABASE lake;";
		expect(declaredDatabases(sql)).toEqual([{ name: 'lake', dialect: 'duckdb' }]);
	});
});

describe('declaredSchemas', () => {
	it('reads db.schema and bare schema names, with IF NOT EXISTS', () => {
		const sql = [
			'CREATE SCHEMA warehouse.public;',
			'CREATE SCHEMA IF NOT EXISTS analytics;',
			'CREATE SCHEMA "audit"."daily" AUTHORIZATION dba;'
		].join('\n');

		expect(declaredSchemas(sql)).toEqual([
			{ database: 'warehouse', schema: 'public' },
			{ schema: 'analytics' },
			{ database: 'audit', schema: 'daily' }
		]);
	});
});

describe('readCatalogFiles', () => {
	it('reads .sql/.csv files and the matching entries of a .zip', async () => {
		const archive = await zipFiles([
			{ name: 'orders.sql', content: 'CREATE TABLE orders (id INT);' },
			{ name: 'notes.txt', content: 'ignored' }
		]);
		const files = [
			new File([await archive.arrayBuffer()], 'bundle.zip'),
			new File(['id\n1\n'], 'events.csv'),
			new File(['ignored'], 'readme.txt')
		];

		const entries = await readCatalogFiles(files);

		expect(entries.map((entry) => entry.name)).toEqual(['orders.sql', 'events.csv']);
		expect(entries[0].content).toContain('CREATE TABLE orders');
	});
});

describe('declaredTableTargets', () => {
	it('maps db.schema.table, schema.table and bare table names', () => {
		const sql = [
			'CREATE TABLE oltp_pg.public.orders (id INT);',
			'CREATE TABLE analytics.events (id INT);',
			'CREATE TABLE things (id INT);'
		].join('\n');

		expect(declaredTableTargets(sql)).toEqual({
			orders: { database: 'oltp_pg', schema: 'public' },
			events: { schema: 'analytics' },
			things: { schema: 'public' }
		});
	});

	it('places a CREATE OR REPLACE TABLE ... AS SELECT under its schema', () => {
		const sql = 'CREATE OR REPLACE TABLE mart.dim_date AS SELECT date_key FROM raw.orders;';
		expect(declaredTableTargets(sql)).toEqual({ dim_date: { schema: 'mart' } });
	});
});
