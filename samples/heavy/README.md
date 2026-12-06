# Heavy workloads

Opt-in fixtures for demonstrating the deterministic planner under real load and
for reproducing the dialect-specific bottleneck outcomes. They are **not Quick
Launch presets** and are never loaded at boot, so the normal demo stays fast.

Load a schema through `Catalog → Import or attach schema → Upload files →
Import files`, then a query through `Query → Load query .sql → Compute Plan`.
The batch analyzer runs from the same Compute Plan action.

| File | Dialect | Scenario | Expected bottleneck | How to load |
| --- | --- | --- | --- | --- |
| `duckdb_200db_2000tables.sql` | DuckDB | import stress / mega catalog: 200 databases, 2,002 tables | import work; the 12-table plan runs in **~0.8 s** in the TinyGo worker | Import; all 200 databases mount |
| `duckdb_12table_schema.sql` | DuckDB | companion 12-table `dw000` extract (extra, not generated) | — | Import as above, then run the DuckDB queries |
| `duckdb_12table_join.sql` | DuckDB | inefficient select: 12-table star join | `FULL_SCAN_OPTIMAL` (the columnar DuckDB profile rejects a B-tree) | Import `duckdb_12table_schema.sql`, then Compute Plan |
| `postgres_12table_schema.sql` | PostgreSQL | schema for the 12-table order pipeline | — | Import as above |
| `postgres_12table_join.sql` | PostgreSQL | missing index: 12-table join, `orders.customer_id` unindexed | `MISSING_INDEX` | Import the PostgreSQL schema, then Compute Plan |
| `mysql_10table_schema.sql` | MySQL (InnoDB) | schema for the 10-table order pipeline | — | Import as above |
| `mysql_10table_join.sql` | MySQL (InnoDB) | missing index on `order_lines.product_id` | `MISSING_INDEX` | Import the MySQL schema, then Compute Plan |
| `sqlite_write_storm_schema.sql` | SQLite | write-heavy telemetry table | — | Import as above |
| `sqlite_write_storm.sql` | SQLite | inefficient update / destructive: `UPDATE` and `DELETE` without `WHERE` | destructive (see the note below) | Import the SQLite schema, then Compute Plan |
| `tsql_12table_schema.sql` | SQL Server | schema for the 12-table order pipeline | — | Import as above |
| `tsql_12table_join.sql` | SQL Server | non-SARGable predicate: `YEAR(o.created_at) = 2026` | `NON_SARGABLE_PREDICATE` | Import the SQL Server schema, then Compute Plan |
| `destructive_batch.sql` | PostgreSQL catalog | destructive: `TRUNCATE`, `DROP TABLE`, `DELETE` without `WHERE`, `ALTER ... DROP COLUMN`, plus one primary-key `DELETE ... WHERE id = ...` | four destructive, one write; nothing executes | Import the PostgreSQL schema first, then Compute Plan |
| `batch_500_selects.sql` | DuckDB | batch stress: 500 single-statement SELECTs | 500 accepted, at most 5 summaries | Import `duckdb_12table_schema.sql`, then Compute Plan |
| `duckdb_point_lookup.sql` | DuckDB | efficient lookup: primary-key point query on `dw000_t00.id` | `NONE` with `IndexScan` on a row-store profile (see the note below) | Import `duckdb_12table_schema.sql`, then Compute Plan |

## Generated files

`duckdb_200db_2000tables.sql` and `batch_500_selects.sql` are generated:

```sh
node samples/heavy/generate.cjs
```

The generator has no dependencies, writes identical bytes on every run, and
exits non-zero if the catalog would exceed the 512 KiB import cap. It currently
writes 299,108 bytes / 200 `ATTACH` declarations / 2,002 tables.

## Observed results

Measured against the shipped `web/static/dalangs_cost.wasm`:

| Scenario | Result |
| --- | --- |
| Mega catalog import | 2,002 parsed tables, 200 declared databases, DuckDB detected from `CREATE OR REPLACE TABLE`, 299,108 bytes |
| Mega catalog + `duckdb_12table_join.sql` | 200 DBs / 2,002 tables imported; Compute Plan **803 ms** in the TinyGo worker; `FULL_SCAN_OPTIMAL`; 947-byte `PlanSummary`; no overflow |
| `duckdb_12table_schema.sql` | 12 parsed tables, DuckDB detected; under the 250-table and 512 KiB limits |
| `duckdb_12table_join.sql` | `FULL_SCAN_OPTIMAL`, 12 tables, 11 joins |
| `postgres_12table_join.sql` | `MISSING_INDEX`, 12 tables; DDL recommends `orders.customer_id` and `order_items.quantity` |
| `mysql_10table_join.sql` | `MISSING_INDEX`, 10 tables; DDL recommends `order_lines.product_id` |
| `tsql_12table_join.sql` | `NON_SARGABLE_PREDICATE`, 12 tables; features include `non_sargable:year(created_at)` |
| `sqlite_write_storm.sql` | both statements `destructive`; summaries name the no-`WHERE` update and delete |
| `batch_500_selects.sql` | 500 statements accepted, 0 errors, 5 summaries, 2,215 summary bytes |
| `destructive_batch.sql` | statements 0-3 destructive, statement 4 write; four risk summaries |
| `duckdb_point_lookup.sql` | batch under the declared DuckDB profile: `FULL_SCAN_OPTIMAL` (`IndexScan` path, no B-tree candidate); flat Compute Plan with auto detection: `NONE` / `IndexScan` |

### Why DuckDB reports `FULL_SCAN_OPTIMAL`

`ClassifyBottleneck` checks the columnar profile before it checks index
candidates, and the DuckDB profile never proposes a B-tree. A DuckDB workload is
therefore classified `FULL_SCAN_OPTIMAL`, including the point lookup. The point
lookup still resolves to an `IndexScan` plan node because the primary key is
declared, and a row-store catalog (PostgreSQL/SQLite) reports `NONE`.

### Why the SQLite write storm is destructive, not write-amplification

DDL import starts every table at 10,000 rows and a write rate of 0. The schema
DDL has no syntax for either statistic, so `WRITE_AMPLIFICATION_REJECT` cannot
come from this write-only fixture. The two writes are still classified as
`destructive` and are never executed. To see write amplification with this
table, set **Write rate** to 18000 in the catalog editor and run a SELECT on the
already indexed `recorded_at`; the module then reports `WRITE_AMPLIFICATION_REJECT`.
The built-in `sqlite_sensor_log` preset (900M rows, 18,000 changes/s, low
cardinality) is the zero-setup variant the existing sample README refers to.

## Mega catalog notes and engine limits

The importer mounts up to 256 databases, so the 200-database file mounts all
200 databases; the selective mount picker only appears above that cap. This
catalog is deliberately not a Quick Launch preset.

The browser sends the base tables plus their qualified aliases (about 6,000
entries for this file), and `analyzeBatch` now allows 8,192 tables per schema,
so the 12-table join can run as a batch with the declared DuckDB dialect. The
flat `computePlan` path still carries no database dialect metadata and may
auto-detect a row-store profile; the batch summary is authoritative for the
DuckDB verdict. The `computePlan` envelope is capped at 8 MiB, which this
catalog (including its qualified aliases) fits.

`duckdb_12table_schema.sql` is a small companion extract of `dw000` for a clean
single-dialect plan, the point lookup, and the 500-statement batch. The required
200-database / 2,002-table file is deliberately not reduced.

The same limits are exercised in Go by
`TestAnalyzeTwoHundredDatabases` and `TestAnalyzeAliasedHeavyCatalog` in
`backend/internal/batch/large_test.go`.
