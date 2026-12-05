-- DuckDB star-schema aggregate: COUNT(DISTINCT ...), arithmetic SUM, GROUP BY.
SELECT
    d.year,
    d.quarter,
    c.province,
    c.tier,
    p.category,
    COUNT(DISTINCT f.order_id) AS total_orders,
    SUM(f.quantity) AS total_units_sold,
    SUM(f.quantity * p.unit_price) AS gross_revenue
FROM mart.fct_order_items f
JOIN mart.dim_date d
    ON CAST(f.order_date AS DATE) = d.date_key
JOIN mart.dim_customer c
    ON f.customer_id = c.customer_id
JOIN mart.dim_product p
    ON f.product_id = p.product_id
WHERE d.year = 2026
  AND d.is_weekend = FALSE
  AND c.tier IN ('GOLD', 'PLATINUM')
GROUP BY
    d.year,
    d.quarter,
    c.province,
    c.tier,
    p.category
ORDER BY gross_revenue DESC;
