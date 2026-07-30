SELECT o.id, o.customer_id, oi.product_id, oi.quantity FROM orders AS o INNER JOIN order_items AS oi ON o.id = oi.order_id
