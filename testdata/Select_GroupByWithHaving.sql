SELECT status, COUNT(id) FROM orders GROUP BY status HAVING COUNT(id) > ?
