SELECT oi.order_id, oi.quantity, p.name, SUM(oi.quantity) FROM order_items AS oi INNER JOIN products AS p ON oi.product_id = p.id GROUP BY oi.order_id, oi.quantity, p.name HAVING SUM(oi.quantity) > ?
