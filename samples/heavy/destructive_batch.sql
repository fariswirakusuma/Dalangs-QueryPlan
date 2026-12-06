-- Destructive batch: load this after postgres_12table_schema.sql.
-- Four statements are destructive and one is an efficient primary-key write.
-- Nothing executes; the batch classifies each effect and stops at confirmation.
TRUNCATE TABLE orders;

DROP TABLE order_items;

DELETE FROM payments;

ALTER TABLE customers DROP COLUMN email;

DELETE FROM payments WHERE id = 424242;
