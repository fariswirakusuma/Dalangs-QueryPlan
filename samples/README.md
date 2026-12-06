# Sample SQL files

Fixtures for the catalog importer and the deterministic planner. Each schema was
parsed with `catalog.Parse`; each query compiles through `computePlan` (single
catalog) or `analyzeBatch` (the two-database file). Queries contain one
statement and avoid `ORDER BY`, `LIMIT`, `OFFSET`, and `TOP`, which the shipped
parser rejects.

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

## Heavy workloads

The `heavy/` directory holds opt-in fixtures for stress and regression demos: a
200-database DuckDB catalog, 10- and 12-table joins per dialect, a 500-statement
batch, destructive statements, and a primary-key lookup. They are not Quick
Launch presets, so the normal demo stays fast. See `heavy/README.md` for file
sizes, expected bottlenecks, and the exact import path.
