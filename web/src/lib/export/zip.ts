// Minimal store-only ZIP writer (method 0) with CRC32.
//
// One download instead of three, which browsers block after the first. No
// compression, so an audit bundle is inspectable with any unzip tool and the
// writer stays dependency-free.

export interface ExportFile {
	name: string;
	content: string;
}

const CRC_TABLE = (() => {
	const table = new Uint32Array(256);
	for (let n = 0; n < 256; n++) {
		let c = n;
		for (let bit = 0; bit < 8; bit++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
		table[n] = c >>> 0;
	}
	return table;
})();

export function crc32(data: Uint8Array): number {
	let crc = 0xffffffff;
	for (const byte of data) crc = CRC_TABLE[(crc ^ byte) & 0xff] ^ (crc >>> 8);
	return (crc ^ 0xffffffff) >>> 0;
}

// 1980-01-01 00:00, the DOS epoch: a fixed stamp keeps the archive reproducible.
const DOS_TIME = 0;
const DOS_DATE = 0x0021;
const UTF8_FLAG = 0x0800;

export function zipFiles(files: ExportFile[]): Blob {
	const encoder = new TextEncoder();
	const entries = files.map((file) => {
		const name = encoder.encode(file.name);
		const data = encoder.encode(file.content);
		return { name, data, crc: crc32(data), offset: 0 };
	});

	const localSize = entries.reduce((total, entry) => total + 30 + entry.name.length + entry.data.length, 0);
	const centralSize = entries.reduce((total, entry) => total + 46 + entry.name.length, 0);
	const out = new Uint8Array(localSize + centralSize + 22);
	const view = new DataView(out.buffer);
	let offset = 0;

	for (const entry of entries) {
		entry.offset = offset;
		view.setUint32(offset, 0x04034b50, true); // local file header
		view.setUint16(offset + 4, 20, true); // version needed
		view.setUint16(offset + 6, UTF8_FLAG, true);
		view.setUint16(offset + 8, 0, true); // store
		view.setUint16(offset + 10, DOS_TIME, true);
		view.setUint16(offset + 12, DOS_DATE, true);
		view.setUint32(offset + 14, entry.crc, true);
		view.setUint32(offset + 18, entry.data.length, true);
		view.setUint32(offset + 22, entry.data.length, true);
		view.setUint16(offset + 26, entry.name.length, true);
		view.setUint16(offset + 28, 0, true); // extra
		offset += 30;
		out.set(entry.name, offset);
		offset += entry.name.length;
		out.set(entry.data, offset);
		offset += entry.data.length;
	}

	const centralStart = offset;
	for (const entry of entries) {
		view.setUint32(offset, 0x02014b50, true); // central directory header
		view.setUint16(offset + 4, 20, true); // version made by
		view.setUint16(offset + 6, 20, true); // version needed
		view.setUint16(offset + 8, UTF8_FLAG, true);
		view.setUint16(offset + 10, 0, true);
		view.setUint16(offset + 12, DOS_TIME, true);
		view.setUint16(offset + 14, DOS_DATE, true);
		view.setUint32(offset + 16, entry.crc, true);
		view.setUint32(offset + 20, entry.data.length, true);
		view.setUint32(offset + 24, entry.data.length, true);
		view.setUint16(offset + 28, entry.name.length, true);
		view.setUint16(offset + 30, 0, true); // extra
		view.setUint16(offset + 32, 0, true); // comment
		view.setUint16(offset + 34, 0, true); // disk
		view.setUint16(offset + 36, 0, true); // internal attributes
		view.setUint32(offset + 38, 0, true); // external attributes
		view.setUint32(offset + 42, entry.offset, true);
		offset += 46;
		out.set(entry.name, offset);
		offset += entry.name.length;
	}

	const centralBytes = offset - centralStart;
	view.setUint32(offset, 0x06054b50, true); // end of central directory
	view.setUint16(offset + 4, 0, true); // disk
	view.setUint16(offset + 6, 0, true); // central directory disk
	view.setUint16(offset + 8, entries.length, true);
	view.setUint16(offset + 10, entries.length, true);
	view.setUint32(offset + 12, centralBytes, true);
	view.setUint32(offset + 16, centralStart, true);
	view.setUint16(offset + 20, 0, true); // comment length

	return new Blob([out], { type: 'application/zip' });
}
