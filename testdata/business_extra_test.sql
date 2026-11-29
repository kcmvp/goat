-- Business constraints not derivable from Entity struct tags.
-- SSOT 2: Keep all DEFAULT/FK/CHECK/multi-col UNIQUE/index here.

ALTER TABLE `products` ADD CONSTRAINT chk_products_price_non_negative CHECK (price >= 0);
ALTER TABLE `orders` ADD CONSTRAINT fk_orders_customer_id FOREIGN KEY (customer_id) REFERENCES customers(id);
CREATE UNIQUE INDEX uk_order_items_order_product ON order_items(order_id, product_id);
