SELECT o.order_id, o.status, f.region, f.revenue_cents
FROM oltp_pg.public.orders o
JOIN dw_duckdb.public.fact_orders f ON f.order_id = o.order_id
WHERE o.status = 'PAID'
  AND o.ordered_at >= '2026-01-01 00:00:00+00';
