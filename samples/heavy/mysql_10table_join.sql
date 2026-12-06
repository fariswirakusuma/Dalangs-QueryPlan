-- MySQL 10-table InnoDB order pipeline.
-- l.product_id has no secondary index on the large order_lines table.
-- Expected bottleneck: MISSING_INDEX on order_lines.product_id.
SELECT `l`.`id`, `o`.`order_id`, `c`.`full_name`, `p`.`sku`, `s`.`store_name`,
       `r`.`region_name`, `sup`.`supplier_name`, `ch`.`channel_name`,
       `a`.`city`, `pay`.`method`
FROM `order_lines` `l`
JOIN `orders` `o` ON `o`.`order_id` = `l`.`order_id`
JOIN `customers` `c` ON `c`.`customer_id` = `o`.`customer_id`
JOIN `products` `p` ON `p`.`product_id` = `l`.`product_id`
JOIN `suppliers` `sup` ON `sup`.`supplier_id` = `p`.`supplier_id`
JOIN `stores` `s` ON `s`.`store_id` = `o`.`store_id`
JOIN `regions` `r` ON `r`.`region_id` = `s`.`region_id`
JOIN `channels` `ch` ON `ch`.`channel_id` = `o`.`channel_id`
JOIN `addresses` `a` ON `a`.`address_id` = `o`.`address_id`
JOIN `payments` `pay` ON `pay`.`order_id` = `o`.`order_id`
WHERE `l`.`product_id` = 99123
  AND `l`.`created_at` >= '2026-01-01 00:00:00'
  AND `o`.`status` = 'PAID';
