// Catalog state: the tables, indexes and presets the visitor edits.
//
// It owns no query text and no run state, so a preset switch is only half a
// step: the session follows it with the matching example query.

import type { Catalog, CatalogIndex, CatalogTable, Preset } from '#lib/types/catalog';
import { presetTables } from '#lib/catalog/presets';

export class CatalogStore {
	catalog = $state<Catalog>({ tables: [] });
	presets = $state<Preset[]>([]);
	presetName = $state('');
	/** Engine of the active custom import; presets declare their own. */
	dialect = $state('');

	/** Loads a preset's tables. Returns false when the name is unknown. */
	selectPreset(name: string): boolean {
		if (name === 'empty') {
			this.presetName = 'empty';
			this.catalog = { tables: [] };
			this.dialect = '';
			return true;
		}
		const preset = this.presets.find((candidate) => candidate.name === name);
		this.presetName = name;
		if (preset) {
			this.catalog = { tables: presetTables(preset) };
			this.dialect = preset.dialect ?? '';
		}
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

	/**
	 * Resolves a table name as written by SQL or the engine: exact first, then
	 * the bare last segment of `schema.table` / `db.schema.table`. Returns
	 * undefined rather than guessing when nothing matches.
	 */
	#resolveTable(name: string): CatalogTable | undefined {
		const bare = name.split('.').pop() ?? name;
		return (
			this.catalog.tables.find((table) => table.name === name) ??
			this.catalog.tables.find((table) => table.name === bare)
		);
	}

	/** Attaches an index to its table; false means the table is not mounted. */
	addIndex(table: string, index: CatalogIndex): boolean {
		const target = this.#resolveTable(table);
		if (!target) return false;
		if ((target.indexes ?? []).some((idx) => idx.name === index.name)) return true;
		this.catalog = {
			tables: this.catalog.tables.map((candidate) =>
				candidate === target
					? { ...candidate, indexes: [...(candidate.indexes ?? []), { ...index, table: candidate.name }] }
					: candidate
			)
		};
		this.presetName = 'custom';
		return true;
	}

	/** Removes an index; false means the table or the index was not found. */
	deleteIndex(table: string, name: string): boolean {
		const target = this.#resolveTable(table);
		if (!target) return false;
		const indexes = target.indexes ?? [];
		const next = indexes.filter((idx) => idx.name !== name);
		if (next.length === indexes.length) return false;
		this.catalog = {
			tables: this.catalog.tables.map((candidate) =>
				candidate === target ? { ...candidate, indexes: next } : candidate
			)
		};
		this.presetName = 'custom';
		return true;
	}

	hasIndex(table: string, name: string): boolean {
		const target = this.#resolveTable(table);
		return (target?.indexes ?? []).some((idx) => idx.name === name);
	}
}
