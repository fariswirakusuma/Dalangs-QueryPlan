SELECT [order_id], [customer_id], [total_cents]
FROM [orders]
WHERE YEAR([order_date]) = 2026
  AND [status] = 'OPEN';
