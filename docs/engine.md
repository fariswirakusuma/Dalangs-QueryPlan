# Execution plan engine

This note describes what the shipped Go Wasm engine does. It is written from
`backend/internal/batch`, `backend/internal/rpc`, `backend/internal/sqlparse`,
`backend/internal/cost`, and `backend/internal/catalog`; it is not a roadmap of
what the engine might do later. Deferred planner work is named explicitly at the
end.

## Artifact and worker

- The engine is Go, compiled for `GOOS=js GOARCH=wasm` by **TinyGo 0.45** with
  `tinygo build -target=wasm -opt=2 -no-debug` in `./scripts/build_wasm.sh`.
  The host packages and tests still use the standard Go 1.26 toolchain; TinyGo
  only produces the browser artifact.
- The published pair is `web/static/dalangs_cost.wasm` (1.6 MiB raw, 581 KiB
  gzip) and TinyGo's `web/static/wasm_exec.js`. `scripts/verify.sh` refuses a
  `wasm_exec.js` that does not match the local TinyGo toolchain.
- `web/src/lib/wasm/worker.ts` is a module Web Worker. It fetches the module,
  instantiates it, waits for `globalThis.dalangsCall`, and posts `{ ready: true }`.
  The main thread never compiles or runs the module.
- `web/src/lib/wasm/workerClient.ts` keeps one request in flight, stamps every
  request with a monotonic id, and drops a response that is older than the latest
  id. `ready()` resolves after boot, so the first measured call excludes module
  fetch and instantiation.
- `backend/cmd/wasm/main.go` is only a `syscall/js` shim: it exposes
  `rpc.Handle(string) string` as `globalThis.dalangsCall`. The bridge is one
  string in, one string out, which keeps the JS/Wasm overhead measurable.

## Protocol

Request: `{ "id": string, "method": string, "params": object }`
Response: `{ "id": string, "result": object, "error": string, "meta": object }`

`meta` is emitted by the module on every call. It carries the metrics that
`web/static/telemetry.json` declares as `emitted_by: wasm_worker`:
`wasm_exec_duration_ms`, `wasm_linear_memory_pages`, `wasm_heap_alloc_bytes`,
`wasm_gc_pause_ms`, `wasm_cold_boot_ms`, `wasm_parse_lower_ms`,
`wasm_cost_solve_ms`, `go_heap_inuse_bytes`, `go_gc_cycles`, `go_goroutines`,
`batch_statements_count`, and `plan_summary_bytes`.

TinyGo does not expose `runtime.MemStats.PauseTotalNs`, so the TinyGo artifact
reports `wasm_gc_pause_ms: 0`. The remaining counters are read from TinyGo's
`runtime.ReadMemStats`; the artifact test measures 12 linear-memory pages and a
positive `wasm_heap_alloc_bytes` on the first call.

The build declares a hard linear-memory maximum of 64 MiB (1,024 pages, minimum
4 pages) in the module itself via
`-ldflags="-extldflags=--max-memory=67108864"`; wasm32 cannot grow past it, and
the artifact test parses the memory section to assert it. A call that reaches
the ceiling traps and fails instead of growing the tab; the runtime recycles the
worker on its existing high-water marks (256 pages after a batch, 128 pages
before one).

### Methods shipped

| Method | Input | Output | Used by |
| --- | --- | --- | --- |
| `parseCatalog` | `format` (`sql`/`csv`), optional `table`, `content` | A flat `Catalog` of tables | The editor's DDL/CSV import; `catalog.MaxInputBytes` caps the payload at 512 KiB |
| `compileSql` | `sql`, `catalog` | A numeric `PlanSpec` (no SQL text, no AST) | The editor and `run_cost_model` |
| `computePlan` | `catalog`, `query` (a `PlanSpec` or SQL string) or `sql`, optional `candidates`, optional `dialect` | Before/after plans, delta, recommended index, DDL export, plan trees, candidates, plus `detected_dialect` / `dialect_confidence` / `dialect_cues` / `bottleneck` / `bottleneck_detail`; non-SELECT DML/DDL is simulated (cost/op only, never executed) | The editor and `run_cost_model` |
| `detectDialect` | optional `sql`, `ddl`, `dialect`, `catalog` | `{dialect, confidence, cues}` | A dialect probe; `dialect` is an explicit override and `""`/`auto` detects |
| `analyzeBatch` | A batch request (see below) | Per-statement results plus top-k summaries | The **Run Stateful Batch (N statements)** control via `web/src/lib/agents/batchClient.ts`; the ABI is published by `web/static/schemas/batch-request.schema.json` |
| `classifyScript` | `sql` | Per-statement `statement_index` / `kind` / `effect_classification` / `classification` / `risk` (destructive rows only) plus whole-script read/write/destructive/ignored counters | The importer's pre-scan, one call per `.sql` file, before any DDL is imported; destructive statements are reported, never executed |

Every method except `analyzeBatch` and `computePlan` shares the default
`512 KiB` envelope cap. `computePlan` and `analyzeBatch` are allowed up to
`8 MiB`, because a large catalog plus the qualified aliases travels with the
request; `analyzeBatch` additionally carries up to 5 MiB of SQL. Any other
method above 512 KiB fails before unmarshalling.

Two call paths exist in the shipped app: the **Compute Plan** control uses
`compileSql` + `computePlan` for one statement, and the **Run Stateful Batch (N statements)** control calls
`analyzeBatch` through `batchClient.ts`. The batch client loads both published
schemas before the module runs, validates the request, and rejects a result with
more than five summaries or a serialized payload over 12 KiB instead of
truncating it.

Every callable agent in `web/static/dalangs_network.json` carries an
`input_schema` and an `output_schema`; the `run_cost_model` action carries its
own input/output schemas plus `web/static/schemas/local-site-action.schema.json`.
That envelope pins the six methods (`parseCatalog`, `compileSql`, `computePlan`,
`analyzeBatch`, `detectDialect`, `classifyScript`) and sets
`additionalProperties: false`; `backend/internal/contracts` fails the build when
the schema, `run_cost_model.methods`, and the `rpc` constants disagree. The
runtime validates tool arguments and agent delegations against those schemas
before dispatch.

## Session catalog

The batch request is:

```json
{
  "databases": [
    {
      "name": "shop",
      "dialect": "postgres",
      "schemas": [
        { "name": "public", "tables": [{ "name": "orders", "rows": 1000000, "columns": [{ "name": "id", "distinct": 1000000 }] }] }
      ]
    }
  ],
  "default_database": "shop",
  "default_schema": "public",
  "search_path": ["public"],
  "statements": [{ "sql": "SELECT id FROM orders" }],
  "commit": false
}
```

The hierarchy is `Database -> Schema -> Table`. A database may carry a dialect
profile (`postgres`, `mysql`, `sqlite`, `clickhouse`, `bigquery`, `snowflake`,
`duckdb`). The row-store profiles share the baseline cost shape and differ in
page size, heap/rowid fetch charge, and covering-index syntax; `duckdb` selects
the columnar constants described below.

### Dialect detection

`planner.DetectDialect` is deterministic and reads SQL text, DDL text, declared
column types, and the catalog only. `computePlan` and `analyzeBatch` attach its
answer to every costed result; the `detectDialect` RPC exposes it directly.

- An explicit `dialect` (anything except `""`/`auto`) wins with confidence `1`
  and the cue `explicit override: <dialect>`.
- Otherwise the detector lowercases `sql + ddl` and sums the weights of the
  matching cues per profile: PostgreSQL (`jsonb`, `bigserial`, `timestamptz`,
  `INCLUDE`, `::`, `ILIKE`, GIN/GiST/BRIN), MySQL (`ENGINE=InnoDB`,
  `AUTO_INCREMENT`, backticks, `UNSIGNED`, `TINYINT(1)`), DuckDB (`HUGEINT`,
  `STRUCT`, `QUALIFY`, `read_parquet`), SQLite (`INTEGER PRIMARY KEY
  AUTOINCREMENT`, `WITHOUT ROWID`, `PRAGMA`), and T-SQL (`IDENTITY(1,1)`,
  `NVARCHAR`, `NOLOCK`, `CLUSTERED`). Bracket identifiers and `TOP n` add a
  T-SQL cue; `CREATE TABLE ... AS SELECT` adds a DuckDB cue.
- The highest score wins; a tie is broken by the alphabetically smaller profile
  name. `dialect_confidence` is the winner's share of all scores, rounded to
  two decimals. At most five cues are returned.
- If no cue matches, declared column types are tried next. If those are empty
  too, a dialect every referenced table agrees on is used with confidence
  `0.5` and the cue `catalog dialect: <name>`. With no evidence at all the
  answer is `postgres` with confidence `0` and the cue
  `default: no dialect cue`.

`detected_dialect` therefore reports one of `postgres`, `mysql`, `duckdb`,
`sqlite`, `tsql`, `clickhouse`, `bigquery`, or `snowflake`; only the first five
have dedicated physical profiles.

### Catalog import (`parseCatalog`)

The editor's DDL import turns schema text into catalog statistics; it never
evaluates a query. `CREATE [OR REPLACE] TABLE ... AS SELECT` is recognised: the
column list is inferred from the outermost `SELECT` list — an alias, a plain
identifier, `CAST(... AS <type>)`, or `EXTRACT(...)` (typed `integer`) — and an
item it cannot name (`*`, `table.*`, an unaliased expression) is skipped. Only
names and widths are recorded, so a costing shape exists without running the
`SELECT`.

Statements other than `CREATE TABLE`, `CREATE TABLE ... AS SELECT`, and
`CREATE INDEX` are ignored, so a `.sql` file that also contains `SELECT`
statements imports only its schema DDL. If no table is produced the import
fails with `catalog: no CREATE TABLE or CSV table name found`, and any parse
error returns no catalog, so the session applies nothing from that file.

The browser importer detects each SQL file's engine with `detectDialect` before
`parseCatalog` runs. One import is one engine: files that resolve to different
engines are rejected rather than costed under the wrong physical profile. A
merge into an active catalog accepts only that catalog's engine; a different
engine is refused and should be attached as a separate database.

### Physical profiles

The constants describe engine behaviour, not measurements, so the same catalog
always produces the same cost.

| Dialect | Page size | Access-path rule |
| --- | --- | --- |
| PostgreSQL | 8 KiB | `0.5` heap fetch after an index probe; `0.15` MVCC visibility-map check on an index-only scan; `INCLUDE (...)` covering indexes. |
| MySQL / InnoDB | 16 KiB | Clustered by primary key: a secondary index implicitly carries the PK, so a match pays a second clustered lookup (`1.0`). No separate covering candidate is proposed because the PK is already in the key. |
| DuckDB | 8 KiB | Columnar row groups: pages scale by referenced columns, declared partition keys prune via zone maps, a hash join over the 64 MiB build budget pays `1.25` spill, and no index candidate is proposed. |
| SQLite | 8 KiB | `0.75` rowid lookup after the index probe; a covering candidate appends the projected column to the key because there is no `INCLUDE`. |
| SQL Server | 8 KiB | `0.9` key/RID lookup after a nonclustered seek; `INCLUDE (...)` covering indexes. |

Unknown profile names (including `clickhouse`, `bigquery`, and `snowflake`)
keep the PostgreSQL row-store defaults.


### Name resolution

- A table may be written as `table`, `schema.table`, or
  `db.schema.table`.
- Short names are resolved with `default_database`, `default_schema` (default
  `public`), and `search_path`. The default database is the first entry when
  none is given.
- If more than one table matches and the defaults cannot choose exactly one, the
  statement fails with `table "..." is ambiguous, qualify it with schema or
  database`. The engine never picks the first candidate.
- The same resolution applies inside `join` targets and DDL/DML targets.

### Stateful, ordered, ephemeral

`analyzeBatch` applies statements in order to a cloned session catalog:

- `SELECT` is compiled and costed against the catalog as it exists at that
  point in the batch.
- DDL: `CREATE TABLE`, `CREATE [OR REPLACE] [MATERIALIZED] VIEW`,
  `DROP TABLE/VIEW`, `CREATE INDEX`, `DROP INDEX`, `CREATE SCHEMA`,
  `DROP SCHEMA`, `ALTER TABLE ... ADD COLUMN`/`DROP COLUMN`, `TRUNCATE`,
  `REFRESH MATERIALIZED VIEW`, the utility statements (`COMMENT`, `GRANT`,
  `REVOKE`, `VACUUM`, `ANALYZE`), and the database-import statements listed
  under *DDL import surface*.
- DML: `INSERT`, `INSERT ... SELECT`, `UPDATE`, `DELETE`, `MERGE`,
  `REPLACE`, `UPSERT`, `INSERT ... ON CONFLICT`, `ON DUPLICATE KEY UPDATE`,
  and `INSERT OR REPLACE`. `INSERT` adds the number of top-level tuples to the
  row estimate. `UPDATE`/`DELETE` report a deterministic `row_delta` from the
  target table's statistics (`rows / distinct` for the first filter column,
  `rows / 3` when no usable stat exists, all rows without `WHERE`). These are
  simulated on the ephemeral catalog and never executed.
- Nested selects (correlated scalar, `IN (SELECT ...)`, `EXISTS`), CTEs,
  window functions, `HAVING`, `UNION ALL`, and view-backed reads are accepted
  by the parser and covered by the multi-query workload. Join enumeration is
  bushy (subset DP) for up to 12 relations and left-deep beam search above that.
- A bad individual statement is reported in its slot and the batch continues,
  which is what a session would do. A hard-limit violation aborts the whole
  request before the bounded work starts.
- Nothing is returned as a catalog unless the request sets `commit: true`. An
  uncommitted batch is discarded, so analysis never mutates the visitor's
  catalog store.

### DuckDB profile

`dialect: "duckdb"` is the only columnar profile; the row-store profiles differ
in page size and heap-fetch charge (see *Physical profiles*). Federation is
metadata-only and deterministic: the module never opens a database file, and
the profile is set from the request or from an `ATTACH ... (TYPE DUCKDB)`
statement.

- **Columnar projection width.** A sequential scan reads only the columns the
  block projects, filters, groups, aggregates, windows, or joins on. Pages are
  scaled by `referenced_columns / table_columns` (`cost.ColumnarPages`); a row
  store still reads the full row width.
- **Zonemap pruning.** A predicate on a declared partition/zonemap key prunes
  the pages read to the surviving zones and adds
  `partition_pruning:<table>` to the statement features. Rows keep the normal
  filter selectivity; only the page count changes. The DuckDB tests exercise
  this path with a declared zonemap key.
- **Vectorized hash join and spill.** A hash join keeps its build side in a
  64 MiB vector budget (64 bytes per build row). Above the budget the join
  pays the `1.25` spill multiplier (`cost.JoinDialect`). A nested loop is
  unaffected because it already streams its inner side.
- **Cross-database `ATTACH`.** A query block that spans databases already pays
  `1.5` per extra database. When any participating database is DuckDB, the
  block pays another `1.25` for a failed `ATTACH` pushdown and the summary note
  names it (`cost.DuckDBAttachPenalty`).
- **No what-if replay.** Projection width and vectorized spill are not
  reproducible by `cost.Compute`, so a DuckDB block reports
  `cost_after == cost_before` instead of an unverified projection. The
  statement carries `dialect:duckdb` in its features.

### DDL import surface

`analyzeBatch` mounts catalog objects from SQL; the path in `ATTACH` is
metadata and is never read.

| Statement | Effect on the session catalog |
| --- | --- |
| `ATTACH '...' AS <name> [(TYPE <dialect>)]` | Mounts an empty database. The dialect defaults to `duckdb`; `TYPE` accepts the profiles above. The file path is ignored. Userinfo and credential-looking query parameters are removed before any label is stored (`redactURI`), and the target is capped at 512 bytes. |
| `USE <database>` | Sets the default database. A declared-but-not-mounted database fails with `declared but not mounted`. |
| `CREATE DATABASE <name>` | Mounts an empty database using the session's dialect. |
| `CREATE SCHEMA <name>` | Adds an empty schema (bounded by 32 per database). |
| `CREATE TABLE`, `DROP TABLE`, `CREATE`/`DROP INDEX`, `ALTER TABLE ... ADD COLUMN` | The table-level DDL listed under *Stateful, ordered, ephemeral*. |

The request may carry at most 256 databases. A DDL import mounts each new
database while the catalog has room (256 total); every declaration beyond that
is returned in `discovered_databases[]` as `{name, dialect}` instead of failing
the import. A `SELECT` that references an unmounted database fails, and the UI
offers a selective mount from the discovered list. The response field is
omitted when nothing was discovered.

### Effect classification

Every supported statement result carries `effect_classification`, computed in
Go Wasm from the statement text (`classifyEffect`). Nothing is executed on a
real database; the classification describes the statement, and every DDL/DML
statement is simulated on the ephemeral catalog. `classifyScript` is the single
classifier for imported scripts: it returns the same `effect_classification`,
mirrored as `classification`, plus a `risk` note for destructive rows, so the
importer reads Go's verdict instead of re-detecting statement kinds in
TypeScript. An unknown or unsupported statement is reported as `unsupported`,
never guessed into `read`.

| Class | Rules |
| --- | --- |
| `read` | `SELECT` / `WITH` |
| `write` | `INSERT`; `UPDATE`/`DELETE` with a `WHERE`; `CREATE`/`ALTER ... ADD COLUMN`; `ATTACH`, `USE`, `CREATE DATABASE`, `CREATE SCHEMA` |
| `destructive` | `DROP ...`, `TRUNCATE`, `UPDATE`/`DELETE` without `WHERE`, `ALTER TABLE ... DROP COLUMN` |

A destructive statement also produces a `PlanSummary` with `cost: 0`,
`rows: 0`, `plan: "<OP> (simulated on the ephemeral catalog)"`, and a
non-empty `risk` note (for example `destructive: full table lock +
irreversible row deletion`). Because its cost is zero, a destructive summary
competes with costlier selects for the top-5 slots; the per-statement
`effect_classification` is still returned regardless. The batch analysis only
simulates it; the MCP apply path additionally requires the confirmation modal
and the metadata-only bridge refuses to dispatch a write.

## Hard limits

Every protocol limit is checked before the work it bounds, so an oversized
request is rejected before it allocates inside the tab; the linear-memory
ceiling is enforced by the module itself.

| Limit | Value | Failure |
| --- | --- | --- |
| SQL text per batch | 5 MiB (5,242,880 bytes) | `E_LIMIT_SQL_BYTES` |
| Statements per batch | 500 | `E_LIMIT_STATEMENTS` |
| Nesting depth | 16 | `E_LIMIT_NESTING` |
| Databases in the request | 256 | `E_LIMIT_DATABASES` |
| DDL import declarations beyond 256 mounted | — | Reported in `discovered_databases[]`, not fatal |
| Schemas per database | 32 | `E_LIMIT_SCHEMAS` |
| Tables per schema | 8,192 | `E_LIMIT_TABLES`; the request-size cap still bounds memory |
| Relations per query block | 32 | `E_LIMIT_JOINS` |
| Summaries returned | 5 | Truncated to the five most expensive |
| Bytes per summary | 800 | Field trimming (note, DDL, tables, plan) |
| Total summary payload | 12,288 bytes (12 KiB) | DDL/note dropped, then the item is skipped |
| `analyzeBatch` envelope | 8 MiB | `payload exceeds 8 MiB` |
| Other envelopes | 512 KiB | `payload exceeds 512 KiB` |
| Wasm linear memory (declared max) | 64 MiB (1,024 × 64 KiB pages) | The module traps; the call fails and the worker is recycled by the 256-page high-water mark |
| `ATTACH` target URI | 512 bytes | `E_LIMIT_ATTACH_URI` |

Nesting depth is a lexical parenthesis count that ignores quoted strings. The
parser rejects the constructs it cannot cost before lowering, so the bound is a
cheap denial-of-service guard rather than a second parser.

## PlanSummary

`PlanSummary` is the compact batch result shape published for the model
boundary. Raw SQL, the AST, the full catalog, and credentials do not appear in
it. The published schema is `web/static/schemas/plan-summary.schema.json`.

| Field | Type | Meaning |
| --- | --- | --- |
| `statement` | integer | Zero-based index in the request |
| `kind` | string | Statement kind (`select` for a costed query; `ddl`/`insert`/`update`/`delete` for a destructive summary) |
| `tables` | string[] | The `FROM` table followed by join tables, or the affected target of a destructive statement |
| `plan` | string | Compact operator tree, e.g. `HashJoin(SeqScan(orders), IndexScan(customers))`; a destructive summary reads `<OP> (simulated on the ephemeral catalog)` |
| `cost` | number | Baseline total cost |
| `rows` | number | Baseline root row estimate |
| `bottleneck` | string, optional | One of `MISSING_INDEX`, `FULL_SCAN_OPTIMAL`, `WRITE_AMPLIFICATION_REJECT`, `NON_SARGABLE_PREDICATE`, `CORRELATED_SUBQUERY`, `REDUNDANT_JOIN`, `REPEATED_SUBQUERY_SCAN`, `UNGUARDED_UPSERT`, or `NONE`; the four logical-antipattern kinds are emitted before `NONE`, and `NONE` only when no rule matches; absent on a destructive summary |
| `detected_dialect` | string, optional | Winning detection profile (`postgres`, `mysql`, `duckdb`, `sqlite`, `tsql`, `clickhouse`, `bigquery`, or `snowflake`) |
| `dialect_confidence` | number, optional | Winner's share of the cue scores, `0..1`; `0` means no evidence |
| `dialect_cues` | string[], optional | Up to five matched cue labels; `explicit override: ...`, `catalog dialect: ...`, or `default: no dialect cue` when applicable |
| `bottleneck_detail` | string, optional | One engine-specific sentence behind `bottleneck`, capped at 300 bytes; it never repeats the cost figure |
| `cross_database` | boolean, optional | Set when the block spans databases |
| `recommended_ddl` | string[], optional | Up to two `CREATE INDEX` lines |
| `note` | string, optional | Human-readable caveat, such as the cross-database penalty |
| `risk` | string, optional | Destructive-statement warning; set only when the statement is classified `destructive` |

Pruning is deterministic:

1. Sort summaries by descending `cost` and keep at most five.
2. For each item, drop the note, then the DDL lines from the end, then tables
   beyond the first two, then halve the plan text until the item is at most
   800 bytes.
3. If the running total would exceed 12 KiB, drop the note and DDL; if it still
   would, skip that item.

The response also carries `statements` (per-slot `index`, `kind`,
`effect_classification`, `cost_before`, `cost_after`, `affected_objects`,
`bottleneck`, `features`, `error`), `plan_summary_bytes`,
`cross_database_joins`, `discovered_databases` (optional),
`limits`, `committed`, and — only when committed — `catalog`.

## Export bundle

The export menu is built in the browser from the computed plan and the active
session catalog — the same statistics the Wasm engine costed. There is no
server round trip and no credential read.

| Choice | Output |
| --- | --- |
| `Bundle (.zip)` (first and recommended) | One archive holding `migration_up.sql`, `migration_down.sql`, `schema.sql`, and `audit_receipt.json`. The schema file is included whenever the active catalog yields one, so a normal export carries four files. `web/src/lib/export/zip.ts` writes a store-only ZIP (method 0, CRC32) with no dependency and no compression, so the files stay inspectable and the writer stays small. One download avoids the browser blocking three sequential downloads. |
| `Separate files` | `migration_up.sql`, `migration_down.sql`, and `audit_receipt.json` as three individual downloads, for a caller that wants the old behaviour. |
| `migration_up.sql` / `migration_down.sql` / `audit_receipt.json` | Any one of those three files on its own. |
| `schema.sql` | DDL rebuilt in the browser from the active catalog (`web/src/lib/export/schema.ts`), not the original imported DDL text. It emits `CREATE DATABASE` / `CREATE SCHEMA` / `CREATE TABLE` and every index the active catalog holds, honours each database's declared dialect for identifier quoting and default column types (`text`, `TEXT`, `String`), and copies a declared column type verbatim. |

`migration_up.sql` contains only accepted candidates with
`CostReductionPct > 0`. The Go Wasm verifier drops every candidate with a
reduction `<= 0` before the result leaves the module, so a 0% candidate can
never reach a migration file. `migration_down.sql` reverses that list with
dialect-aware `DROP INDEX` forms. `schema.sql` is deliberately a different list:
it describes the whole active catalog, including indexes that were never
candidates, so the two files answer different questions.

The receipt is the same `audit_receipt.json` documented in
[`conformance.md`](conformance.md#safe-migration--audit-export-bundle):
`bundle_version`, `profile`, `generated_at`, `dialect`, `plan_summary`, the
before/after plan costs, accepted and rejected candidates, the migration
filenames, `actions` (one `{request_id, args_digest, target, classification,
outcome}` per reviewed MCP proposal), the model/router metadata, the redacted
`audit_trail`, and `credentials_included: false`. `request_id` is the proposal
UUID and `args_digest` is the FNV-1a 64 hex over the reviewed `{ddl,
classification, origin, server}`, so the receipt cannot claim one proposal and
describe another.

## Planner coverage

Verified against `backend/internal/sqlparse`, `backend/internal/planner`, and
`backend/internal/cost`; the parser's rejection list is the authoritative
boundary. `analyzeBatch` uses the multi-block planner. `compileSql` /
`computePlan` stay single-block for the editor and `run_cost_model`.

### Shipped in `analyzeBatch`

- `SELECT` with `*` or a column list; tables, aliases, derived tables;
  `INNER`/`LEFT`/`RIGHT` joins with `ON`; `WHERE` with `AND`/`OR` and
  parentheses.
- Predicates: `=`, `!=`, `<>`, `<`, `<=`, `>`, `>=`, `LIKE`, `NOT LIKE`,
  `IN (...)`, `IN (SELECT ...)`, `EXISTS`, and scalar subqueries in the select
  list or a predicate.
- `WITH` / `WITH RECURSIVE` with nested CTEs, evaluated as a DAG of query blocks
  bottom-up; a CTE referenced more than once is memoised, and recursion is
  solved to a fixed point.
- `UNION` / `UNION ALL` / `INTERSECT` / `EXCEPT`; `GROUP BY` / `HAVING`;
  `DISTINCT`; window functions.
- Join ordering: bushy subset DP for `N <= 12` relations (every split into two
  multi-relation halves is costed, not just relation-by-relation appends);
  left-deep greedy + beam search with width 16 for `13..32`; deterministic
  tie-break. A 12-relation plan is covered by a timing test.
- Operators: `HashAggregate`/`SortAggregate`, `Having`, `WindowAgg`,
  `HashDistinct`/`SortDistinct`, set-operation nodes, `HashSemiJoin`/
  `HashAntiJoin`, `Subquery`, `Sort`, and `CTEScan`.
- Detection surfaced on the summary note: hash vs sort aggregate, window,
  distinct, non-sargable predicates (`LOWER(col) = ?`, `col + 1 = ?`), implicit
  cast when a column `type` is declared, and partition pruning when a table
  declares `partitions`.
- Access paths: `SeqScan`, `IndexScan`, `IndexOnlyScan`, and
  `BitmapIndexScan`; `HashJoin`, `MergeJoin`, `IndexNestedLoopJoin`,
  `NestedLoop`, `HashSemiJoin`, and `HashAntiJoin`. `MergeJoin` uses an
  interesting order already produced by an index scan; a satisfied `ORDER BY`
  or `GROUP BY` is reported as `sort_eliminated` and skips the `Sort` node.
  FULL joins are costed as inner/cross with null extension unmodeled.
- Logical antipatterns: a correlated scalar or `IN` subquery pays a per-outer-row
  probe penalty in the baseline and is re-planned as a `HashSemiJoin` or a
  pre-aggregated join by the rewrite pass. An `INNER`/`LEFT` joined table
  whose columns are never referenced outside its `ON` clause is flagged in the
  baseline and pruned only in the rewrite plan. A pass-through table that is
  referenced only by another join's `ON` condition is flagged as
  `REDUNDANT_JOIN` but is not pruned on its own: simplifying the transitive
  chain is a separate rewrite. A relation read by both the outer query and a
  scalar/aggregate subquery is materialised once in the rewrite plan; both
  rewrites are re-costed, so the reported delta is positive when the rewrite
  removes work.
- Columnar classification: DuckDB proposes no B-tree candidate, but a selective
  point/tenant lookup is still `MISSING_INDEX` with zone-map/sorted-projection
  advice. Only an unfiltered aggregation is `FULL_SCAN_OPTIMAL`. Three-part
  `db.schema.table` names resolve to the same catalog entry (real rows, columns,
  and indexes) as their short spelling.

Index *candidates* include single-column, composite, covering, partial, and
expression shapes. Composite keys follow equality (highest cardinality first) →
one range → ORDER/GROUP keys, with `INCLUDE` columns where the dialect supports
them. The cost model values the leading key/range and uses covering/INCLUDE to
price `IndexOnlyScan`; partial/expression candidates are scored with the
leading-column formula (an approximation). Redundant/subsumed existing indexes
emit a `REDUNDANT_INDEX` warning with `DROP INDEX`. What-if projection
(`cost_after`, `recommended_ddl`) runs only for a single-block, all-base-table
query without CTEs, subqueries, set operations, aggregation, window, distinct,
partition pruning, bushy plan, or external sort; other blocks report
`cost_after == cost_before` instead of an unverified projection.

### Special forms and estimates

- `CROSS` and `FULL` joins are accepted and costed. `FULL` is approximated as
  an inner/cross join; null extension is not part of the cost.
- Correlated predicates inside `JOIN ... ON`, correlated `WHERE`, and
  select-list scalar subqueries are accepted.
- Set operations use standard precedence: `INTERSECT` binds tighter than
  `UNION`/`EXCEPT`, so `A UNION B INTERSECT C` is `A UNION (B INTERSECT C)`.
- `UPDATE`/`DELETE` report a deterministic `row_delta` estimate from the target
  table's statistics; the statement is still simulated, never executed.
- `ORDER BY`, `LIMIT`, and `OFFSET` are accepted and reported as plan features;
  the cost model scores the access path, not the sort buffer.

### Deferred (roadmap)

These remain outside the shipped subset:

- Recursive CTEs that anchor with `SELECT *` require an explicit CTE column list.

Keep the roadmap in this section instead of describing the deferred pieces as
shipped behaviour in the README or in a diagram.
