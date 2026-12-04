import { describe, expect, it } from 'vitest';
import { crc32, zipFiles } from '#lib/export/zip';
import { MAX_ZIP_BYTES, readZip } from './zipReader';

const encoder = new TextEncoder();

interface FixtureEntry {
	name: string;
	data: Uint8Array;
	method?: number;
	flags?: number;
	/** Lying is the point: the header size is checked before inflating. */
	declaredSize?: number;
	directory?: boolean;
}

async function deflateRaw(data: Uint8Array): Promise<Uint8Array> {
	const stream = new Blob([data as unknown as BlobPart])
		.stream()
		.pipeThrough(new CompressionStream('deflate-raw'));
	return new Uint8Array(await new Response(stream).arrayBuffer());
}

async function makeZip(entries: FixtureEntry[]): Promise<Uint8Array> {
	const prepared = [];
	for (const entry of entries) {
		const name = entry.directory ? `${entry.name.replace(/\/$/, '')}/` : entry.name;
		const method = entry.method ?? 0;
		prepared.push({
			name: encoder.encode(name),
			payload: method === 8 ? await deflateRaw(entry.data) : entry.data,
			crc: crc32(entry.data),
			method,
			flags: entry.flags ?? 0,
			uncompressed: entry.declaredSize ?? entry.data.length,
			localOffset: 0
		});
	}

	const localSize = prepared.reduce((total, entry) => total + 30 + entry.name.length + entry.payload.length, 0);
	const centralSize = prepared.reduce((total, entry) => total + 46 + entry.name.length, 0);
	const out = new Uint8Array(localSize + centralSize + 22);
	const view = new DataView(out.buffer);
	let offset = 0;

	for (const entry of prepared) {
		const localOffset = offset;
		view.setUint32(offset, 0x04034b50, true);
		view.setUint16(offset + 4, 20, true);
		view.setUint16(offset + 6, entry.flags, true);
		view.setUint16(offset + 8, entry.method, true);
		view.setUint16(offset + 10, 0, true);
		view.setUint16(offset + 12, 0x0021, true);
		view.setUint32(offset + 14, entry.crc, true);
		view.setUint32(offset + 18, entry.payload.length, true);
		view.setUint32(offset + 22, entry.uncompressed, true);
		view.setUint16(offset + 26, entry.name.length, true);
		view.setUint16(offset + 28, 0, true);
		offset += 30;
		out.set(entry.name, offset);
		offset += entry.name.length;
		out.set(entry.payload, offset);
		offset += entry.payload.length;
		entry.localOffset = localOffset;
	}

	const centralStart = offset;
	for (const entry of prepared) {
		view.setUint32(offset, 0x02014b50, true);
		view.setUint16(offset + 4, 20, true);
		view.setUint16(offset + 6, 20, true);
		view.setUint16(offset + 8, entry.flags, true);
		view.setUint16(offset + 10, entry.method, true);
		view.setUint16(offset + 12, 0, true);
		view.setUint16(offset + 14, 0x0021, true);
		view.setUint32(offset + 16, entry.crc, true);
		view.setUint32(offset + 20, entry.payload.length, true);
		view.setUint32(offset + 24, entry.uncompressed, true);
		view.setUint16(offset + 28, entry.name.length, true);
		view.setUint16(offset + 30, 0, true);
		view.setUint16(offset + 32, 0, true);
		view.setUint16(offset + 34, 0, true);
		view.setUint16(offset + 36, 0, true);
		view.setUint32(offset + 38, 0, true);
		view.setUint32(offset + 42, entry.localOffset, true);
		offset += 46;
		out.set(entry.name, offset);
		offset += entry.name.length;
	}

	view.setUint32(offset, 0x06054b50, true);
	view.setUint16(offset + 4, 0, true);
	view.setUint16(offset + 6, 0, true);
	view.setUint16(offset + 8, prepared.length, true);
	view.setUint16(offset + 10, prepared.length, true);
	view.setUint32(offset + 12, offset - centralStart, true);
	view.setUint32(offset + 16, centralStart, true);
	view.setUint16(offset + 20, 0, true);
	return out;
}

describe('readZip', () => {
	it('reads stored entries and skips directories', async () => {
		const blob = zipFiles([
			{ name: 'orders.sql', content: 'CREATE TABLE orders (id INT);' },
			{ name: 'ignored/', content: '' },
			{ name: 'events.csv', content: 'id\n1\n' }
		]);
		const entries = await readZip(blob);

		expect(entries.map((entry) => entry.name)).toEqual(['orders.sql', 'events.csv']);
		expect(entries[0].text).toContain('CREATE TABLE orders');
		expect(entries[1].text).toBe('id\n1\n');
	});

	it('inflates a method-8 (deflate) entry', async () => {
		const text = 'CREATE TABLE events (id BIGINT PRIMARY KEY, kind TEXT);';
		const zip = await makeZip([
			{ name: 'events.sql', data: encoder.encode(text), method: 8 }
		]);
		const entries = await readZip(zip);

		expect(entries).toHaveLength(1);
		expect(entries[0].text).toBe(text);
	});

	it('rejects an encrypted entry', async () => {
		const zip = await makeZip([{ name: 'secret.sql', data: encoder.encode('SELECT 1'), flags: 1 }]);
		await expect(readZip(zip)).rejects.toThrow(/encrypted/);
	});

	it('rejects an entry whose header declares more than the cap', async () => {
		const zip = await makeZip([
			{ name: 'bomb.sql', data: encoder.encode('x'), declaredSize: MAX_ZIP_BYTES + 1 }
		]);
		await expect(readZip(zip)).rejects.toThrow(/limit/);
	});

	it('rejects a stored entry that exceeds the cap while reading', async () => {
		const zip = await makeZip([
			{
				name: 'lying.sql',
				data: new Uint8Array(MAX_ZIP_BYTES + 1),
				// The header claims a harmless size; the payload check must catch it.
				declaredSize: 10
			}
		]);
		await expect(readZip(zip)).rejects.toThrow(/limit/);
	});

	it('rejects an unsupported compression method', async () => {
		const zip = await makeZip([{ name: 'x.sql', data: encoder.encode('SELECT 1'), method: 12 }]);
		await expect(readZip(zip)).rejects.toThrow(/unsupported compression method/);
	});
});
