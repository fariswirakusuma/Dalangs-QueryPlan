// Lenient JSON extraction for model-produced tool arguments and answers.
//
// Free models wrap JSON in markdown, add prose, leave trailing commas, or
// double-encode the whole object as a string. The scanner below respects
// strings and escapes, so braces/commas inside SQL or text cannot break it.

const MAX_UNWRAP = 4;

/** Extracts the first balanced JSON object/array from arbitrary text. */
export function extractJsonValue(text: string): string {
	const start = text.search(/[{[]/);
	if (start < 0) return text.trim();
	let depth = 0;
	let inString = false;
	let escaped = false;
	for (let index = start; index < text.length; index++) {
		const char = text[index];
		if (inString) {
			if (escaped) escaped = false;
			else if (char === '\\') escaped = true;
			else if (char === '"') inString = false;
			continue;
		}
		if (char === '"') inString = true;
		else if (char === '{' || char === '[') depth++;
		else if (char === '}' || char === ']') {
			depth--;
			if (depth === 0) return text.slice(start, index + 1);
		}
	}
	return text.slice(start).trim();
}

/** Drops commas that appear immediately before a closing brace/bracket. */
export function stripTrailingCommas(text: string): string {
	let out = '';
	let inString = false;
	let escaped = false;
	for (let index = 0; index < text.length; index++) {
		const char = text[index];
		if (inString) {
			out += char;
			if (escaped) escaped = false;
			else if (char === '\\') escaped = true;
			else if (char === '"') inString = false;
			continue;
		}
		if (char === '"') {
			inString = true;
			out += char;
			continue;
		}
		if (char === ',') {
			let next = index + 1;
			while (next < text.length && /\s/.test(text[next])) next++;
			if (text[next] === '}' || text[next] === ']') continue;
		}
		out += char;
	}
	return out;
}

function stripFences(text: string): string {
	return text
		.trim()
		.replace(/^```(?:json|JSON)?\s*/, '')
		.replace(/\s*```$/, '')
		.trim();
}

/**
 * Parses JSON, unwrapping a value that was stringified more than once. Each
 * iteration still goes through the string-aware fence/prose/trailing-comma
 * cleanup, so `"{\"sql\":\"...\"}"` and fenced variants both resolve.
 */
export function parseJsonLoose(raw: string): unknown {
	let text = raw.trim();
	if (!text) throw new Error('empty JSON');
	for (let depth = 0; depth < MAX_UNWRAP; depth++) {
		text = stripFences(text);
		if (!text) throw new Error('empty JSON');
		let parsed: unknown;
		try {
			// A valid quoted JSON string parses directly; only repair text that
			// is not JSON yet (fences, prose, trailing commas).
			parsed = JSON.parse(text);
		} catch {
			parsed = JSON.parse(stripTrailingCommas(extractJsonValue(text)));
		}
		if (typeof parsed !== 'string') return parsed;
		text = parsed;
	}
	throw new Error('JSON string nested too deeply');
}
