-- PostgreSQL · 10-table multi-query workload.
--
-- Import this file as a schema first: every CREATE TABLE carries a
-- `-- rows: N` directive so catalog.Parse keeps the published row counts.
-- Then load the same file as a query script to run the 36-query workload.
-- Nothing here executes against a database; every statement is simulated in
-- the Go Wasm worker on an ephemeral copy of the catalog.

-- rows: 50000000
CREATE TABLE customers (
  customer_id BIGINT NOT NULL,
  email TEXT NOT NULL,
  full_name TEXT,
  country TEXT,
  created_at TIMESTAMPTZ,
  PRIMARY KEY (customer_id)
);

-- rows: 120000000
CREATE TABLE addresses (
  address_id BIGINT NOT NULL,
  customer_id BIGINT,
  city TEXT,
  region TEXT,
  postal_code TEXT,
  PRIMARY KEY (address_id)
);

-- rows: 2000000
CREATE TABLE merchants (
  merchant_id BIGINT NOT NULL,
  name TEXT,
  country TEXT,
  onboarded_at TIMESTAMPTZ,
  PRIMARY KEY (merchant_id)
);

-- rows: 50000
CREATE TABLE warehouses (
  warehouse_id INT NOT NULL,
  name TEXT,
  region TEXT,
  capacity INT,
  PRIMARY KEY (warehouse_id)
);

-- rows: 25000
CREATE TABLE categories (
  category_id INT NOT NULL,
  name TEXT,
  parent_id INT,
  PRIMARY KEY (category_id)
);

-- rows: 10000000
CREATE TABLE products (
  product_id BIGINT NOT NULL,
  category_id INT,
  merchant_id BIGINT,
  sku TEXT,
  unit_price NUMERIC,
  created_at TIMESTAMPTZ,
  PRIMARY KEY (product_id)
);

-- rows: 5000000
CREATE TABLE promotions (
  promotion_id BIGINT NOT NULL,
  merchant_id BIGINT,
  code TEXT,
  discount_pct SMALLINT,
  starts_at TIMESTAMPTZ,
  ends_at TIMESTAMPTZ,
  PRIMARY KEY (promotion_id)
);

-- rows: 500000000
CREATE TABLE orders (
  order_id BIGINT NOT NULL,
  customer_id BIGINT,
  merchant_id BIGINT,
  promotion_id BIGINT,
  order_date TIMESTAMPTZ,
  status TEXT,
  total_cents BIGINT,
  PRIMARY KEY (order_id)
);

-- rows: 1200000000
CREATE TABLE order_items (
  order_item_id BIGINT NOT NULL,
  order_id BIGINT,
  product_id BIGINT,
  warehouse_id INT,
  quantity INT,
  unit_price NUMERIC,
  discount_cents BIGINT,
  PRIMARY KEY (order_item_id)
);

-- rows: 480000000
CREATE TABLE shipments (
  shipment_id BIGINT NOT NULL,
  order_id BIGINT,
  warehouse_id INT,
  carrier TEXT,
  shipped_at TIMESTAMPTZ,
  delivered_at TIMESTAMPTZ,
  status TEXT,
  PRIMARY KEY (shipment_id)
);

CREATE INDEX idx_products_category ON products (category_id);
CREATE INDEX idx_orders_customer ON orders (customer_id);
CREATE INDEX idx_orders_merchant ON orders (merchant_id);
CREATE INDEX idx_order_items_order ON order_items (order_id);
CREATE INDEX idx_shipments_order ON shipments (order_id);

-- =====================================================================
-- 1. Deep join analytics: 8-10 table joins
-- =====================================================================

-- 1.1 customer, address, merchant, promotion, line item, product, category,
-- warehouse, shipment and order in one plan.
SELECT o.order_id, c.email, o.total_cents, s.carrier
FROM orders o
JOIN customers c ON o.customer_id = c.customer_id
JOIN addresses a ON a.customer_id = c.customer_id
JOIN merchants m ON o.merchant_id = m.merchant_id
JOIN promotions pr ON o.promotion_id = pr.promotion_id
JOIN order_items oi ON oi.order_id = o.order_id
JOIN products p ON oi.product_id = p.product_id
JOIN categories cat ON p.category_id = cat.category_id
JOIN warehouses w ON oi.warehouse_id = w.warehouse_id
JOIN shipments s ON s.order_id = o.order_id
WHERE o.status = 'PAID' AND c.country = 'US' AND cat.name = 'Electronics' AND s.status = 'DELIVERED';

-- 1.2 same 10-table shape, promoted orders and a discount threshold.
SELECT o.order_id, o.total_cents, c.email, pr.code, s.carrier
FROM orders o
JOIN customers c ON o.customer_id = c.customer_id
JOIN addresses a ON a.customer_id = c.customer_id
JOIN merchants m ON o.merchant_id = m.merchant_id
JOIN promotions pr ON o.promotion_id = pr.promotion_id
JOIN order_items oi ON oi.order_id = o.order_id
JOIN products p ON oi.product_id = p.product_id
JOIN categories cat ON p.category_id = cat.category_id
JOIN warehouses w ON oi.warehouse_id = w.warehouse_id
JOIN shipments s ON s.order_id = o.order_id
WHERE o.status = 'SHIPPED' AND pr.discount_pct >= 25;

-- 1.3 eight-table revenue rollup by merchant country and category.
SELECT m.country, cat.name AS category, COUNT(*) AS line_items, SUM(oi.quantity * oi.unit_price) AS gross_cents
FROM orders o
JOIN customers c ON o.customer_id = c.customer_id
JOIN merchants m ON o.merchant_id = m.merchant_id
JOIN order_items oi ON oi.order_id = o.order_id
JOIN products p ON oi.product_id = p.product_id
JOIN categories cat ON p.category_id = cat.category_id
JOIN warehouses w ON oi.warehouse_id = w.warehouse_id
JOIN shipments s ON s.order_id = o.order_id
WHERE o.order_date >= '2026-01-01' AND w.region = 'EU'
GROUP BY m.country, cat.name
ORDER BY gross_cents DESC;

-- 1.4 eight-table delivered-revenue rollup through the address dimension.
SELECT c.country, a.region, COUNT(*) AS orders, SUM(o.total_cents) AS revenue
FROM orders o
JOIN customers c ON o.customer_id = c.customer_id
JOIN addresses a ON a.customer_id = c.customer_id
JOIN order_items oi ON oi.order_id = o.order_id
JOIN products p ON oi.product_id = p.product_id
JOIN categories cat ON p.category_id = cat.category_id
JOIN merchants m ON o.merchant_id = m.merchant_id
JOIN shipments s ON s.order_id = o.order_id
WHERE s.status = 'DELIVERED' AND cat.name = 'Books'
GROUP BY c.country, a.region
ORDER BY revenue DESC;

-- 1.5 nine-table promotion effectiveness, discount cents by merchant code.
SELECT m.name AS merchant, pr.code, COUNT(*) AS lines, SUM(oi.discount_cents) AS discount
FROM orders o
JOIN merchants m ON o.merchant_id = m.merchant_id
JOIN promotions pr ON o.promotion_id = pr.promotion_id
JOIN customers c ON o.customer_id = c.customer_id
JOIN order_items oi ON oi.order_id = o.order_id
JOIN products p ON oi.product_id = p.product_id
JOIN categories cat ON p.category_id = cat.category_id
JOIN warehouses w ON oi.warehouse_id = w.warehouse_id
JOIN shipments s ON s.order_id = o.order_id
WHERE pr.discount_pct >= 20 AND s.carrier = 'DHL'
GROUP BY m.name, pr.code
ORDER BY discount DESC;

-- 1.6 eight-table warehouse throughput by region and category.
SELECT w.region, cat.name AS category, COUNT(*) AS units
FROM warehouses w
JOIN order_items oi ON oi.warehouse_id = w.warehouse_id
JOIN products p ON oi.product_id = p.product_id
JOIN categories cat ON p.category_id = cat.category_id
JOIN orders o ON oi.order_id = o.order_id
JOIN merchants m ON o.merchant_id = m.merchant_id
JOIN customers c ON o.customer_id = c.customer_id
JOIN shipments s ON s.order_id = o.order_id
WHERE o.status = 'PAID' AND s.status = 'SHIPPED'
GROUP BY w.region, cat.name
ORDER BY units DESC;

-- 1.7 ten-table customer timeline with a bounded promotion window.
SELECT c.customer_id, c.email, a.city, m.country, pr.code, p.sku, w.name AS warehouse, s.carrier
FROM customers c
JOIN addresses a ON a.customer_id = c.customer_id
JOIN orders o ON o.customer_id = c.customer_id
JOIN merchants m ON o.merchant_id = m.merchant_id
JOIN promotions pr ON o.promotion_id = pr.promotion_id
JOIN order_items oi ON oi.order_id = o.order_id
JOIN products p ON oi.product_id = p.product_id
JOIN categories cat ON p.category_id = cat.category_id
JOIN warehouses w ON oi.warehouse_id = w.warehouse_id
JOIN shipments s ON s.order_id = o.order_id
WHERE cat.name = 'Home' AND pr.discount_pct BETWEEN 10 AND 30;

-- 1.8 nine-table carrier book-of-business grouped by category and country.
SELECT cat.name, m.country, s.carrier, COUNT(*) AS shipments, SUM(o.total_cents) AS booked
FROM shipments s
JOIN orders o ON s.order_id = o.order_id
JOIN merchants m ON o.merchant_id = m.merchant_id
JOIN order_items oi ON oi.order_id = o.order_id
JOIN products p ON oi.product_id = p.product_id
JOIN categories cat ON p.category_id = cat.category_id
JOIN warehouses w ON s.warehouse_id = w.warehouse_id
JOIN customers c ON o.customer_id = c.customer_id
JOIN promotions pr ON o.promotion_id = pr.promotion_id
WHERE s.status = 'DELIVERED' AND o.order_date >= '2026-01-01'
GROUP BY cat.name, m.country, s.carrier
ORDER BY booked DESC;

-- =====================================================================
-- 2. OLTP point lookups
-- =====================================================================

-- 2.1 primary-key lookup on the largest table.
SELECT order_id, customer_id, status, total_cents FROM orders WHERE order_id = 918273641;

-- 2.2 unindexed email lookup (customers.email has no index).
SELECT customer_id, full_name, country FROM customers WHERE email = 'ada@example.com';

-- 2.3 unindexed merchant lookup on products.
SELECT product_id, sku, unit_price FROM products WHERE merchant_id = 4242 AND sku = 'SKU-7391';

-- 2.4 order plus its line items by order id.
SELECT o.order_id, o.status, oi.order_item_id, oi.quantity, oi.unit_price
FROM orders o
JOIN order_items oi ON oi.order_id = o.order_id
WHERE o.order_id = 4815162342;

-- 2.5 shipment lookup by order id.
SELECT shipment_id, carrier, status, shipped_at FROM shipments WHERE order_id = 4815162342;

-- 2.6 line-item primary-key lookup.
SELECT order_item_id, order_id, quantity FROM order_items WHERE order_item_id = 7391;

-- =====================================================================
-- 3. Reporting scans: GROUP BY / ORDER BY
-- =====================================================================

-- 3.1 order status rollup.
SELECT status, COUNT(*) AS orders, SUM(total_cents) AS gross
FROM orders
GROUP BY status
ORDER BY gross DESC;

-- 3.2 customer count by country.
SELECT country, COUNT(*) AS customers
FROM customers
GROUP BY country
ORDER BY customers DESC;

-- 3.3 product breadth and average price by merchant.
SELECT merchant_id, COUNT(*) AS products, AVG(unit_price) AS avg_price
FROM products
GROUP BY merchant_id
ORDER BY products DESC;

-- 3.4 line-item volume by order.
SELECT order_id, SUM(quantity) AS units, SUM(quantity * unit_price) AS gross
FROM order_items
GROUP BY order_id
ORDER BY units DESC;

-- 3.5 shipment count by carrier and status.
SELECT carrier, status, COUNT(*) AS shipments
FROM shipments
GROUP BY carrier, status
ORDER BY shipments DESC;

-- 3.6 category price range.
SELECT category_id, COUNT(*) AS products, MAX(unit_price) AS max_price
FROM products
GROUP BY category_id
ORDER BY products DESC;

-- =====================================================================
-- 4. Non-SARGable predicates
-- =====================================================================

-- 4.1 function on the indexed-filter column defeats a range scan.
SELECT order_id, order_date, total_cents, status
FROM orders
WHERE YEAR(order_date) = 2026 AND status = 'PAID';

-- 4.2 lower-cased email comparison cannot use a btree index on the raw value.
SELECT customer_id, email, country FROM customers WHERE LOWER(email) = 'ada@example.com' AND country = 'AU';

-- 4.3 date cast wraps the timestamp before comparison (the shipped planner
-- rejects DATE_TRUNC('month', order_date), so the cast keeps the same shape).
SELECT order_id, order_date, total_cents
FROM orders
WHERE CAST(order_date AS DATE) = '2026-01-01';

-- 4.4 upper-cased country comparison on a text column.
SELECT customer_id, full_name, country FROM customers WHERE UPPER(country) = 'US' AND created_at >= '2026-01-01';

-- =====================================================================
-- 5. Multi-statement sequences
-- =====================================================================

-- sequence: paid-order maintenance
UPDATE orders SET status = 'PAID' WHERE order_id = 918273641 AND status = 'PENDING';
DELETE FROM order_items WHERE order_id = 918273641 AND quantity = 0;
SELECT order_id, status, total_cents FROM orders WHERE order_id = 918273641;

-- sequence: read-only cross-check
SELECT order_id, customer_id, total_cents FROM orders WHERE order_id = 4815162342;
SELECT shipment_id, carrier, status FROM shipments WHERE order_id = 4815162342;
SELECT order_item_id, product_id, quantity FROM order_items WHERE order_id = 4815162342;

-- sequence: investigate then promote
SELECT o.order_id, o.status, oi.product_id, oi.quantity
FROM orders o
JOIN order_items oi ON oi.order_id = o.order_id
WHERE o.order_id = 739104825;
UPDATE orders SET status = 'SHIPPED' WHERE order_id = 739104825;
SELECT order_id, status, total_cents FROM orders WHERE order_id = 739104825;

-- sequence: primary-key repair
UPDATE orders SET total_cents = 4999 WHERE order_id = 918273642;
SELECT order_id, total_cents, status FROM orders WHERE order_id = 918273642;
SELECT COUNT(*) AS pending FROM orders WHERE status = 'PENDING';

-- =====================================================================
-- 6. Nested selects, CTE, window, and special DML/DDL forms
-- =====================================================================

-- 6.1 correlated scalar subquery in the select list + IN (SELECT ...).
SELECT o.order_id, c.email, o.total_cents,
       (SELECT COUNT(*) FROM order_items oi2 WHERE oi2.order_id = o.order_id) AS item_count
FROM orders o
JOIN customers c ON c.customer_id = o.customer_id
WHERE o.status = 'PAID'
  AND o.order_id IN (SELECT oi3.order_id FROM order_items oi3 WHERE oi3.product_id = 5005);

-- 6.2 CTE + window function + scalar subquery.
WITH recent AS (
  SELECT order_id, customer_id, total_cents, order_date
  FROM orders
  WHERE order_date >= '2026-01-01'
)
SELECT r.order_id, c.email, r.total_cents,
       ROW_NUMBER() OVER (PARTITION BY c.country ORDER BY r.total_cents DESC) AS rn
FROM recent r
JOIN customers c ON c.customer_id = r.customer_id
WHERE r.total_cents > (SELECT AVG(total_cents) FROM orders);

-- 6.3 EXISTS subquery.
SELECT o.order_id, o.total_cents
FROM orders o
WHERE EXISTS (SELECT 1 FROM shipments s WHERE s.order_id = o.order_id AND s.status = 'DELIVERED')
  AND o.status = 'PAID';

-- sequence: update with nested IN -> select
UPDATE orders SET status = 'PAID'
WHERE order_id IN (SELECT order_id FROM order_items WHERE product_id = 5005);
SELECT o.order_id, o.status, o.total_cents,
       (SELECT COUNT(*) FROM shipments s WHERE s.order_id = o.order_id) AS shipment_count
FROM orders o
WHERE o.order_id IN (SELECT order_id FROM order_items WHERE product_id = 5005);

-- sequence: insert ... select -> insert ... on conflict
INSERT INTO shipments (shipment_id, order_id, warehouse_id, carrier, shipped_at, delivered_at, status)
SELECT 9100 + order_id, order_id, 7, 'DHL', '2026-01-02', '2026-01-05', 'DELIVERED'
FROM orders WHERE order_id = 4815162342;
INSERT INTO shipments (shipment_id, order_id, warehouse_id, carrier, shipped_at, delivered_at, status)
VALUES (9200, 4815162343, 7, 'DHL', '2026-01-02', '2026-01-05', 'DELIVERED')
ON CONFLICT (shipment_id) DO UPDATE SET status = 'DELIVERED';

-- sequence: create or replace view -> select from it with a scalar subquery
CREATE OR REPLACE VIEW v_multi_active AS
SELECT o.order_id, c.email,
       (SELECT COUNT(*) FROM order_items oi WHERE oi.order_id = o.order_id) AS items
FROM orders o
JOIN customers c ON c.customer_id = o.customer_id
WHERE o.status = 'PAID';
SELECT v.order_id, v.email, v.items
FROM v_multi_active v
WHERE v.items > (SELECT AVG(items) FROM v_multi_active);

-- 6.4 CROSS JOIN is accepted and costed as a Cartesian product.
SELECT o.order_id, w.warehouse_id
FROM orders o CROSS JOIN warehouses w
WHERE o.order_id = 4815162342;

-- 6.5 FULL JOIN is accepted; null extension is approximated in the cost.
SELECT o.order_id, s.shipment_id
FROM orders o FULL JOIN shipments s ON s.order_id = o.order_id
WHERE o.order_id = 4815162342;

-- 6.6 correlated predicate inside JOIN ... ON.
SELECT o.order_id
FROM orders o
JOIN shipments s ON s.order_id = o.order_id
  AND EXISTS (SELECT 1 FROM order_items oi WHERE oi.order_id = o.order_id)
WHERE o.status = 'PAID';
