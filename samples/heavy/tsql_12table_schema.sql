-- SQL Server 12-table order pipeline: IDENTITY, NVARCHAR and DATETIME2 cues.
-- orders.created_at is indexed, but tsql_12table_join.sql wraps it in YEAR(),
-- so the predicate is not SARGable and cannot start a seek.
CREATE TABLE regions (
  region_id BIGINT IDENTITY(1,1) PRIMARY KEY,
  region_name NVARCHAR(80) NOT NULL,
  country_code NVARCHAR(2) NOT NULL
);

CREATE TABLE stores (
  store_id BIGINT IDENTITY(1,1) PRIMARY KEY,
  region_id BIGINT NOT NULL,
  store_name NVARCHAR(120) NOT NULL,
  opened_at DATE NOT NULL
);

CREATE TABLE channels (
  channel_id BIGINT IDENTITY(1,1) PRIMARY KEY,
  channel_name NVARCHAR(60) NOT NULL,
  kind NVARCHAR(20) NOT NULL
);

CREATE TABLE customers (
  customer_id BIGINT IDENTITY(1,1) PRIMARY KEY,
  region_id BIGINT NOT NULL,
  email NVARCHAR(190) NOT NULL,
  full_name NVARCHAR(120) NOT NULL
);

CREATE TABLE addresses (
  address_id BIGINT IDENTITY(1,1) PRIMARY KEY,
  customer_id BIGINT NOT NULL,
  city NVARCHAR(80) NOT NULL,
  postal_code NVARCHAR(20) NOT NULL
);

CREATE TABLE suppliers (
  supplier_id BIGINT IDENTITY(1,1) PRIMARY KEY,
  supplier_name NVARCHAR(120) NOT NULL,
  country_code NVARCHAR(2) NOT NULL
);

CREATE TABLE products (
  product_id BIGINT IDENTITY(1,1) PRIMARY KEY,
  supplier_id BIGINT NOT NULL,
  sku NVARCHAR(64) NOT NULL,
  title NVARCHAR(160) NOT NULL,
  price_cents BIGINT NOT NULL
);

CREATE TABLE promotions (
  promotion_id BIGINT IDENTITY(1,1) PRIMARY KEY,
  code NVARCHAR(40) NOT NULL,
  discount_pct DECIMAL(5,2) NOT NULL,
  starts_at DATETIME2 NOT NULL,
  ends_at DATETIME2 NOT NULL
);

CREATE TABLE orders (
  order_id BIGINT IDENTITY(1,1) PRIMARY KEY,
  customer_id BIGINT NOT NULL,
  store_id BIGINT NOT NULL,
  channel_id BIGINT NOT NULL,
  promotion_id BIGINT,
  address_id BIGINT NOT NULL,
  status NVARCHAR(16) NOT NULL,
  created_at DATETIME2 NOT NULL,
  total_cents BIGINT NOT NULL
);

CREATE TABLE order_items (
  order_item_id BIGINT IDENTITY(1,1) PRIMARY KEY,
  order_id BIGINT NOT NULL,
  product_id BIGINT NOT NULL,
  quantity INT NOT NULL,
  unit_price_cents BIGINT NOT NULL
);

CREATE TABLE shipments (
  shipment_id BIGINT IDENTITY(1,1) PRIMARY KEY,
  order_id BIGINT NOT NULL,
  carrier NVARCHAR(60) NOT NULL,
  status NVARCHAR(20) NOT NULL,
  shipped_at DATETIME2
);

CREATE TABLE payments (
  id BIGINT IDENTITY(1,1) PRIMARY KEY,
  order_id BIGINT NOT NULL,
  method NVARCHAR(24) NOT NULL,
  amount_cents BIGINT NOT NULL,
  paid_at DATETIME2
);

CREATE INDEX idx_stores_region ON stores (region_id);
CREATE UNIQUE INDEX idx_customers_email ON customers (email);
CREATE INDEX idx_addresses_customer ON addresses (customer_id);
CREATE UNIQUE INDEX idx_products_sku ON products (sku);
CREATE INDEX idx_products_supplier ON products (supplier_id);
CREATE UNIQUE INDEX idx_promotions_code ON promotions (code);
CREATE INDEX idx_orders_customer ON orders (customer_id);
CREATE INDEX idx_orders_store ON orders (store_id);
CREATE INDEX idx_orders_channel ON orders (channel_id);
CREATE INDEX idx_orders_promotion ON orders (promotion_id);
CREATE INDEX idx_orders_address ON orders (address_id);
CREATE INDEX idx_orders_created ON orders (created_at);
CREATE INDEX idx_order_items_order ON order_items (order_id);
CREATE INDEX idx_order_items_product ON order_items (product_id);
CREATE INDEX idx_shipments_order ON shipments (order_id);
CREATE INDEX idx_payments_order ON payments (order_id);
