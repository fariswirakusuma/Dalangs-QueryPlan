// Schema-aware coercion between "what a model wrote" and "what the contract
// asks for". Every provider formats JSON differently: some wrap it in a
//  thinking block, some return an object where the schema says string, some
// quote numbers, some wrap a single item instead of an array. None of that is a
// wrong answer, so it is repaired here once instead of failing the run and
// dropping to the deterministic fallback.
//
// This runs BEFORE validation and never invents data: it only reshapes a value
// that is already there. A missing required field still fails.

type Schema = Record<string, unknown>;

function isRecord(value: unknown): value is Record<string, unknown> {
	return typeof value === 'object' && value !== null && !Array.isArray(value);
}

/** Removes reasoning blocks some models emit before the JSON answer. */
export function stripReasoning(text: string): string {
	return text
		.replace(/<think(?:ing)?>[\s\S]*?<\/think(?:ing)?>/gi, '')
		.replace(/<\|?think\|?>[\s\S]*?<\|?\/think\|?>/gi, '')
		.trim();
}

/** The type a schema accepts, tolerating `type: ["string", "null"]`. */
function types(schema: Schema): string[] {
	const raw = schema.type;
	if (typeof raw === 'string') return [raw];
	if (Array.isArray(raw)) return raw.filter((entry): entry is string => typeof entry === 'string');
	if (schema.properties || schema.required) return ['object'];
	if (schema.items) return ['array'];
	return [];
}

function allowsNull(schema: Schema): boolean {
	return types(schema).includes('null') || schema.nullable === true;
}

function normalizeNumber(value: unknown): number | undefined {
	if (typeof value === 'number' && Number.isFinite(value)) return value;
	if (typeof value === 'string' && value.trim() !== '') {
		const parsed = Number(value.trim());
		if (Number.isFinite(parsed)) return parsed;
	}
	return undefined;
}

/**
 * Coerces one value toward its schema. Unknown shapes are returned untouched so
 * the validator still reports the real problem.
 */
export function coerceToSchema(schema: unknown, value: unknown): unknown {
	if (!isRecord(schema)) return value;
	if (value === null || value === undefined) return value;

	const kind = types(schema);

	if (kind.includes('string')) {
		if (typeof value === 'string') return value;
		// The documented case: the contract wants a summary string and the model
		// answered with the summary object.
		if (typeof value === 'object') return JSON.stringify(value, null, 2);
		if (typeof value === 'number' || typeof value === 'boolean') return String(value);
		return value;
	}

	if (kind.includes('number') || kind.includes('integer')) {
		return normalizeNumber(value) ?? value;
	}

	if (kind.includes('boolean')) {
		if (typeof value === 'boolean') return value;
		if (value === 'true') return true;
		if (value === 'false') return false;
		return value;
	}

	if (kind.includes('array')) {
		const items = schema.items;
		const asArray = Array.isArray(value) ? value : [value];
		return asArray.map((entry) => coerceToSchema(items, entry));
	}

	if (kind.includes('object')) {
		// A model that stringifies the whole object still meant the object.
		if (typeof value === 'string') {
			try {
				const parsed: unknown = JSON.parse(value);
				if (isRecord(parsed)) value = parsed;
				else return value;
			} catch {
				return value;
			}
		}
		if (!isRecord(value)) return value;
		return coerceObject(schema, value);
	}

	return value;
}

function coerceObject(schema: Schema, value: Record<string, unknown>): Record<string, unknown> {
	const properties = isRecord(schema.properties) ? schema.properties : {};
	const required = Array.isArray(schema.required) ? schema.required.map(String) : [];
	const out: Record<string, unknown> = {};

	for (const [key, entry] of Object.entries(value)) {
		const propertySchema = isRecord(properties[key]) ? (properties[key] as Schema) : undefined;
		// An optional field sent as null is absent, not a type error.
		if (entry === null && propertySchema && !required.includes(key) && !allowsNull(propertySchema)) {
			continue;
		}
		out[key] = propertySchema ? coerceToSchema(propertySchema, entry) : entry;
	}
	return out;
}

/** Convenience wrapper used by the runtime right before validation. */
export function normalizeAgentOutput(schema: unknown, value: unknown): unknown {
	return coerceToSchema(schema, value);
}
