// Types for the JSON-RPC envelope the browser posts to dalangs_cost.wasm, and
// for the payloads that envelope carries. They mirror backend/internal/rpc and
// backend/internal/cost field for field — including rpc.Meta, which is checked
// against telemetry.json on the Go side.

export type WasmMethod = 'parseCatalog' | 'compileSql' | 'computePlan';

export interface WasmRequest {
	id: string;
	method: WasmMethod;
	params: unknown;
}

/** backend/internal/rpc.Meta: the metrics emitted_by wasm_worker. */
export interface WasmMeta {
	wasm_exec_duration_ms: number;
	wasm_linear_memory_pages: number;
	wasm_heap_alloc_bytes: number;
	wasm_gc_pause_ms: number;
	// Go runtime internals, measured by rpc.Handle.
	wasm_cold_boot_ms: number;
	wasm_parse_lower_ms: number;
	wasm_cost_solve_ms: number;
	go_heap_inuse_bytes: number;
	go_gc_cycles: number;
	go_goroutines: number;
}

export interface WasmEnvelope<T = unknown> {
	id: string;
	result?: T;
	error?: string;
	meta?: WasmMeta;
}

// --- catalog (backend/internal/catalog) -----------------------------------

export interface CatalogColumn {
	name: string;
	distinct?: number;
	indexed?: boolean;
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

// --- plan (backend/internal/cost) ----------------------------------------

export interface PlanNode {
	op: string;
	relation: string;
	index?: string;
	rows: number;
	pages: number;
	cost: number;
	children?: PlanNode[];
	isBottleneck?: boolean;
	table?: string;
	indexName?: string;
	estimatedRows?: number;
}

export interface PlanTree {
	root: PlanNode;
	total: number;
}

export interface PlanSpec {
	table: string;
	filterColumn?: string;
	selectivity?: number;
	joins?: { table: string; column?: string; selectivity?: number }[];
}

export interface PlanCandidate {
	ddl: string;
	projectedCost: number;
	costReductionPct: number;
	estimatedSizeKb: number;
	writeOverheadPct: number;
	index: CatalogIndex;
}

export interface PlanTreeResult {
	baseline: PlanNode;
	projected: PlanNode;
}

export interface PlanResult {
	before: PlanTree;
	after: PlanTree;
	deltaPercent: number;
	recommended: CatalogIndex[] | null;
	exportSql: string;
	spec: PlanSpec;
	planTree?: PlanTreeResult;
	candidates?: PlanCandidate[];
}
