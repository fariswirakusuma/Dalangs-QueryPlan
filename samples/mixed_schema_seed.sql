-- Demo seed: only the two CREATE TABLE statements become catalog tables.
CREATE TABLE demo_customer (
  customer_id INTEGER PRIMARY KEY,
  customer_name TEXT NOT NULL
);

CREATE TABLE demo_order (
  order_id INTEGER PRIMARY KEY,
  customer_id INTEGER NOT NULL,
  amount_cents INTEGER NOT NULL
);

INSERT INTO demo_customer (customer_id, customer_name)
VALUES (1, 'Ada'), (2, 'Grace');

INSERT INTO demo_order (order_id, customer_id, amount_cents)
VALUES (10, 1, 4200), (11, 2, 9900);

SELECT customer_id, customer_name FROM demo_customer;

-- Destructive on purpose: the importer never executes it.
-- DROP TABLE IF EXISTS demo_order;
