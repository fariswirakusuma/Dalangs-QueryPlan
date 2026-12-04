import { describe, expect, it } from 'vitest';
import { archiveFiles, buildExportBundle, bundleFiles } from './bundle';
import { buildSchemaSql } from './schema';
import { crc32, zipFiles } from './zip';

interface ParsedEntry {
	name: string;
	crc: number;
	size: number;
	offset: number;
}

/** Minimal local reader: EOCD, then each central-directory record. */
async function parseZip(blob: Blob): Promise<{ entries: ParsedEntry[]; bytes: Uint8Array }> {
	const bytes = new Uint8Array(await blob.arrayBuffer());
	const view = new DataView(bytes.buffer);
	const eocd = bytes.length - 22;
	expect(view.getUint32(eocd, true)).toBe(0x06054b50);
	const count = view.getUint16(eocd + 10, true);
	const centralSize = view.getUint32(eocd + 12, true);
	const centralOffset = view.getUint32(eocd + 16, true);
	expect(centralOffset + centralSize).toBe(eocd);

	const decoder = new TextDecoder();
	const entries: ParsedEntry[] = [];
	let offset = centralOffset;
	for (let i = 0; i < count; i++) {
		expect(view.getUint32(offset, true)).toBe(0x02014b50);
		expect(view.getUint16(offset + 10, true)).toBe(0); // method 0: store
		const crc = view.getUint32(offset + 16, true);
		const size = view.getUint32(offset + 24, true);
		const nameLength = view.getUint16(offset + 28, true);
		const extraLength = view.getUint16(offset + 30, true);
		const commentLength = view.getUint16(offset + 32, true);
		const localOffset = view.getUint32(offset + 42, true);
		const name = decoder.decode(bytes.subarray(offset + 46, offset + 46 + nameLength));
		entries.push({ name, crc, size, offset: localOffset });
		offset += 46 + nameLength + extraLength + commentLength;
	}
	return { entries, bytes };
}

describe('zipFiles', () => {
	it('round-trips the four-file export archive with matching names, order, sizes and CRC32', async () => {
		const generatedAt = '2026-01-01T00:00:00.000Z';
		const schema = {
			name: 'schema.sql',
			content: buildSchemaSql({
				catalog: {
					tables: [{ name: 'orders', rows: 1, columns: [{ name: 'id', type: 'integer' }] }]
				},
				databaseName: 'ecommerce',
				dialect: 'postgres',
				generatedAt
			})
		};
		const files = archiveFiles(bundleFiles(buildExportBundle({ generatedAt })), schema);
		expect(files.map((file) => file.name)).toEqual([
			'migration_up.sql',
			'migration_down.sql',
			'audit_receipt.json',
			'schema.sql'
		]);

		const blob = zipFiles(files);
		expect(blob.type).toBe('application/zip');
		const { entries, bytes } = await parseZip(blob);

		expect(entries.map((entry) => entry.name)).toEqual(files.map((file) => file.name));
		for (const [index, file] of files.entries()) {
			const entry = entries[index];
			const data = new TextEncoder().encode(file.content);
			expect(entry.size).toBe(data.length);
			expect(entry.crc).toBe(crc32(data));
			expect(bytes.subarray(entry.offset, entry.offset + 4)).toEqual(new Uint8Array([0x50, 0x4b, 0x03, 0x04]));
			const nameLength = file.name.length;
			const stored = bytes.subarray(
				entry.offset + 30 + nameLength,
				entry.offset + 30 + nameLength + data.length
			);
			expect(new TextDecoder().decode(stored)).toBe(file.content);
		}
	});

	it('writes an empty archive with the EOCD signature only', async () => {
		const { entries, bytes } = await parseZip(zipFiles([]));
		expect(entries).toHaveLength(0);
		expect(bytes).toHaveLength(22);
	});

	it('matches the known CRC32 of "hello"', () => {
		expect(crc32(new TextEncoder().encode('hello'))).toBe(0x3610a686);
		expect(crc32(new Uint8Array())).toBe(0);
	});
});
