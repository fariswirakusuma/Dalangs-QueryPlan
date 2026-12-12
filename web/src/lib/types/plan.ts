// Types for the JSON-RPC envelope the browser posts to dalangs_cost.wasm, and
// for the payloads that envelope carries. They mirror backend/internal/rpc and
// backend/internal/cost field for field — including rpc.Meta, which is checked
// against telemetry.json on the Go side.

import type { CatalogIndex, CatalogTable } from './catalog';

export type WasmMethod =
	| 'parseCatalog'
	| 'compileSql'
	| 'computePlan'
	| 'analyzeBatch'
	| 'detectDialect'
	| 'classifyScript';

/** The dialect profiles the Go engine knows (backend/internal/cost). */
export type SqlDialect = 'postgres' | 'mysql' | 'duckdb' | 'sqlite' | 'tsql';

/** detectDialect answer: planner.DialectInfo travels verbatim. */
export interface DialectDetection {
	dialect: string;
	confidence: number;
	cues: string[];
}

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
	// analyzeBatch counters (backend/internal/rpc.Meta).
	batch_statements_count: number;
	plan_summary_bytes: number;
}

export interface WasmEnvelope<T = unknown> {
	id: string;
	result?: T;
	error?: string;
	meta?: WasmMeta;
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
	/** Leading order the node already produces (index columns, merge key). */
	order?: string[];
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
	/** Synthesis shape: single, composite, covering, partial, expression. */
	kind?: string;
	note?: string;
	projectedCost: number;
	costReductionPct: number;
	estimatedSizeKb: number;
	writeOverheadPct: number;
	index: CatalogIndex;
}

/** One deterministic catalog observation the engine attaches to a result. */
export interface PlanWarning {
	kind: string;
	table?: string;
	message: string;
	ddl?: string;
}

export interface PlanTreeResult {
	baseline: PlanNode;
	projected: PlanNode;
}

export interface RewriteOption {
	kind: 'safe' | 'advanced' | string;
	title: string;
	sql?: string;
	note?: string;
}

export interface PlanResult {
	before: PlanTree;
	after: PlanTree;
	deltaPercent: number;
	recommended: CatalogIndex[] | null;
	exportSql: string;
	/** Deterministic antipattern rewrite, absent when the shape is not renderable. */
	rewrite_sql?: string;
	/** SAFE / ADVANCED advisory drafts rendered only in the local plan panel. */
	rewrite_options?: RewriteOption[];
	spec: PlanSpec;
	planTree?: PlanTreeResult;
	candidates?: PlanCandidate[];
	warnings?: PlanWarning[];
	/** Detection and classification come from the module; never re-derived here. */
	detected_dialect?: string;
	dialect_confidence?: number;
	dialect_cues?: string[];
	features?: string[];
	bottleneck_kind?: string;
	bottleneck_detail?: string;
	write_rate_per_sec?: number;
}


// --- batch (backend/internal/batch) --------------------------------------
// Multi-database, stateful sequential analysis. Mirrors the Go JSON tags.

export interface BatchSchema {
	name: string;
	tables: CatalogTable[];
}

export interface BatchDatabase {
	name: string;
	dialect?: string;
	schemas: BatchSchema[];
}

export interface BatchStatement {
	sql: string;
}

export interface BatchRequest {
	databases: BatchDatabase[];
	default_database?: string;
	default_schema?: string;
	search_path?: string[];
	statements: BatchStatement[];
	commit?: boolean;
}

export interface BatchStatementResult {
	index: number;
	kind: string;
	/** Classified by Go Wasm; absent only for an unsupported statement. */
	effect_classification?: 'read' | 'write' | 'destructive';
	cost_before?: number;
	cost_after?: number;
	affected_objects?: string[];
	/** Estimated rows the DML changes; absent for SELECT and DDL. */
	row_delta?: number;
	bottleneck?: string;
	error?: string;
}

/** One classification row of an imported script; never carries the SQL text. */
export interface ScriptStatement {
	statement_index?: number;
	kind: string;
	effect_classification: 'read' | 'write' | 'destructive' | '';
	/** The engine's classification; mirrors effect_classification. */
	classification?: 'read' | 'write' | 'destructive' | '';
	risk?: string;
}

/** backend/internal/batch.ScriptSummary: what the DDL-only importer skipped. */
export interface ScriptSummary {
	statements: ScriptStatement[];
	read: number;
	write: number;
	destructive: number;
	/** Statements the DDL-only importer will not mount. */
	ignored: number;
}

/** The only batch shape the orchestrator LLM may receive. */
export interface PlanSummary {
	statement: number;
	kind: string;
	tables: string[];
	plan: string;
	cost: number;
	rows: number;
	bottleneck?: string;
	bottleneck_detail?: string;
	detected_dialect?: string;
	dialect_confidence?: number;
	dialect_cues?: string[];
	cross_database?: boolean;
	recommended_ddl?: string[];
	/** Present only for a destructive statement (drop/truncate/unbounded DML). */
	risk?: string;
	/** Estimated rows a DML statement changes; absent for SELECT and DDL. */
	row_delta?: number;
	note?: string;
}

/** A database declared by an imported script but beyond the 16-mount cap. */
export interface DiscoveredDatabase {
	name: string;
	dialect?: string;
}

export interface BatchLimits {
	sql_bytes: number;
	statements: number;
	nesting_depth: number;
	databases: number;
	schemas_per_db: number;
	tables_per_schema: number;
	joins_per_block: number;
	top_summaries: number;
	summary_bytes: number;
	llm_payload_bytes: number;
}

export interface BatchResult {
	statements: BatchStatementResult[];
	top_k_summaries: PlanSummary[];
	plan_summary_bytes: number;
	cross_database_joins: number;
	limits: BatchLimits;
	committed: boolean;
	catalog?: BatchDatabase[];
	discovered_databases?: DiscoveredDatabase[];
}
