SELECT o.id, oi.quantity FROM orders AS o INNER JOIN order_items AS oi ON o.id = oi.order_id WHERE o.id = ? AND oi.quantity > ? ORDER BY o.id ASC LIMIT 10
