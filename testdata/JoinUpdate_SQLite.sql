UPDATE orders AS o SET o.status = ? WHERE EXISTS (SELECT 1 FROM order_items AS oi WHERE o.id = oi.order_id AND oi.product_id = ?)
