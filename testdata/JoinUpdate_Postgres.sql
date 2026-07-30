UPDATE orders AS o
SET
    o.status = ?
FROM
    order_items AS oi
WHERE
    o.id = oi.order_id
    AND oi.product_id = ?
