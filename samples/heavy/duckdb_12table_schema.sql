-- Companion 12-table DuckDB extract of dw000 from
-- duckdb_200db_2000tables.sql. Import this file to run
-- duckdb_12table_join.sql, duckdb_point_lookup.sql and batch_500_selects.sql
-- in the browser: the full 2,002-table catalog exceeds the flat 250-table
-- batch and 512 KiB Compute Plan limits.
ATTACH 'dw000.duckdb' AS dw000 (TYPE duckdb);
CREATE SCHEMA dw000.main;

CREATE OR REPLACE TABLE dw000.main.dw000_t00 (
  id BIGINT PRIMARY KEY,
  tenant_id BIGINT,
  created_at TIMESTAMP,
  amount DECIMAL(12,2)
);

CREATE OR REPLACE TABLE dw000.main.dw000_t01 (
  id BIGINT PRIMARY KEY,
  tenant_id BIGINT,
  created_at TIMESTAMP,
  amount DECIMAL(12,2)
);

CREATE OR REPLACE TABLE dw000.main.dw000_t02 (
  id BIGINT PRIMARY KEY,
  tenant_id BIGINT,
  created_at TIMESTAMP,
  amount DECIMAL(12,2)
);

CREATE OR REPLACE TABLE dw000.main.dw000_t03 (
  id BIGINT PRIMARY KEY,
  tenant_id BIGINT,
  created_at TIMESTAMP,
  amount DECIMAL(12,2)
);

CREATE OR REPLACE TABLE dw000.main.dw000_t04 (
  id BIGINT PRIMARY KEY,
  tenant_id BIGINT,
  created_at TIMESTAMP,
  amount DECIMAL(12,2)
);

CREATE OR REPLACE TABLE dw000.main.dw000_t05 (
  id BIGINT PRIMARY KEY,
  tenant_id BIGINT,
  created_at TIMESTAMP,
  amount DECIMAL(12,2)
);

CREATE OR REPLACE TABLE dw000.main.dw000_t06 (
  id BIGINT PRIMARY KEY,
  tenant_id BIGINT,
  created_at TIMESTAMP,
  amount DECIMAL(12,2)
);

CREATE OR REPLACE TABLE dw000.main.dw000_t07 (
  id BIGINT PRIMARY KEY,
  tenant_id BIGINT,
  created_at TIMESTAMP,
  amount DECIMAL(12,2)
);

CREATE OR REPLACE TABLE dw000.main.dw000_t08 (
  id BIGINT PRIMARY KEY,
  tenant_id BIGINT,
  created_at TIMESTAMP,
  amount DECIMAL(12,2)
);

CREATE OR REPLACE TABLE dw000.main.dw000_t09 (
  id BIGINT PRIMARY KEY,
  tenant_id BIGINT,
  created_at TIMESTAMP,
  amount DECIMAL(12,2)
);

CREATE OR REPLACE TABLE dw000.main.dw000_t10 (
  id BIGINT PRIMARY KEY,
  tenant_id BIGINT,
  created_at TIMESTAMP,
  amount DECIMAL(12,2)
);

CREATE OR REPLACE TABLE dw000.main.dw000_t11 (
  id BIGINT PRIMARY KEY,
  tenant_id BIGINT,
  created_at TIMESTAMP,
  amount DECIMAL(12,2)
);
