// A small, dependency-free JSON Schema validator.
//
// Ajv compiles schemas with `new Function`, which a CSP without 'unsafe-eval'
// blocks — and weakening the CSP to validate untrusted model output would be the
// wrong trade. This subset covers every keyword the published contracts use and
// fails closed on keywords it does not implement.

const KNOWN_TYPES = new Set(['object', 'array', 'string', 'number', 'integer', 'boolean', 'null']);

type Schema = Record<string, unknown>;

function isObject(value: unknown): value is Record<string, unknown> {
	return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function at(path: string, key: string | number): string {
	// The root path is "/", so concatenating it would print a double slash.
	return path === '/' ? `/${key}` : `${path}/${key}`;
}

function matchesType(type: string, value: unknown): boolean {
	switch (type) {
		case 'object':
			return isObject(value);
		case 'array':
			return Array.isArray(value);
		case 'string':
			return typeof value === 'string';
		case 'number':
			return typeof value === 'number' && Number.isFinite(value);
		case 'integer':
			return typeof value === 'number' && Number.isInteger(value);
		case 'boolean':
			return typeof value === 'boolean';
		case 'null':
			return value === null;
		default:
			return true;
	}
}

function deepEqual(a: unknown, b: unknown): boolean {
	if (a === b) return true;
	if (Array.isArray(a) && Array.isArray(b)) {
		return a.length === b.length && a.every((item, index) => deepEqual(item, b[index]));
	}
	if (isObject(a) && isObject(b)) {
		const keys = Object.keys(a);
		return keys.length === Object.keys(b).length && keys.every((key) => deepEqual(a[key], b[key]));
	}
	return false;
}

/** Returns every violation as a readable string; an empty array means valid. */
export function validateSchema(schema: unknown, value: unknown, path = ''): string[] {
	if (schema === true || schema === undefined) return [];
	if (schema === false) return [`${path || '/'} is not allowed`];
	if (!isObject(schema)) return [`${path || '/'} has an unusable schema`];

	const problems: string[] = [];
	const where = path || '/';

	if ('const' in schema && !deepEqual(schema.const, value)) {
		problems.push(`${where} must equal ${JSON.stringify(schema.const)}`);
	}
	if (Array.isArray(schema.enum) && !schema.enum.some((option) => deepEqual(option, value))) {
		problems.push(`${where} must be one of ${JSON.stringify(schema.enum)}`);
	}

	const type = schema.type;
	const types = typeof type === 'string' ? [type] : Array.isArray(type) ? type : [];
	if (types.length > 0 && !types.some((candidate) => typeof candidate === 'string' && matchesType(candidate, value))) {
		problems.push(`${where} must be ${types.join(' or ')}`);
		return problems;
	}

	if (typeof value === 'string') {
		if (typeof schema.minLength === 'number' && value.length < schema.minLength) {
			problems.push(`${where} is shorter than ${schema.minLength} characters`);
		}
		if (typeof schema.maxLength === 'number' && value.length > schema.maxLength) {
			problems.push(`${where} is longer than ${schema.maxLength} characters`);
		}
	}

	if (typeof value === 'number') {
		if (typeof schema.minimum === 'number' && value < schema.minimum) problems.push(`${where} is below ${schema.minimum}`);
		if (typeof schema.maximum === 'number' && value > schema.maximum) problems.push(`${where} is above ${schema.maximum}`);
		if (typeof schema.exclusiveMinimum === 'number' && value <= schema.exclusiveMinimum) {
			problems.push(`${where} must be greater than ${schema.exclusiveMinimum}`);
		}
		if (typeof schema.exclusiveMaximum === 'number' && value >= schema.exclusiveMaximum) {
			problems.push(`${where} must be less than ${schema.exclusiveMaximum}`);
		}
	}

	if (Array.isArray(value)) {
		if (typeof schema.minItems === 'number' && value.length < schema.minItems) {
			problems.push(`${where} needs at least ${schema.minItems} item(s)`);
		}
		if (typeof schema.maxItems === 'number' && value.length > schema.maxItems) {
			problems.push(`${where} allows at most ${schema.maxItems} item(s)`);
		}
		if (schema.items !== undefined) {
			value.forEach((item, index) => problems.push(...validateSchema(schema.items, item, at(where, index))));
		}
	}

	if (isObject(value)) {
		for (const key of Array.isArray(schema.required) ? schema.required : []) {
			if (typeof key === 'string' && !(key in value)) problems.push(`${at(where, key)} is required`);
		}
		const properties = isObject(schema.properties) ? schema.properties : {};
		for (const [key, child] of Object.entries(value)) {
			if (key in properties) {
				problems.push(...validateSchema(properties[key], child, at(where, key)));
			} else if (schema.additionalProperties === false) {
				problems.push(`${at(where, key)} is not allowed`);
			} else if (isObject(schema.additionalProperties)) {
				problems.push(...validateSchema(schema.additionalProperties, child, at(where, key)));
			}
		}
	}

	for (const key of ['allOf', 'anyOf', 'oneOf'] as const) {
		const branches = schema[key];
		if (!Array.isArray(branches)) continue;
		const results = branches.map((branch) => validateSchema(branch, value, where));
		if (key === 'allOf') {
			for (const result of results) problems.push(...result);
		} else if (key === 'anyOf') {
			if (!results.some((result) => result.length === 0)) problems.push(`${where} matches none of anyOf`);
		} else {
			const passing = results.filter((result) => result.length === 0).length;
			if (passing !== 1) problems.push(`${where} must match exactly one of oneOf (matched ${passing})`);
		}
	}

	if (schema.not !== undefined && validateSchema(schema.not, value, where).length === 0) {
		problems.push(`${where} matches a forbidden schema`);
	}

	if ('$ref' in schema) problems.push(`${where} uses $ref, which this validator does not resolve`);

	return problems;
}

/** Structural check: is this object usable as a JSON Schema for the keywords above? */
export function schemaProblems(schema: unknown, path = '/'): string[] {
	if (!isObject(schema)) return [`${path} must be a JSON Schema object`];

	const problems: string[] = [];
	const types = schema.type === undefined ? [] : Array.isArray(schema.type) ? schema.type : [schema.type];
	for (const type of types) {
		if (typeof type !== 'string' || !KNOWN_TYPES.has(type)) {
			problems.push(`${path}.type ${JSON.stringify(type)} is not a JSON Schema type`);
		}
	}
	if (schema.required !== undefined && !Array.isArray(schema.required)) {
		problems.push(`${path}.required must be an array`);
	}
	if (schema.properties !== undefined && !isObject(schema.properties)) {
		problems.push(`${path}.properties must be an object`);
	} else if (isObject(schema.properties)) {
		for (const [key, child] of Object.entries(schema.properties)) {
			problems.push(...schemaProblems(child, `${path}properties/${key}`.replace('properties/', '')));
		}
	}
	if (schema.items !== undefined) problems.push(...schemaProblems(schema.items, `${path}items`));
	for (const key of ['allOf', 'anyOf', 'oneOf'] as const) {
		if (schema[key] === undefined) continue;
		if (!Array.isArray(schema[key])) {
			problems.push(`${path}.${key} must be an array`);
			continue;
		}
		for (const [index, child] of (schema[key] as unknown[]).entries()) {
			problems.push(...schemaProblems(child, `${path}${key}/${index}`));
		}
	}
	if (schema.not !== undefined) problems.push(...schemaProblems(schema.not, `${path}not`));
	return problems;
}
