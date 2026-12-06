// Preset facts for the Quick Launch pills. A federated preset carries the
// batch-shape `databases` next to its flattened `tables`; a plain preset is one
// Postgres database with one schema.

import type { CatalogTable, Preset } from '#lib/types/catalog';
import type { BatchDatabase } from '#lib/types/plan';

export interface FederatedPreset extends Preset {
	databases?: BatchDatabase[];
}

/**
 * The flat table list a preset loads. A federated preset may publish only its
 * `databases` tree (the new 20-DB mesh does), so flatten it instead of shipping
 * the same 800 tables twice in the JSON.
 */
export function presetTables(preset: Preset): CatalogTable[] {
	if (preset.tables && preset.tables.length > 0) return preset.tables;
	const databases = (preset as FederatedPreset).databases ?? [];
	return databases.flatMap((database) =>
		(database.schemas ?? []).flatMap((schema) => schema.tables ?? [])
	);
}

export interface PresetFacts {
	badge: string;
	databaseNames: string[];
	databaseCount: number;
	schemaCount: number;
	tableCount: number;
	/** `X DBs (names) · Y schemas · Z tables` */
	summary: string;
}

function plural(count: number, singular: string): string {
	return `${count} ${singular}${count === 1 ? '' : 's'}`;
}

export function presetFacts(preset: FederatedPreset): PresetFacts {
	const databases = preset.databases && preset.databases.length > 0 ? preset.databases : null;
	const databaseNames = databases ? databases.map((database) => database.name) : [preset.name];
	const schemaCount = databases
		? databases.reduce((total, database) => total + (database.schemas?.length ?? 0), 0)
		: 1;
	const tableCount = databases
		? databases.reduce(
				(total, database) =>
					total +
					(database.schemas ?? []).reduce(
						(sum, schema) => sum + (schema.tables?.length ?? 0),
						0
					),
				0
			)
		: (preset.tables?.length ?? 0);

	const multi = Boolean(databases && databases.length > 1);
	const dialect = (databases?.[0]?.dialect ?? preset.dialect ?? 'postgres').toUpperCase();
	const badge = multi
		? databases?.some((database) => database.dialect === 'duckdb')
			? 'MULTI-DB · DUCKDB FEDERATION'
			: 'MULTI-DB FEDERATION'
		: `SINGLE DB · ${dialect}`;

	return {
		badge,
		databaseNames,
		databaseCount: databaseNames.length,
		schemaCount,
		tableCount,
		summary: `${plural(databaseNames.length, 'DB')} (${databaseNames.join(', ')}) · ${plural(schemaCount, 'schema')} · ${plural(tableCount, 'table')}`
	};
}
