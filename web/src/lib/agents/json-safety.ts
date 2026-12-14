/** Untrusted documents must not carry keys that can rewrite a prototype. */
export function parseUntrustedJson<T = unknown>(text: string): T {
	// The reviver visits every key at every depth, so a document that spells
	// __proto__ / constructor / prototype fails instead of being assigned.
	return JSON.parse(text, (key, value: unknown) => {
		if (key === '__proto__' || key === 'constructor' || key === 'prototype') {
			throw new Error(`untrusted JSON declares reserved key "${key}"`);
		}
		return value;
	}) as T;
}
