-- taruh di folder transform/

CREATE SCHEMA IF NOT EXISTS mart;

CREATE OR REPLACE TABLE mart.dim_date AS
WITH dates AS (
    SELECT DISTINCT CAST(order_date AS DATE) AS date_key
    FROM raw.orders
)
SELECT
    date_key,
    EXTRACT(YEAR FROM date_key)::INTEGER AS year,
    EXTRACT(QUARTER FROM date_key)::INTEGER AS quarter,
    EXTRACT(MONTH FROM date_key)::INTEGER AS month,
    EXTRACT(DAY FROM date_key)::INTEGER AS day,
    EXTRACT(DOW FROM date_key)::INTEGER AS day_of_week,
    CASE WHEN EXTRACT(DOW FROM date_key) IN (0, 6) THEN TRUE ELSE FALSE END AS is_weekend
FROM dates
ORDER BY date_key;

CREATE OR REPLACE TABLE mart.dim_customer AS
SELECT
    customer_id,
    full_name,
    city,
    province,
    tier,
    updated_at
FROM raw.customers;

CREATE OR REPLACE TABLE mart.dim_product AS
SELECT
    product_id,
    sku,
    product_name,
    category,
    CAST(unit_price AS DOUBLE) AS unit_price,
    updated_at
FROM raw.products;

-- TODO: Buat tabel `mart.fct_order_items`
