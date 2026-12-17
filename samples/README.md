# Sample SQL files

Fixtures for the catalog importer and deterministic planner. Each schema parses with `catalog.Parse`; each query compiles through `computePlan` (single catalog) or `analyzeBatch` (two-database and multi-query files). Single-query fixtures contain one statement and avoid `ORDER BY`, `LIMIT`, `OFFSET`, and `TOP` (which the single-statement path can reject); the multi-query workload is a batch by design.

**Usage:** schema files → `Catalog → Import or attach schema → Upload files → Import files`; query files → `Query → Load query .sql → Compute Plan` (federation and multi-query files → batch analyzer). Nothing executes against a database.

| File | Engine | Type | Expected bottleneck |
| --- | --- | --- | --- |
| `mysql_restaurant_schema.sql` | MySQL (InnoDB) | Schema | — |
| `mysql_restaurant_query.sql` | MySQL (InnoDB) | Query | `MISSING_INDEX` (stats-dependent) |
| `postgres_enrollment_schema.sql` | PostgreSQL | Schema | — |
| `postgres_selective_join.sql` | PostgreSQL | Query | `MISSING_INDEX` |
| `postgres_cte_report.sql` | PostgreSQL | Query | `NONE` (CTE + aggregation) |
| `duckdb_star_schema.sql` | DuckDB (columnar) | CTAS schema | — |
| `duckdb_events_query.sql` | DuckDB (columnar) | Query (`COUNT(DISTINCT)`, arithmetic `SUM`, `CAST` join) | `FULL_SCAN_OPTIMAL` |
| `sqlite_sensor_schema.sql` | SQLite | Schema | — |
| `sqlite_telemetry_query.sql` | SQLite | Query | `WRITE_AMPLIFICATION_REJECT` |
| `tsql_orders_schema.sql` | SQL Server | Schema | — |
| `tsql_year_filter.sql` | SQL Server | Query | `NON_SARGABLE_PREDICATE` |
| `mixed_schema_seed.sql` | Mixed demo | Seed | `NONE` (demo; only two `CREATE TABLE` become tables) |
| `multi_database_federation.sql` | PostgreSQL + DuckDB (declared) | Federation DDL | — (3-part names map to databases/schemas) |
| `multi_database_query.sql` | PostgreSQL + DuckDB (declared) | Federation query | `FULL_SCAN_OPTIMAL` · cross-database |
| `multi_query_workload.sql` | PostgreSQL | Schema + 48-query batch | `MIXED` (JOIN / POINT / SCAN / NON-SARGABLE / WRITE / NESTED) |
| `csv_sensor_readings.csv` | Engine-neutral | CSV | — (table named `csv_sensor_readings` from filename) |

The bottleneck column is the workload scenario, not a promise: DDL import starts with default estimates (10,000 rows, no write rate). `WRITE_AMPLIFICATION_REJECT` needs a write-heavy table (as `sqlite_sensor_log` provides); DuckDB `FULL_SCAN_OPTIMAL` follows from the columnar profile when the database dialect is `duckdb`. The MySQL query begins with a comment; the batch analyzer does not treat it as part of the statement, so use **Compute Plan** for it. The federation file declares `oltp_pg` and `dw_duckdb` via `CREATE DATABASE`; `Compute Plan` uses a flat catalog and cannot resolve 3-part names, so run its query through the batch analyzer.

## Multi-query workload

`multi_query_workload.sql` is one PostgreSQL file with a 10-table schema (`customers` 50M, `addresses` 120M, `merchants` 2M, `warehouses` 50K, `categories` 25K, `products` 10M, `promotions` 5M, `orders` 500M, `order_items` 1.2B, `shipments` 480M) followed by 48 statements: deep joins, OLTP point lookups, reporting scans, non-SARGable predicates, nested selects, CTEs, window functions, EXISTS/scalar subqueries, `INSERT ... SELECT`, `ON CONFLICT`, `CREATE OR REPLACE VIEW`, and four multi-statement sequences. Import as a schema so `-- rows: N` directives keep real row counts, then use **Load query .sql** with the same file. The one-click preset **PostgreSQL · 10-Table Multi-Query Batch** ships the same catalog with a 12-statement mixed batch: nested select + `IN (SELECT)`, 9-table join, CTE + window + scalar subquery, `EXISTS`, `UPDATE`/`DELETE` with nested subqueries, `INSERT ... SELECT`, `ON CONFLICT`, `CREATE VIEW`, and `HAVING` + `UNION ALL`.

**Compute Plan** runs a batch of every statement in the editor. **Telemetry & Audit → Telemetry → Batch Analysis** reports statement count and top-K `PlanSummary`. Nothing executes against a database: the Wasm engine simulates each statement on an ephemeral catalog copy, and DML is classified and simulated, never run.

## Heavy workloads

`samples/heavy/` holds opt-in stress/regression fixtures: a 200-database / 2,002-table DuckDB catalog, 10- and 12-table joins per dialect, a 500-statement batch, destructive statements, and a primary-key lookup. They are not Quick Launch presets, keeping the normal demo fast. Sizes, expected bottlenecks, and exact import path: [`heavy/README.md`](heavy/README.md).
