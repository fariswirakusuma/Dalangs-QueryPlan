// sly_data is private context, kept apart from conversation text and denied by
// default across an agent-site boundary.
//
// Two rules are absolute and enforced here rather than trusted to callers:
//   - a field that web/static/dalangs_network.json does not declare cannot be
//     stored at all;
//   - a credential-shaped field is rejected even if a future contract declares
//     it, because user credentials must never leak silently to a peer site.

import type { SlyFieldDefinition } from '#lib/types/agent';

const CREDENTIAL = /(key|token|secret|password|credential|authorization|bearer)/i;

export class SlyData {
	#fields = new Map<string, SlyFieldDefinition['scope']>();
	#values = new Map<string, unknown>();
	#rejected = 0;

	constructor(fields: SlyFieldDefinition[]) {
		for (const field of fields) this.#fields.set(field.name, field.scope);
	}

	static fromNetwork(fields: SlyFieldDefinition[]): SlyData {
		return new SlyData(fields);
	}

	put(name: string, value: unknown): void {
		if (CREDENTIAL.test(name) || looksLikeSecret(value)) {
			this.#rejected++;
			throw new Error(`sly_data refuses credential-shaped field "${name}"`);
		}
		if (!this.#fields.has(name)) {
			this.#rejected++;
			throw new Error(`sly_data field "${name}" is not declared by the network`);
		}
		this.#values.set(name, value);
	}

	get(name: string): unknown {
		return this.#values.get(name);
	}

	/**
	 * Fields a peer may receive. Deny by default: local_only never crosses, and
	 * anything declared for another target is withheld instead of downgraded.
	 */
	exportForPeer(): { data: Record<string, unknown>; filtered: number } {
		const data: Record<string, unknown> = {};
		let filtered = 0;
		for (const [name, value] of this.#values) {
			const scope = this.#fields.get(name);
			if (scope === 'peer_allowed') data[name] = value;
			else filtered++;
		}
		return { data, filtered };
	}

	get rejectedCount(): number {
		return this.#rejected;
	}
}

function looksLikeSecret(value: unknown): boolean {
	if (typeof value !== 'string') return false;
	// A raw provider key pasted into a private field would otherwise travel.
	return /^(sk|pk|ghp|xox[baprs])[-_]/i.test(value.trim());
}

/**
 * Inbound counterpart of exportForPeer: a peer answer may carry at most the
 * private fields this network allows for that destination. Declared field names
 * at the top level are stripped too, so a peer cannot smuggle `catalog_stats`
 * back in through the response body. The input is never mutated.
 */
export function stripInboundSlyData(
	body: unknown,
	allowed: readonly string[],
	declared: readonly string[]
): unknown {
	if (typeof body !== 'object' || body === null || Array.isArray(body)) return body;
	const clone = structuredClone(body) as Record<string, unknown>;
	const allow = new Set(allowed);
	if (typeof clone.sly_data === 'object' && clone.sly_data !== null && !Array.isArray(clone.sly_data)) {
		clone.sly_data = Object.fromEntries(
			Object.entries(clone.sly_data as Record<string, unknown>).filter(([name]) => allow.has(name))
		);
	}
	for (const name of declared) {
		if (!allow.has(name)) delete clone[name];
	}
	return clone;
}

/**
 * Destination-scoped credential channel for MCP endpoints.
 *
 * `SlyData` deliberately refuses credential-shaped fields, and BYOK keys live in
 * the active tab's memory only (never localStorage). An MCP token is different:
 * the profile allows it in sly_data only when it is keyed to the exact
 * destination endpoint. There is no `exportForPeer`, no iteration over values,
 * and `toJSON` yields `{}`, so the secret cannot reach a peer payload, the LLM
 * router, telemetry, or a log.
 */
export class SlyCredentialStore {
	#secrets = new Map<string, string>();

	/** Stores a token under the exact validated endpoint, never its origin. */
	set(endpoint: string, secret: string): void {
		const key = exactEndpoint(endpoint);
		const value = secret.trim();
		if (value === '') this.#secrets.delete(key);
		else this.#secrets.set(key, value);
	}

	get(endpoint: string): string | undefined {
		try {
			return this.#secrets.get(exactEndpoint(endpoint));
		} catch {
			return undefined;
		}
	}

	delete(endpoint: string): void {
		try {
			this.#secrets.delete(exactEndpoint(endpoint));
		} catch {
			// An invalid endpoint was never stored.
		}
	}

	clear(): void {
		this.#secrets.clear();
	}

	/** Never let JSON.stringify serialise a token. */
	toJSON(): Record<string, never> {
		return {};
	}
}

function exactEndpoint(raw: string): string {
	const url = new URL(raw.trim());
	if (url.username !== '' || url.password !== '') throw new Error('destination must not embed credentials');
	return url.toString();
}
