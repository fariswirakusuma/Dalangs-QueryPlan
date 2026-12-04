-- Multi-join restaurant workload: completed orders in December 2026.
SELECT
  o.order_id,
  c.customer_name,
  d.dining_id,
  w.waiter_name,
  m.manager_name,
  o.order_status,
  o.ordered_at
FROM orders o
JOIN customer c ON o.customer_id = c.customer_id
JOIN dining d ON o.dining_id = d.dining_id
JOIN waiter w ON d.waiter_id = w.waiter_id
JOIN manager m ON w.manager_id = m.manager_id
WHERE o.order_status = 'COMPLETED'
  AND o.ordered_at >= '2026-12-01 00:00:00';
