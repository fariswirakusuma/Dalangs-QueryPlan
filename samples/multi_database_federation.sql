CREATE DATABASE oltp_pg;
CREATE DATABASE dw_duckdb;

CREATE TABLE oltp_pg.public.orders (
  order_id BIGINT PRIMARY KEY,
  customer_id BIGINT NOT NULL,
  ordered_at TIMESTAMPTZ NOT NULL,
  status TEXT NOT NULL
);

CREATE TABLE dw_duckdb.public.fact_orders (
  order_id BIGINT NOT NULL,
  region TEXT NOT NULL,
  quantity HUGEINT NOT NULL,
  revenue_cents BIGINT NOT NULL
);
