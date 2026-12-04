// Catalog and preset shapes. These mirror backend/internal/catalog and the
// published web/static/presets/*.json files field for field. No behaviour.

// --- catalog (backend/internal/catalog) -----------------------------------

export interface CatalogColumn {
	name: string;
	distinct?: number;
	indexed?: boolean;
	/** Declared SQL type, when known; enables implicit-cast detection. */
	type?: string;
}

export interface CatalogIndex {
	name: string;
	table?: string;
	columns: string[];
	unique?: boolean;
}

export interface CatalogTable {
	name: string;
	rows: number;
	pageSize?: number;
	columns: CatalogColumn[];
	indexes?: CatalogIndex[];
	/** Partition-key columns; a predicate on one prunes the scan. */
	partitions?: string[];
}

export interface Catalog {
	tables: CatalogTable[];
}

/** web/static/presets/*.json: a named catalog. */
export interface Preset {
	name: string;
	display_name?: string;
	tables: CatalogTable[];
}
