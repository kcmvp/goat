SELECT status, is_paid, COUNT(id) FROM orders GROUP BY status, is_paid
