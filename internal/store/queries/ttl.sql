-- name: ListNodeMetricsPartitions :many
-- ListNodeMetricsPartitions retrieves all partition names for the node_metrics table.
SELECT format('%I.%I', n.nspname, c.relname) AS partition_name
FROM pg_catalog.pg_inherits i
JOIN pg_catalog.pg_class c ON c.oid = i.inhrelid
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
WHERE i.inhparent = 'ploy.node_metrics'::regclass;
