-- MySQL 10-table InnoDB order pipeline.
-- order_lines.product_id is deliberately unindexed on the large line table;
-- every other foreign key this workload needs carries a secondary index.
CREATE TABLE `regions` (
  `region_id` BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  `region_name` VARCHAR(80) NOT NULL,
  `country_code` CHAR(2) NOT NULL,
  PRIMARY KEY (`region_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE `stores` (
  `store_id` BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  `region_id` BIGINT UNSIGNED NOT NULL,
  `store_name` VARCHAR(120) NOT NULL,
  `opened_at` DATE NOT NULL,
  PRIMARY KEY (`store_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE `channels` (
  `channel_id` BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  `channel_name` VARCHAR(60) NOT NULL,
  `kind` VARCHAR(20) NOT NULL,
  PRIMARY KEY (`channel_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE `customers` (
  `customer_id` BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  `region_id` BIGINT UNSIGNED NOT NULL,
  `email` VARCHAR(190) NOT NULL,
  `full_name` VARCHAR(120) NOT NULL,
  PRIMARY KEY (`customer_id`),
  UNIQUE KEY `uk_customers_email` (`email`),
  KEY `ix_customers_region` (`region_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE `addresses` (
  `address_id` BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  `customer_id` BIGINT UNSIGNED NOT NULL,
  `city` VARCHAR(80) NOT NULL,
  `postal_code` VARCHAR(20) NOT NULL,
  PRIMARY KEY (`address_id`),
  KEY `ix_addresses_customer` (`customer_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE `suppliers` (
  `supplier_id` BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  `supplier_name` VARCHAR(120) NOT NULL,
  `country_code` CHAR(2) NOT NULL,
  PRIMARY KEY (`supplier_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE `products` (
  `product_id` BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  `supplier_id` BIGINT UNSIGNED NOT NULL,
  `sku` VARCHAR(64) NOT NULL,
  `title` VARCHAR(160) NOT NULL,
  `price_cents` BIGINT NOT NULL,
  PRIMARY KEY (`product_id`),
  UNIQUE KEY `uk_products_sku` (`sku`),
  KEY `ix_products_supplier` (`supplier_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE `orders` (
  `order_id` BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  `customer_id` BIGINT UNSIGNED NOT NULL,
  `store_id` BIGINT UNSIGNED NOT NULL,
  `channel_id` BIGINT UNSIGNED NOT NULL,
  `address_id` BIGINT UNSIGNED NOT NULL,
  `status` VARCHAR(16) NOT NULL,
  `created_at` DATETIME NOT NULL,
  `total_cents` BIGINT NOT NULL,
  PRIMARY KEY (`order_id`),
  KEY `ix_orders_customer` (`customer_id`),
  KEY `ix_orders_store` (`store_id`),
  KEY `ix_orders_channel` (`channel_id`),
  KEY `ix_orders_address` (`address_id`),
  KEY `ix_orders_created` (`created_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE `order_lines` (
  `id` BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  `order_id` BIGINT UNSIGNED NOT NULL,
  `product_id` BIGINT UNSIGNED NOT NULL,
  `quantity` INT NOT NULL,
  `unit_price_cents` BIGINT NOT NULL,
  `created_at` DATETIME NOT NULL,
  `warehouse_id` INT NOT NULL,
  PRIMARY KEY (`id`),
  KEY `ix_order_lines_order` (`order_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE `payments` (
  `id` BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  `order_id` BIGINT UNSIGNED NOT NULL,
  `method` VARCHAR(24) NOT NULL,
  `amount_cents` BIGINT NOT NULL,
  `paid_at` DATETIME NOT NULL,
  PRIMARY KEY (`id`),
  KEY `ix_payments_order` (`order_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- The flat catalog parser reads standalone CREATE INDEX statements; the inline
-- KEY clauses above stay as engine-accurate DDL documentation.
CREATE INDEX ix_customers_region ON customers (region_id);
CREATE UNIQUE INDEX uk_customers_email ON customers (email);
CREATE INDEX ix_addresses_customer ON addresses (customer_id);
CREATE UNIQUE INDEX uk_products_sku ON products (sku);
CREATE INDEX ix_products_supplier ON products (supplier_id);
CREATE INDEX ix_orders_customer ON orders (customer_id);
CREATE INDEX ix_orders_store ON orders (store_id);
CREATE INDEX ix_orders_channel ON orders (channel_id);
CREATE INDEX ix_orders_address ON orders (address_id);
CREATE INDEX ix_orders_created ON orders (created_at);
CREATE INDEX ix_order_lines_order ON order_lines (order_id);
CREATE INDEX ix_payments_order ON payments (order_id);
