-- PostgreSQL 12-table order pipeline.
-- o.customer_id is the unindexed fact-table filter; oi.quantity is a second
-- unindexed predicate. Expected bottleneck: MISSING_INDEX on orders.customer_id.
SELECT o.order_id, c.full_name, oi.product_id, p.title, s.store_name,
       r.region_name, pr.code, sup.supplier_name, sh.status,
       ch.channel_name, a.city, pay.method
FROM orders o
JOIN customers c ON c.customer_id = o.customer_id
JOIN order_items oi ON oi.order_id = o.order_id
JOIN products p ON p.product_id = oi.product_id
JOIN stores s ON s.store_id = o.store_id
JOIN regions r ON r.region_id = s.region_id
JOIN promotions pr ON pr.promotion_id = o.promotion_id
JOIN suppliers sup ON sup.supplier_id = p.supplier_id
JOIN shipments sh ON sh.order_id = o.order_id
JOIN channels ch ON ch.channel_id = o.channel_id
JOIN addresses a ON a.address_id = o.address_id
JOIN payments pay ON pay.order_id = o.order_id
WHERE o.customer_id = 424242
  AND o.created_at >= '2026-01-01 00:00:00+00'
  AND oi.quantity = 7;
