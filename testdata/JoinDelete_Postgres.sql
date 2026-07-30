DELETE FROM orders AS o USING order_items AS oi
WHERE
    o.id = oi.order_id
    AND oi.product_id = ?
