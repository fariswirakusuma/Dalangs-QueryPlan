-- PostgreSQL 12-table order pipeline.
-- Large fact table orders.customer_id is deliberately unindexed; the other
-- foreign keys the workload needs are indexed for realism.
CREATE TABLE regions (
  region_id BIGSERIAL PRIMARY KEY,
  region_name TEXT NOT NULL,
  country_code CHAR(2) NOT NULL
);

CREATE TABLE stores (
  store_id BIGSERIAL PRIMARY KEY,
  region_id BIGINT NOT NULL,
  store_name TEXT NOT NULL,
  opened_at DATE NOT NULL
);

CREATE TABLE channels (
  channel_id BIGSERIAL PRIMARY KEY,
  channel_name TEXT NOT NULL,
  kind TEXT NOT NULL
);

CREATE TABLE customers (
  customer_id BIGSERIAL PRIMARY KEY,
  region_id BIGINT NOT NULL,
  email TEXT NOT NULL,
  full_name TEXT NOT NULL,
  profile JSONB
);

CREATE TABLE addresses (
  address_id BIGSERIAL PRIMARY KEY,
  customer_id BIGINT NOT NULL,
  city TEXT NOT NULL,
  postal_code TEXT NOT NULL
);

CREATE TABLE suppliers (
  supplier_id BIGSERIAL PRIMARY KEY,
  supplier_name TEXT NOT NULL,
  country_code CHAR(2) NOT NULL
);

CREATE TABLE products (
  product_id BIGSERIAL PRIMARY KEY,
  supplier_id BIGINT NOT NULL,
  sku TEXT NOT NULL,
  title TEXT NOT NULL,
  price_cents BIGINT NOT NULL
);

CREATE TABLE promotions (
  promotion_id BIGSERIAL PRIMARY KEY,
  code TEXT NOT NULL,
  discount_pct NUMERIC(5,2) NOT NULL,
  starts_at TIMESTAMPTZ NOT NULL,
  ends_at TIMESTAMPTZ NOT NULL
);

CREATE TABLE orders (
  order_id BIGSERIAL PRIMARY KEY,
  customer_id BIGINT NOT NULL,
  store_id BIGINT NOT NULL,
  channel_id BIGINT NOT NULL,
  promotion_id BIGINT,
  address_id BIGINT NOT NULL,
  status TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL,
  total_cents BIGINT NOT NULL
);

CREATE TABLE order_items (
  order_item_id BIGSERIAL PRIMARY KEY,
  order_id BIGINT NOT NULL,
  product_id BIGINT NOT NULL,
  quantity INTEGER NOT NULL,
  unit_price_cents BIGINT NOT NULL
);

CREATE TABLE shipments (
  shipment_id BIGSERIAL PRIMARY KEY,
  order_id BIGINT NOT NULL,
  carrier TEXT NOT NULL,
  status TEXT NOT NULL,
  shipped_at TIMESTAMPTZ
);

CREATE TABLE payments (
  id BIGSERIAL PRIMARY KEY,
  order_id BIGINT NOT NULL,
  method TEXT NOT NULL,
  amount_cents BIGINT NOT NULL,
  paid_at TIMESTAMPTZ
);

CREATE INDEX idx_stores_region ON stores (region_id);
CREATE UNIQUE INDEX idx_customers_email ON customers (email);
CREATE INDEX idx_customers_region ON customers (region_id);
CREATE INDEX idx_addresses_customer ON addresses (customer_id);
CREATE UNIQUE INDEX idx_products_sku ON products (sku);
CREATE INDEX idx_products_supplier ON products (supplier_id);
CREATE UNIQUE INDEX idx_promotions_code ON promotions (code);
CREATE INDEX idx_orders_store ON orders (store_id);
CREATE INDEX idx_orders_channel ON orders (channel_id);
CREATE INDEX idx_orders_promotion ON orders (promotion_id);
CREATE INDEX idx_orders_address ON orders (address_id);
CREATE INDEX idx_orders_created ON orders (created_at);
CREATE INDEX idx_order_items_order ON order_items (order_id);
CREATE INDEX idx_order_items_product ON order_items (product_id);
CREATE INDEX idx_shipments_order ON shipments (order_id);
CREATE INDEX idx_payments_order ON payments (order_id);
