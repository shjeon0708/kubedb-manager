package monitoring

import "fmt"

// mysqlLag is how long ago the transactions being applied on a replica were committed on the
// primary: zero while a replica has nothing to apply. It compares with the time of the scrape,
// because comparing with the present would add the age of the sample.
func mysqlLag(sel string) string {
	const m = "mysql_perf_schema_applying_transaction_original_commit_timestamp_seconds"
	return fmt.Sprintf(`max by (namespace, pod) (clamp_min(timestamp(%[1]s{%[2]s}) - %[1]s{%[2]s}, 0) * (%[1]s{%[2]s} > bool 0))`, m, sel)
}

func mysqlQueries(sel, pvc string) map[string]string {
	return map[string]string{
		CPU:    fmt.Sprintf(`sum(rate(container_cpu_usage_seconds_total{%s,container="mysql"}[2m]))`, sel),
		Memory: fmt.Sprintf(`sum(container_memory_working_set_bytes{%s,container="mysql"})`, sel),
		// Host-path volumes (kind, some on-premise clusters) have no volume statistics; use the tablespace sizes there.
		Storage:     fmt.Sprintf(`sum(kubelet_volume_stats_used_bytes{%s}) or sum(mysql_info_schema_innodb_tablespace_file_size_bytes{%s})`, pvc, sel),
		Connections: fmt.Sprintf(`sum(mysql_global_status_threads_connected{%s})`, sel),
		// Autocommit statements are not counted as transactions by MySQL, so queries are the useful rate.
		TPS: fmt.Sprintf(`sum(rate(mysql_global_status_questions{%s}[2m]))`, sel),
		CacheHitRatio: fmt.Sprintf(`1 - sum(rate(mysql_global_status_innodb_buffer_pool_reads{%[1]s}[5m])) / `+
			`(sum(rate(mysql_global_status_innodb_buffer_pool_read_requests{%[1]s}[5m])) > 0)`, sel),
		ReplicationLag: fmt.Sprintf(`max(%s)`, mysqlLag(sel)),
		WALRate:        fmt.Sprintf(`sum(rate(mysql_global_status_innodb_os_log_written{%s}[5m]))`, sel),
	}
}

// mysqlHealthQueries has no long transactions, WAL archive or transaction ID age: MySQL does not report them.
func mysqlHealthQueries(sel string) map[string]string {
	return map[string]string{
		ConnectionRatio: fmt.Sprintf(`max(max by (pod) (mysql_global_status_threads_connected{%[1]s}) / on (pod) max by (pod) (mysql_global_variables_max_connections{%[1]s}))`, sel),
		LockWaits:       fmt.Sprintf(`sum(mysql_global_status_innodb_row_lock_current_waits{%s})`, sel),
		Uptime:          fmt.Sprintf(`min(mysql_global_status_uptime{%s})`, sel),
	}
}
