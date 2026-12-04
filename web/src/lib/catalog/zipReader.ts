// Zero-dependency ZIP reader for catalog imports. It reads the central
// directory with DataView and supports method 0 (store) and method 8 (deflate
// through DecompressionStream). A 5 MB total decompressed cap is checked from
// the header before inflating and again while the stream is read, so an archive
// cannot inflate a bomb in the tab. Encrypted entries fail closed.

export const MAX_ZIP_BYTES = 5 * 1024 * 1024;

export interface ZipEntry {
	name: string;
	bytes: Uint8Array;
	text: string;
}

const EOCD = 0x06054b50;
const CENTRAL = 0x02014b50;
const LOCAL = 0x04034b50;
const ZIP64 = 0xffffffff;

export async function readZip(input: ArrayBuffer | Uint8Array | Blob): Promise<ZipEntry[]> {
	const bytes =
		input instanceof Blob
			? new Uint8Array(await input.arrayBuffer())
			: input instanceof Uint8Array
				? input
				: new Uint8Array(input);
	const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
	const eocd = findEndOfCentralDirectory(view);
	if (eocd < 0) throw new Error('zip: end of central directory not found');

	if (view.getUint16(eocd + 4, true) !== 0 || view.getUint16(eocd + 6, true) !== 0) {
		throw new Error('zip: multi-disk archives are not supported');
	}
	const count = view.getUint16(eocd + 10, true);
	let offset = view.getUint32(eocd + 16, true);

	const decoder = new TextDecoder();
	const entries: ZipEntry[] = [];
	let total = 0;

	for (let index = 0; index < count; index++) {
		if (offset + 46 > bytes.length || view.getUint32(offset, true) !== CENTRAL) {
			throw new Error('zip: corrupt central directory');
		}
		const flags = view.getUint16(offset + 8, true);
		const method = view.getUint16(offset + 10, true);
		const compressed = view.getUint32(offset + 20, true);
		const uncompressed = view.getUint32(offset + 24, true);
		const nameLength = view.getUint16(offset + 28, true);
		const extraLength = view.getUint16(offset + 30, true);
		const commentLength = view.getUint16(offset + 32, true);
		const localOffset = view.getUint32(offset + 42, true);

		if (compressed === ZIP64 || uncompressed === ZIP64 || localOffset === ZIP64) {
			throw new Error('zip: ZIP64 archives are not supported');
		}
		if (flags & 0x1) throw new Error('zip: encrypted entries are not supported');

		const name = decoder.decode(bytes.subarray(offset + 46, offset + 46 + nameLength));
		offset += 46 + nameLength + extraLength + commentLength;

		if (name.endsWith('/')) continue;

		// Header check first: never start an inflate for an entry that cannot fit.
		total += uncompressed;
		if (total > MAX_ZIP_BYTES) {
			throw new Error(`zip: archive expands beyond the ${MAX_ZIP_BYTES}-byte limit`);
		}

		if (localOffset + 30 > bytes.length || view.getUint32(localOffset, true) !== LOCAL) {
			throw new Error('zip: corrupt local file header');
		}
		const localNameLength = view.getUint16(localOffset + 26, true);
		const localExtraLength = view.getUint16(localOffset + 28, true);
		const start = localOffset + 30 + localNameLength + localExtraLength;
		if (start + compressed > bytes.length) throw new Error('zip: truncated entry data');

		const data = await inflate(bytes.subarray(start, start + compressed), method);
		entries.push({ name, bytes: data, text: decoder.decode(data) });
	}

	return entries;
}

function findEndOfCentralDirectory(view: DataView): number {
	const last = view.byteLength - 22;
	const first = Math.max(0, last - 0xffff);
	for (let offset = last; offset >= first; offset--) {
		if (view.getUint32(offset, true) === EOCD) return offset;
	}
	return -1;
}

async function inflate(raw: Uint8Array, method: number): Promise<Uint8Array> {
	if (method === 0) {
		if (raw.length > MAX_ZIP_BYTES) {
			throw new Error(`zip: archive expands beyond the ${MAX_ZIP_BYTES}-byte limit`);
		}
		return raw.slice();
	}
	if (method !== 8) throw new Error(`zip: unsupported compression method ${method}`);

	let stream: ReadableStream<Uint8Array>;
	try {
		stream = new Blob([raw as unknown as BlobPart])
			.stream()
			.pipeThrough(new DecompressionStream('deflate-raw'));
	} catch {
		throw new Error('zip: this browser cannot inflate deflate entries');
	}

	const reader = stream.getReader();
	const chunks: Uint8Array[] = [];
	let total = 0;
	try {
		for (;;) {
			const { done, value } = await reader.read();
			if (done) break;
			total += value.length;
			// Second check: the header can lie, so the stream is capped too.
			if (total > MAX_ZIP_BYTES) {
				await reader.cancel();
				throw new Error(`zip: archive expands beyond the ${MAX_ZIP_BYTES}-byte limit`);
			}
			chunks.push(value);
		}
	} finally {
		reader.releaseLock();
	}

	const out = new Uint8Array(total);
	let offset = 0;
	for (const chunk of chunks) {
		out.set(chunk, offset);
		offset += chunk.length;
	}
	return out;
}
