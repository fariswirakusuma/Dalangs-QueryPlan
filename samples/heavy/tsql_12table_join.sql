-- SQL Server 12-table order pipeline with a non-SARGable date predicate.
-- YEAR(created_at) blocks a seek on idx_orders_created.
-- Expected bottleneck: NON_SARGABLE_PREDICATE.
SELECT o.order_id, c.full_name, oi.product_id, p.title, s.store_name,
       r.region_name, pr.code, sup.supplier_name, sh.status,
       ch.channel_name, a.city, pay.method
FROM [orders] o
JOIN [customers] c ON c.customer_id = o.customer_id
JOIN [order_items] oi ON oi.order_id = o.order_id
JOIN [products] p ON p.product_id = oi.product_id
JOIN [stores] s ON s.store_id = o.store_id
JOIN [regions] r ON r.region_id = s.region_id
JOIN [promotions] pr ON pr.promotion_id = o.promotion_id
JOIN [suppliers] sup ON sup.supplier_id = p.supplier_id
JOIN [shipments] sh ON sh.order_id = o.order_id
JOIN [channels] ch ON ch.channel_id = o.channel_id
JOIN [addresses] a ON a.address_id = o.address_id
JOIN [payments] pay ON pay.order_id = o.order_id
WHERE YEAR(o.created_at) = 2026
  AND o.status = 'OPEN';
