CREATE TABLE `customer` (
  `customer_id` INT NOT NULL AUTO_INCREMENT,
  `customer_name` VARCHAR(80) NOT NULL,
  `date_of_entry` DATETIME NOT NULL,
  `date_of_exit` DATETIME NOT NULL,
  PRIMARY KEY (`customer_id`)
) ENGINE=InnoDB;

CREATE TABLE `payment` (
  `payment_id` INT NOT NULL AUTO_INCREMENT,
  `payment_type` VARCHAR(20) NOT NULL,
  `total_price` DECIMAL(10, 2) NOT NULL,
  `billing_details` VARCHAR(150) NOT NULL,
  `tip` DECIMAL(10, 2) NOT NULL,
  `payment_time` DATETIME NOT NULL,
  PRIMARY KEY (`payment_id`)
) ENGINE=InnoDB;

CREATE TABLE `manager` (
  `manager_id` INT NOT NULL AUTO_INCREMENT,
  `manager_name` VARCHAR(80) NOT NULL,
  PRIMARY KEY (`manager_id`)
) ENGINE=InnoDB;

CREATE TABLE `waiter` (
  `waiter_id` INT NOT NULL AUTO_INCREMENT,
  `waiter_name` VARCHAR(80) NOT NULL,
  `manager_id` INT NOT NULL,
  PRIMARY KEY (`waiter_id`),
  CONSTRAINT `fk_waiter_manager`
    FOREIGN KEY (`manager_id`) REFERENCES `manager` (`manager_id`)
) ENGINE=InnoDB;

CREATE TABLE `dining` (
  `dining_id` INT NOT NULL AUTO_INCREMENT,
  `num_people` INT NOT NULL,
  `num_seats` INT NOT NULL,
  `waiter_id` INT NOT NULL,
  PRIMARY KEY (`dining_id`),
  CONSTRAINT `fk_dining_waiter`
    FOREIGN KEY (`waiter_id`) REFERENCES `waiter` (`waiter_id`)
) ENGINE=InnoDB;

CREATE TABLE `chef` (
  `chef_id` INT NOT NULL AUTO_INCREMENT,
  `chef_name` VARCHAR(80) NOT NULL,
  `chef_rating` TINYINT NOT NULL,
  PRIMARY KEY (`chef_id`)
) ENGINE=InnoDB;

CREATE TABLE `menu_item` (
  `menu_item_id` INT NOT NULL AUTO_INCREMENT,
  `menu_item_name` VARCHAR(100) NOT NULL,
  `description` VARCHAR(255) NOT NULL,
  `calories` INT NOT NULL,
  `price` DECIMAL(10, 2) NOT NULL,
  `rating` TINYINT NOT NULL,
  `season` VARCHAR(20) NOT NULL,
  PRIMARY KEY (`menu_item_id`)
) ENGINE=InnoDB;

CREATE TABLE `orders` (
  `order_id` INT NOT NULL AUTO_INCREMENT,
  `customer_id` INT NOT NULL,
  `num_items` INT NOT NULL,
  `order_status` VARCHAR(20) NOT NULL,
  `total_price` DECIMAL(10, 2) NOT NULL,
  `payment_id` INT NULL,
  `dining_id` INT NOT NULL,
  `chef_id` INT NOT NULL,
  `ordered_at` DATETIME NOT NULL,
  PRIMARY KEY (`order_id`),
  CONSTRAINT `fk_orders_customer`
    FOREIGN KEY (`customer_id`) REFERENCES `customer` (`customer_id`),
  CONSTRAINT `fk_orders_payment`
    FOREIGN KEY (`payment_id`) REFERENCES `payment` (`payment_id`),
  CONSTRAINT `fk_orders_dining`
    FOREIGN KEY (`dining_id`) REFERENCES `dining` (`dining_id`),
  CONSTRAINT `fk_orders_chef`
    FOREIGN KEY (`chef_id`) REFERENCES `chef` (`chef_id`)
) ENGINE=InnoDB;

CREATE TABLE `order_item` (
  `order_id` INT NOT NULL,
  `menu_item_id` INT NOT NULL,
  `quantity` INT NOT NULL,
  `item_price` DECIMAL(10, 2) NOT NULL,
  PRIMARY KEY (`order_id`, `menu_item_id`),
  CONSTRAINT `fk_order_item_orders`
    FOREIGN KEY (`order_id`) REFERENCES `orders` (`order_id`),
  CONSTRAINT `fk_order_item_menu_item`
    FOREIGN KEY (`menu_item_id`) REFERENCES `menu_item` (`menu_item_id`)
) ENGINE=InnoDB;
