UPDATE orders AS o INNER JOIN order_items AS oi ON o.id = oi.order_id SET o.status = ? WHERE oi.product_id = ?
