-- DuckDB star-schema aggregate: COUNT(DISTINCT ...), arithmetic SUM, GROUP BY.
SELECT
  d.year,
  c.region,
  COUNT(DISTINCT f.order_id) AS total_orders,
  SUM(f.quantity * p.unit_price) AS gross_amount
FROM mart.fct_order_items f
JOIN mart.dim_date d ON f.date_key = d.date_key
JOIN mart.dim_customer c ON f.customer_id = c.customer_id
JOIN mart.dim_product p ON f.product_id = p.product_id
WHERE d.year = 2026
GROUP BY d.year, c.region
ORDER BY gross_amount DESC;
