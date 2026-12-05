CREATE SCHEMA IF NOT EXISTS mart;

-- DuckDB cues: HUGEINT keys, STRUCT(...) and MAP(...) payload types.
CREATE OR REPLACE TABLE mart.dim_date AS
WITH date_spine AS (
  SELECT CAST(order_date AS DATE) AS date_key
  FROM raw.orders
)
SELECT
  date_key,
  EXTRACT(YEAR FROM date_key) AS year,
  EXTRACT(QUARTER FROM date_key) AS quarter,
  CASE
    WHEN EXTRACT(DOW FROM date_key) IN (0, 6) THEN TRUE
    ELSE FALSE
  END AS is_weekend
FROM date_spine
GROUP BY date_key, year, quarter, is_weekend;

CREATE OR REPLACE TABLE mart.dim_customer AS
SELECT customer_id, full_name, city, province, tier
FROM raw.customers;

CREATE OR REPLACE TABLE mart.dim_product AS
SELECT product_id, product_name, category, unit_price
FROM raw.products;

CREATE OR REPLACE TABLE mart.fct_order_items AS
SELECT
  oi.order_id,
  oi.customer_id,
  oi.product_id,
  CAST(oi.order_date AS DATE) AS order_date,
  CAST(oi.quantity AS HUGEINT) AS quantity,
  CAST(oi.unit_price_cents AS BIGINT) AS unit_price_cents
FROM raw.order_items oi;

CREATE OR REPLACE TABLE mart.fact_events AS
SELECT
  event_id,
  region,
  channel,
  status,
  amount_cents,
  event_ts,
  CAST(NULL AS MAP(VARCHAR, VARCHAR)) AS attrs
FROM raw.events;
