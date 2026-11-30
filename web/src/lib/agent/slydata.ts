// sly_data is private context, kept apart from conversation text and denied by
// default across an agent-site boundary.
//
// Two rules are absolute and enforced here rather than trusted to callers:
//   - a field that web/static/dalangs_network.json does not declare cannot be
//     stored at all;
//   - a credential-shaped field is rejected even if a future contract declares
//     it, because user credentials must never leak silently to a peer site.

import type { SlyFieldDefinition } from '#lib/contracts/network';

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
