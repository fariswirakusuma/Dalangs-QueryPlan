# Execution plan engine

Shipped Go Wasm engine behaviour, written from `backend/internal/batch`, `rpc`, `sqlparse`, `cost`, `catalog`, and `planner`. Deferred work is named at the end.

## Artifact and worker

- Engine is Go compiled for `GOOS=js GOARCH=wasm` by **TinyGo 0.45** with `tinygo build -target=wasm -opt=2 -no-debug` in `./scripts/build_wasm.sh`; host packages/tests use standard **Go 1.26**.
- Published pair: `web/static/dalangs_cost.wasm` (1.8 MiB raw, 668 KiB gzip) and TinyGo's `web/static/wasm_exec.js`; `scripts/verify.sh` rejects a mismatched `wasm_exec.js`.
- `web/src/lib/wasm/worker.ts` is a module Web Worker: fetches module, instantiates, waits for `globalThis.dalangsCall`, posts `{ ready: true }`. Main thread never compiles/runs the module.
- `workerClient.ts` keeps one request in flight, stamps monotonic ids, drops responses older than latest id; `ready()` resolves after boot so the first measured call excludes fetch/instantiation.
- `backend/cmd/wasm/main.go` is only a `syscall/js` shim exposing `rpc.Handle(string) string` as `globalThis.dalangsCall` — one string in, one out, keeping JS/Wasm overhead measurable.

## Protocol

Request: `{ "id": string, "method": string, "params": object }`; Response: `{ "id": string, "result": object, "error": string, "meta": object }`.

`meta` is emitted every call with the metrics `telemetry.json` declares as `emitted_by: wasm_worker`: `wasm_exec_duration_ms`, `wasm_linear_memory_pages`, `wasm_heap_alloc_bytes`, `wasm_gc_pause_ms`, `wasm_cold_boot_ms`, `wasm_parse_lower_ms`, `wasm_cost_solve_ms`, `go_heap_inuse_bytes`, `go_gc_cycles`, `go_goroutines`, `batch_statements_count`, `plan_summary_bytes`. TinyGo does not expose `runtime.MemStats.PauseTotalNs`, so the artifact reports `wasm_gc_pause_ms: 0`; other counters use TinyGo `runtime.ReadMemStats`. Artifact test measures 12 linear-memory pages and positive `wasm_heap_alloc_bytes` on first call.

The build declares a hard linear-memory max of 64 MiB (1,024 pages, minimum 4) via `-ldflags="-extldflags=--max-memory=67108864"`; wasm32 cannot grow past it and the artifact test parses the memory section to assert it. Reaching the ceiling traps and fails the call; runtime recycles the worker on existing high-water marks (256 pages after a batch, 128 pages before one).

### Methods shipped

| Method | Input | Output | Used by |
| --- | --- | --- | --- |
| `parseCatalog` | `format` (`sql`/`csv`), optional `table`, `content` | Flat `Catalog` of tables | Editor DDL/CSV import; `catalog.MaxInputBytes` caps payload at 512 KiB |
| `compileSql` | `sql`, `catalog` | Numeric `PlanSpec` (no SQL text/AST) | Editor and `run_cost_model` |
| `computePlan` | `catalog`, `query` (`PlanSpec` or SQL string) or `sql`, optional `candidates`, optional `dialect` | Before/after plans, delta, recommended index, DDL export, plan trees, candidates, `detected_dialect`/`dialect_confidence`/`dialect_cues`/`bottleneck`/`bottleneck_detail`; non-SELECT DML/DDL simulated (cost/op only, never executed) | Editor and `run_cost_model` |
| `detectDialect` | optional `sql`, `ddl`, `dialect`, `catalog` | `{dialect, confidence, cues}`; explicit `dialect` overrides, `""`/`auto` detects | Dialect probe |
| `analyzeBatch` | Batch request (below) | Per-statement results plus top-k summaries | **Run Stateful Batch (N statements)** via `web/src/lib/agents/batchClient.ts`; ABI in `batch-request.schema.json` |
| `classifyScript` | `sql` | Per-statement `statement_index`/`kind`/`effect_classification`/`classification`/`risk` (destructive rows only) plus whole-script read/write/destructive/ignored counters | Importer pre-scan, once per `.sql` file before any DDL import; destructive statements are reported, never executed |

Every method except `analyzeBatch` and `computePlan` shares the 512 KiB envelope cap; those two allow up to 8 MiB (large catalog + qualified aliases), and `analyzeBatch` additionally carries up to 5 MiB SQL. Above the cap fails before unmarshalling.

Two call paths: **Compute Plan** uses `compileSql` + `computePlan` for one statement; **Run Stateful Batch** calls `analyzeBatch` via `batchClient.ts`, which loads both published schemas, validates the request, and rejects >5 summaries or a serialized payload >12 KiB instead of truncating. Every callable agent in `dalangs_network.json` has `input_schema`/`output_schema`; `run_cost_model` carries its own plus `web/static/schemas/local-site-action.schema.json`, which pins the six methods and `additionalProperties: false`. `backend/internal/contracts` fails the build when schema, `run_cost_model.methods`, and `rpc` constants disagree. Runtime validates tool arguments and agent delegations before dispatch.

## Session catalog

Batch request shape:

```json
{
  "databases": [{ "name": "shop", "dialect": "postgres", "schemas": [
    { "name": "public", "tables": [{ "name": "orders", "rows": 1000000, "columns": [{ "name": "id", "distinct": 1000000 }] }] }
  ] }],
  "default_database": "shop", "default_schema": "public", "search_path": ["public"],
  "statements": [{ "sql": "SELECT id FROM orders" }], "commit": false
}
```

Hierarchy is `Database -> Schema -> Table`. Database dialect profiles: `postgres`, `mysql`, `sqlite`, `clickhouse`, `bigquery`, `snowflake`, `duckdb`. Row-store profiles share baseline cost shape and differ in page size, heap/rowid fetch charge, and covering-index syntax; `duckdb` selects columnar constants.

### Dialect detection

`planner.DetectDialect` is deterministic from SQL text, DDL text, declared column types, and catalog only. `computePlan`/`analyzeBatch` attach it to every costed result; `detectDialect` exposes it directly.

- Explicit `dialect` wins with confidence `1` and cue `explicit override: <dialect>`.
- Otherwise detector lowercases `sql + ddl` and sums profile cue weights: PostgreSQL (`jsonb`, `bigserial`, `timestamptz`, `INCLUDE`, `::`, `ILIKE`, GIN/GiST/BRIN); MySQL (`ENGINE=InnoDB`, `AUTO_INCREMENT`, backticks, `UNSIGNED`, `TINYINT(1)`); DuckDB (`HUGEINT`, `STRUCT`, `QUALIFY`, `read_parquet`); SQLite (`INTEGER PRIMARY KEY AUTOINCREMENT`, `WITHOUT ROWID`, `PRAGMA`); T-SQL (`IDENTITY(1,1)`, `NVARCHAR`, `NOLOCK`, `CLUSTERED`). Bracket identifiers and `TOP n` add a T-SQL cue; `CREATE TABLE ... AS SELECT` adds a DuckDB cue.
- Highest score wins; ties break by alphabetically smaller profile name. `dialect_confidence` is winner's share rounded to two decimals; at most five cues.
- Fallback: declared column types; then a dialect every referenced table agrees on with confidence `0.5` and cue `catalog dialect: <name>`; no evidence → `postgres`, confidence `0`, cue `default: no dialect cue`.

`detected_dialect` reports `postgres`, `mysql`, `duckdb`, `sqlite`, `tsql`, `clickhouse`, `bigquery`, or `snowflake`; only the first five have dedicated physical profiles.

### Catalog import (`parseCatalog`)

Turns schema text into catalog statistics; never evaluates a query. `CREATE [OR REPLACE] TABLE ... AS SELECT` infers the column list from the outermost `SELECT`: alias, plain identifier, `CAST(... AS <type>)`, or `EXTRACT(...)` (typed `integer`); unnameable items (`*`, `table.*`, unaliased expression) are skipped. Only names and widths are recorded.

Statements other than `CREATE TABLE`, `CREATE TABLE ... AS SELECT`, and `CREATE INDEX` are ignored, so a `.sql` with `SELECT` imports only schema DDL. No table → `catalog: no CREATE TABLE or CSV table name found`; any parse error returns no catalog and applies nothing. Browser importer detects each file's engine with `detectDialect` before `parseCatalog`; one import is one engine; cross-engine files rejected; merge accepts only the active catalog's engine, otherwise attach as a separate database.

### Physical profiles

Constants describe engine behaviour, not measurements; same catalog always gives same cost.

| Dialect | Page size | Access-path rule |
| --- | --- | --- |
| PostgreSQL | 8 KiB | `0.5` heap fetch after index probe; `0.15` MVCC visibility-map check on index-only scan; `INCLUDE (...)` covering indexes |
| MySQL / InnoDB | 16 KiB | Clustered by primary key: secondary index implicitly carries PK, so match pays second clustered lookup (`1.0`); no separate covering candidate |
| DuckDB | 8 KiB | Columnar row groups: pages scale by referenced columns; declared partition keys prune via zone maps; hash join over 64 MiB build budget pays `1.25` spill; no index candidate |
| SQLite | 8 KiB | `0.75` rowid lookup after index probe; covering candidate appends projected column to key (no `INCLUDE`) |
| SQL Server | 8 KiB | `0.9` key/RID lookup after nonclustered seek; `INCLUDE (...)` covering indexes |

Unknown profile names (`clickhouse`, `bigquery`, `snowflake`) keep PostgreSQL row-store defaults.

### Name resolution

- Table may be `table`, `schema.table`, or `db.schema.table`.
- Short names resolve via `default_database`, `default_schema` (default `public`), `search_path`; default database is first entry when absent.
- Multiple matches defaults cannot disambiguate → fails with `table "..." is ambiguous, qualify it with schema or database`; never picks first.
- Same resolution applies inside join targets and DDL/DML targets.

### Stateful, ordered, ephemeral

`analyzeBatch` applies statements in order to a cloned session catalog:

- `SELECT` is compiled and costed against catalog state at that point.
- DDL: `CREATE TABLE`, `CREATE [OR REPLACE] [MATERIALIZED] VIEW`, `DROP TABLE/VIEW`, `CREATE INDEX`, `DROP INDEX`, `CREATE SCHEMA`, `DROP SCHEMA`, `ALTER TABLE ... ADD/DROP COLUMN`, `TRUNCATE`, `REFRESH MATERIALIZED VIEW`, utility statements (`COMMENT`, `GRANT`, `REVOKE`, `VACUUM`, `ANALYZE`), and database-import statements below.
- DML: `INSERT`, `INSERT ... SELECT`, `UPDATE`, `DELETE`, `MERGE`, `REPLACE`, `UPSERT`, `INSERT ... ON CONFLICT`, `ON DUPLICATE KEY UPDATE`, `INSERT OR REPLACE`. `INSERT` adds top-level tuples to row estimate; `UPDATE`/`DELETE` report deterministic `row_delta` from target stats (`rows / distinct` for first filter column, `rows / 3` no usable stat, all rows without `WHERE`). Simulated on ephemeral catalog, never executed.
- Nested selects (correlated scalar, `IN (SELECT ...)`, `EXISTS`), CTEs, window functions, `HAVING`, `UNION ALL`, and view-backed reads accepted by parser and covered by multi-query workload. Join enumeration is bushy subset DP to 12 relations, left-deep beam search above.
- Bad individual statement reported in its slot and batch continues; hard-limit violation aborts whole request before bounded work starts.
- Nothing returned as catalog unless `commit: true`; uncommitted batch is discarded, so analysis never mutates visitor catalog store.

### DuckDB profile

`dialect: "duckdb"` is the only columnar profile; metadata-only and deterministic (module never opens a database file). Profile comes from request or `ATTACH ... (TYPE DUCKDB)`.

- **Columnar projection width.** Sequential scan reads only referenced columns; pages scale by `referenced_columns / table_columns` (`cost.ColumnarPages`); row store reads full row width.
- **Zonemap pruning.** Predicate on declared partition/zonemap key prunes pages to surviving zones and adds `partition_pruning:<table>` to statement features; rows keep normal filter selectivity, only page count changes (DuckDB tests use a declared zonemap key).
- **Vectorized hash join and spill.** Hash join keeps build side in 64 MiB vector budget (64 bytes/build row); above pays `1.25` spill multiplier (`cost.JoinDialect`). Nested loop unaffected (already streams inner).
- **Cross-database `ATTACH`.** Any block spanning databases pays `1.5` per extra database; if any participating database is DuckDB, another `1.25` for failed `ATTACH` pushdown, named in summary note (`cost.DuckDBAttachPenalty`).
- **No what-if replay.** Projection width/vectorized spill not reproducible by `cost.Compute`, so DuckDB block reports `cost_after == cost_before`; statement carries `dialect:duckdb` in features.

### DDL import surface

`analyzeBatch` mounts catalog objects from SQL; `ATTACH` path is metadata and never read.

| Statement | Effect on session catalog |
| --- | --- |
| `ATTACH '...' AS <name> [(TYPE <dialect>)]` | Mounts empty database; dialect defaults to `duckdb`; `TYPE` accepts profiles above; file path ignored; userinfo and credential-looking query params removed before label stored (`redactURI`); target capped at 512 bytes |
| `USE <database>` | Sets default database; declared-but-not-mounted fails with `declared but not mounted` |
| `CREATE DATABASE <name>` | Mounts empty database using session dialect |
| `CREATE SCHEMA <name>` | Adds empty schema (bounded at 32 per database) |
| `CREATE TABLE`, `DROP TABLE`, `CREATE`/`DROP INDEX`, `ALTER TABLE ... ADD COLUMN` | Table-level DDL listed under *Stateful, ordered, ephemeral* |

Request carries at most 256 databases. DDL import mounts each new database while catalog has room; declarations beyond that return in `discovered_databases[]` as `{name, dialect}` instead of failing. A `SELECT` referencing an unmounted database fails and UI offers selective mount from discovered list. Field omitted when nothing discovered.

### Effect classification

Every supported statement result carries `effect_classification`, computed in Go Wasm from statement text (`classifyEffect`). Nothing executes on a real database; classification describes the statement, and every DDL/DML statement is simulated on ephemeral catalog. `classifyScript` is the single classifier for imported scripts: same `effect_classification` mirrored as `classification` plus `risk` note for destructive rows, so importer reads Go's verdict instead of re-detecting in TypeScript. Unknown/unsupported is reported `unsupported`, never guessed into `read`.

| Class | Rules |
| --- | --- |
| `read` | `SELECT` / `WITH` |
| `write` | `INSERT`; `UPDATE`/`DELETE` with `WHERE`; `CREATE`/`ALTER ... ADD COLUMN`; `ATTACH`, `USE`, `CREATE DATABASE`, `CREATE SCHEMA` |
| `destructive` | `DROP ...`, `TRUNCATE`, `UPDATE`/`DELETE` without `WHERE`, `ALTER TABLE ... DROP COLUMN` |

Destructive statement also produces a `PlanSummary` with `cost: 0`, `rows: 0`, `plan: "<OP> (simulated on the ephemeral catalog)"`, and non-empty `risk` note (e.g. `destructive: full table lock + irreversible row deletion`). Zero cost competes with costlier selects for top-5 slots; per-statement `effect_classification` is always returned regardless. Batch only simulates; MCP apply path requires confirmation modal and metadata-only bridge refuses to dispatch a write.

## Hard limits

Every protocol limit is checked before the work it bounds; linear-memory ceiling is enforced by the module itself.

| Limit | Value | Failure |
| --- | --- | --- |
| SQL text per batch | 5 MiB (5,242,880 bytes) | `E_LIMIT_SQL_BYTES` |
| Statements per batch | 500 | `E_LIMIT_STATEMENTS` |
| Nesting depth | 16 | `E_LIMIT_NESTING` |
| Databases in request | 256 | `E_LIMIT_DATABASES` |
| DDL import declarations beyond 256 mounted | — | Reported in `discovered_databases[]`, not fatal |
| Schemas per database | 32 | `E_LIMIT_SCHEMAS` |
| Tables per schema | 8,192 | `E_LIMIT_TABLES`; request-size cap still bounds memory |
| Relations per query block | 32 | `E_LIMIT_JOINS` |
| Summaries returned | 5 | Truncated to five most expensive |
| Bytes per summary | 800 | Field trimming (note, DDL, tables, plan) |
| Total summary payload | 12,288 bytes (12 KiB) | DDL/note dropped, then item skipped |
| `analyzeBatch` envelope | 8 MiB | `payload exceeds 8 MiB` |
| Other envelopes | 512 KiB | `payload exceeds 512 KiB` |
| Wasm linear memory (declared max) | 64 MiB (1,024 × 64 KiB pages) | Module traps; call fails and worker recycles by 256-page high-water mark |
| `ATTACH` target URI | 512 bytes | `E_LIMIT_ATTACH_URI` |

Nesting depth is lexical parenthesis count ignoring quoted strings; parser rejects uncostable constructs before lowering, so bound is a cheap DoS guard, not a second parser.

## PlanSummary

Compact batch result shape for the model boundary; no raw SQL, AST, full catalog, or credentials. Schema: `web/static/schemas/plan-summary.schema.json`.

| Field | Type | Meaning |
| --- | --- | --- |
| `statement` | integer | Zero-based index in request |
| `kind` | string | Statement kind (`select` for costed query; `ddl`/`insert`/`update`/`delete` for destructive summary) |
| `tables` | string[] | `FROM` table then join tables, or affected target of destructive statement |
| `plan` | string | Compact operator tree, e.g. `HashJoin(SeqScan(orders), IndexScan(customers))`; destructive reads `<OP> (simulated on the ephemeral catalog)` |
| `cost` | number | Baseline total cost |
| `rows` | number | Baseline root row estimate |
| `bottleneck` | string, optional | `MISSING_INDEX`, `FULL_SCAN_OPTIMAL`, `WRITE_AMPLIFICATION_REJECT`, `NON_SARGABLE_PREDICATE`, `CORRELATED_SUBQUERY`, `REDUNDANT_JOIN`, `REPEATED_SUBQUERY_SCAN`, `UNGUARDED_UPSERT`, `NONE`; four logical-antipattern kinds emitted before `NONE`; absent on destructive summary |
| `detected_dialect` | string, optional | Winning profile (`postgres`, `mysql`, `duckdb`, `sqlite`, `tsql`, `clickhouse`, `bigquery`, `snowflake`) |
| `dialect_confidence` | number, optional | Winner's share of cue scores `0..1`; `0` = no evidence |
| `dialect_cues` | string[], optional | Up to five cue labels; `explicit override: ...`, `catalog dialect: ...`, or `default: no dialect cue` |
| `bottleneck_detail` | string, optional | One engine-specific sentence behind `bottleneck`, capped 300 bytes; never repeats cost figure |
| `cross_database` | boolean, optional | Set when block spans databases |
| `recommended_ddl` | string[], optional | Up to two `CREATE INDEX` lines |
| `note` | string, optional | Human-readable caveat, e.g. cross-database penalty |
| `risk` | string, optional | Destructive warning; set only when classified `destructive` |

Pruning is deterministic: (1) sort by descending `cost`, keep at most five; (2) per item drop note, then DDL from end, then tables beyond first two, then halve plan text until ≤ 800 bytes; (3) if running total would exceed 12 KiB, drop note and DDL, if still over skip item. Response also carries `statements` (per-slot `index`, `kind`, `effect_classification`, `cost_before`, `cost_after`, `affected_objects`, `bottleneck`, `features`, `error`), `plan_summary_bytes`, `cross_database_joins`, `discovered_databases` (optional), `limits`, `committed`, and — only when committed — `catalog`.

## Export bundle

Built in the browser from the computed plan and active session catalog; no server round trip or credential read. `migration_up.sql` has only accepted candidates with `CostReductionPct > 0` (Go Wasm verifier drops `<= 0` before result leaves module); `schema.sql` is the whole active catalog including indexes never candidates. Menu choices, store-only ZIP writer, and `audit_receipt.json` fields (`actions` with proposal UUID `request_id` + FNV-1a 64 `args_digest`, redacted `audit_trail`, `credentials_included: false`) are in [`conformance.md`](conformance.md#safe-migration--audit-export-bundle).

## Planner coverage

Verified against `sqlparse`, `planner`, `cost`; parser rejection list is the authoritative boundary. `analyzeBatch` uses the multi-block planner; `compileSql`/`computePlan` stay single-block.

### Shipped in `analyzeBatch`

- `SELECT` with `*` or column list; tables, aliases, derived tables; `INNER`/`LEFT`/`RIGHT` joins with `ON`; `WHERE` with `AND`/`OR`/parentheses.
- Predicates: `=`, `!=`, `<>`, `<`, `<=`, `>`, `>=`, `LIKE`, `NOT LIKE`, `IN (...)`, `IN (SELECT ...)`, `EXISTS`, scalar subqueries in select list or predicate.
- `WITH` / `WITH RECURSIVE` with nested CTEs, evaluated as a DAG bottom-up; CTE referenced more than once is memoised; recursion solved to fixed point.
- `UNION` / `UNION ALL` / `INTERSECT` / `EXCEPT`; `GROUP BY` / `HAVING`; `DISTINCT`; window functions.
- Join ordering: bushy subset DP for `N <= 12` (every split into two multi-relation halves costed, not just appends); left-deep greedy + beam search width 16 for `13..32`; deterministic tie-break. 12-relation plan covered by a timing test.
- Operators: `HashAggregate`/`SortAggregate`, `Having`, `WindowAgg`, `HashDistinct`/`SortDistinct`, set-operation nodes, `HashSemiJoin`/`HashAntiJoin`, `Subquery`, `Sort`, `CTEScan`.
- Detection surfaced on summary note: hash vs sort aggregate, window, distinct, non-sargable predicates (`LOWER(col) = ?`, `col + 1 = ?`), implicit cast when column `type` declared, partition pruning when table declares `partitions`.
- Access paths: `SeqScan`, `IndexScan`, `IndexOnlyScan`, `BitmapIndexScan`; `HashJoin`, `MergeJoin`, `IndexNestedLoopJoin`, `NestedLoop`, `HashSemiJoin`, `HashAntiJoin`. `MergeJoin` uses interesting order already produced by index scan; satisfied `ORDER BY`/`GROUP BY` reported as `sort_eliminated` and skips `Sort`. FULL joins costed as inner/cross with null extension unmodeled.
- Logical antipatterns: correlated scalar/`IN` subquery pays per-outer-row probe penalty in baseline and is re-planned as `HashSemiJoin` or pre-aggregated join by rewrite pass. An `INNER`/`LEFT` joined table whose columns are never referenced outside its `ON` clause is flagged in baseline and pruned only in rewrite plan. A pass-through table referenced only by another join's `ON` is flagged `REDUNDANT_JOIN` but not pruned on its own (transitive simplification is a separate rewrite). A relation read by outer query and scalar/aggregate subquery is materialised once in rewrite plan; both rewrites re-costed, so reported delta is positive when rewrite removes work.
- Columnar classification: DuckDB proposes no B-tree candidate, but selective point/tenant lookup is still `MISSING_INDEX` with zone-map/sorted-projection advice; only unfiltered aggregation is `FULL_SCAN_OPTIMAL`. Three-part `db.schema.table` resolves to the same catalog entry (rows, columns, indexes) as short spelling.

Index candidates include single-column, composite, covering, partial, expression shapes. Composite keys follow equality (highest cardinality first) → one range → ORDER/GROUP keys, with `INCLUDE` columns where dialect supports. Cost model values leading key/range and uses covering/`INCLUDE` to price `IndexOnlyScan`; partial/expression candidates use leading-column formula (approximation). Redundant/subsumed existing indexes emit `REDUNDANT_INDEX` warning with `DROP INDEX`. What-if projection (`cost_after`, `recommended_ddl`) runs only for single-block, all-base-table query without CTEs, subqueries, set operations, aggregation, window, distinct, partition pruning, bushy plan, or external sort; other blocks report `cost_after == cost_before`.

### Special forms and estimates

- `CROSS` and `FULL` joins accepted/costed; `FULL` approximated as inner/cross, null extension not costed.
- Correlated predicates inside `JOIN ... ON`, correlated `WHERE`, select-list scalar subqueries accepted.
- Set-operation precedence: `INTERSECT` binds tighter than `UNION`/`EXCEPT` (`A UNION B INTERSECT C` = `A UNION (B INTERSECT C)`).
- `UPDATE`/`DELETE` report deterministic `row_delta` estimate from target stats; still simulated, never executed.
- `ORDER BY`, `LIMIT`, `OFFSET` accepted and reported as plan features; cost model scores access path, not sort buffer.

### Deferred (roadmap)

- Recursive CTEs anchoring with `SELECT *` require an explicit CTE column list.
