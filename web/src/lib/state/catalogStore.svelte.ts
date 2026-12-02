// Catalog state: the tables, indexes and presets the visitor edits.
//
// It owns no query text and no run state, so a preset switch is only half a
// step: the session follows it with the matching example query.

import type { Catalog, CatalogIndex, CatalogTable, Preset } from '#lib/types/catalog';

export class CatalogStore {
	catalog = $state<Catalog>({ tables: [] });
	presets = $state<Preset[]>([]);
	presetName = $state('');

	/** Loads a preset's tables. Returns false when the name is unknown. */
	selectPreset(name: string): boolean {
		if (name === 'empty') {
			this.presetName = 'empty';
			this.catalog = { tables: [] };
			return true;
		}
		const preset = this.presets.find((candidate) => candidate.name === name);
		this.presetName = name;
		if (preset) this.catalog = { tables: preset.tables };
		return Boolean(preset);
	}

	/** Adopts a catalog parsed inside the worker; it is a custom draft now. */
	adopt(catalog: Catalog): void {
		this.catalog = catalog;
		this.presetName = 'custom';
	}

	addTable(table: CatalogTable): void {
		if (this.catalog.tables.some((candidate) => candidate.name === table.name)) return;
		this.catalog = { tables: [...this.catalog.tables, table] };
		this.presetName = 'custom';
	}

	deleteTable(name: string): void {
		this.catalog = { tables: this.catalog.tables.filter((table) => table.name !== name) };
		this.presetName = 'custom';
	}

	addIndex(table: string, index: CatalogIndex): void {
		this.catalog = {
			tables: this.catalog.tables.map((candidate) =>
				candidate.name === table
					? { ...candidate, indexes: [...(candidate.indexes ?? []), index] }
					: candidate
			)
		};
		this.presetName = 'custom';
	}

	deleteIndex(table: string, name: string): void {
		this.catalog = {
			tables: this.catalog.tables.map((candidate) =>
				candidate.name === table
					? { ...candidate, indexes: (candidate.indexes ?? []).filter((idx) => idx.name !== name) }
					: candidate
			)
		};
		this.presetName = 'custom';
	}

	hasIndex(table: string, name: string): boolean {
		return this.catalog.tables.some(
			(candidate) => candidate.name === table && (candidate.indexes ?? []).some((idx) => idx.name === name)
		);
	}

	firstTableName(): string | undefined {
		return this.catalog.tables[0]?.name;
	}
}
