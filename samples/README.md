# Sample SQL files

Fixtures for the catalog importer and the deterministic planner. Each schema was
parsed with `catalog.Parse`; each query compiles through `computePlan` (single
catalog) or `analyzeBatch` (the two-database and multi-query files). The
single-query fixtures contain one statement and avoid `ORDER BY`, `LIMIT`,
`OFFSET`, and `TOP`, which the single-statement path can reject; the
multi-query workload is a batch by design.

| File | Engine | Type | Expected bottleneck | How to use |
| --- | --- | --- | --- | --- |
| `mysql_restaurant_schema.sql` | MySQL (InnoDB) | Schema | — | `Catalog → Import or attach schema → Upload files → Import files` |
| `mysql_restaurant_query.sql` | MySQL (InnoDB) | Query | `MISSING_INDEX` (stats-dependent) | `Query → Load query .sql → Compute Plan` |
| `postgres_enrollment_schema.sql` | PostgreSQL | Schema | — | Import as above |
| `postgres_selective_join.sql` | PostgreSQL | Query | `MISSING_INDEX` | `Query → Load query .sql → Compute Plan` |
| `postgres_cte_report.sql` | PostgreSQL | Query | `NONE` (CTE + aggregation) | `Query → Load query .sql → Compute Plan` |
| `duckdb_star_schema.sql` | DuckDB (columnar) | CTAS schema | — | Import as above |
| `duckdb_events_query.sql` | DuckDB (columnar) | Query (`COUNT(DISTINCT)`, arithmetic `SUM`, `CAST` join) | `FULL_SCAN_OPTIMAL` | `Query → Load query .sql → Compute Plan` |
| `sqlite_sensor_schema.sql` | SQLite | Schema | — | Import as above |
| `sqlite_telemetry_query.sql` | SQLite | Query | `WRITE_AMPLIFICATION_REJECT` | `Query → Load query .sql → Compute Plan` |
| `tsql_orders_schema.sql` | SQL Server | Schema | — | Import as above |
| `tsql_year_filter.sql` | SQL Server | Query | `NON_SARGABLE_PREDICATE` | `Query → Load query .sql → Compute Plan` |
| `mixed_schema_seed.sql` | Mixed demo | Seed | `NONE` (demo) | Import; only the two `CREATE TABLE` statements become tables |
| `multi_database_federation.sql` | PostgreSQL + DuckDB (declared) | Federation DDL | — | Import; 3-part names map to databases/schemas |
| `multi_database_query.sql` | PostgreSQL + DuckDB (declared) | Federation query | `FULL_SCAN_OPTIMAL` · cross-database | Import the DDL, then run the batch analyzer |
| `multi_query_workload.sql` | PostgreSQL | Schema + 45-query batch | `MIXED` (JOIN / POINT / SCAN / NON-SARGABLE / WRITE / NESTED) | Import as schema, then `Query → Load query .sql` with the same file; or use the one-click preset `PostgreSQL · 10-Table Multi-Query Batch` |
| `csv_sensor_readings.csv` | Engine-neutral | CSV | — | Import as a CSV table named `csv_sensor_readings` (from the filename) |

The bottleneck column is the workload scenario, not a promise: DDL import starts
with default estimates (10,000 rows, no write rate). `WRITE_AMPLIFICATION_REJECT`
needs a write-heavy table, as the built-in `sqlite_sensor_log` preset provides;
`FULL_SCAN_OPTIMAL` on DuckDB follows from the columnar profile when the database
dialect is `duckdb`. The MySQL query begins with a comment, which the batch
analyzer does not treat as part of the statement; use **Compute Plan** for it.

The federation file declares `oltp_pg` and `dw_duckdb` with `CREATE DATABASE`,
which the importer maps to databases and the 3-part table names to schemas.
`Compute Plan` uses a flat catalog and cannot resolve those 3-part names, so run
the federation query through the batch analyzer instead.

## Multi-query workload

`multi_query_workload.sql` is one PostgreSQL file with a 10-table schema
(`customers` 50M, `addresses` 120M, `merchants` 2M, `warehouses` 50K,
`categories` 25K, `products` 10M, `promotions` 5M, `orders` 500M,
`order_items` 1.2B, `shipments` 480M) followed by 45 statements: deep joins,
OLTP point lookups, reporting scans, non-SARGable predicates, nested selects,
CTEs, window functions, EXISTS/scalar subqueries, `INSERT ... SELECT`,
`ON CONFLICT`, `CREATE OR REPLACE VIEW`, and four
multi-statement sequences. Import it as a schema so the `-- rows: N` directives
keep the real row counts, then use **Load query .sql** with the same file. The
one-click preset **PostgreSQL · 10-Table Multi-Query Batch** ships the same
10-table catalog with a 12-statement mixed batch: nested select + `IN (SELECT)`,
9-table join, CTE + window + scalar subquery, `EXISTS`, `UPDATE`/`DELETE` with
nested subqueries, `INSERT ... SELECT`, `ON CONFLICT`, `CREATE VIEW`, and
`HAVING` + `UNION ALL`.

**Compute Plan** runs a batch of every statement in the editor. Telemetry &
Audit → **WASM & BATCH TELEMETRY** → **BATCH ANALYSIS** reports the statement
count and the top-K `PlanSummary`. Nothing is executed against a database: the
Wasm engine simulates each statement on an ephemeral catalog copy, and DML is
classified and simulated, never run.

## Heavy workloads

The `heavy/` directory holds opt-in fixtures for stress and regression demos: a
200-database DuckDB catalog, 10- and 12-table joins per dialect, a 500-statement
batch, destructive statements, and a primary-key lookup. They are not Quick
Launch presets, so the normal demo stays fast. See `heavy/README.md` for file
sizes, expected bottlenecks, and the exact import path.
