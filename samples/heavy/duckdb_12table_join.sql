-- DuckDB 12-table join against the dw000 catalog.
-- Import duckdb_12table_schema.sql (the 12-table extract) before running this.
-- t00 is the fact-ish table: tenant_id and amount are deliberately unindexed.
SELECT t00.id, t01.id, t02.id, t03.id, t04.id, t05.id, t06.id, t07.id, t08.id, t09.id, t10.id, t11.id
FROM dw000.main.dw000_t00 t00
JOIN dw000.main.dw000_t01 t01 ON t01.id = t00.tenant_id
JOIN dw000.main.dw000_t02 t02 ON t02.id = t00.tenant_id
JOIN dw000.main.dw000_t03 t03 ON t03.id = t00.tenant_id
JOIN dw000.main.dw000_t04 t04 ON t04.id = t00.tenant_id
JOIN dw000.main.dw000_t05 t05 ON t05.id = t00.tenant_id
JOIN dw000.main.dw000_t06 t06 ON t06.id = t00.tenant_id
JOIN dw000.main.dw000_t07 t07 ON t07.id = t00.tenant_id
JOIN dw000.main.dw000_t08 t08 ON t08.id = t00.tenant_id
JOIN dw000.main.dw000_t09 t09 ON t09.id = t00.tenant_id
JOIN dw000.main.dw000_t10 t10 ON t10.id = t00.tenant_id
JOIN dw000.main.dw000_t11 t11 ON t11.id = t00.tenant_id
WHERE t00.tenant_id = 4242
  AND t00.amount > 100.00
  AND t00.created_at >= '2026-01-01 00:00:00';
