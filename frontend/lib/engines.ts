import type { Database } from "./types";

interface Parameter { key: string; label: string; hint: string }

/** What differs between the database engines in the UI. */
export interface Engine {
  label: string;
  short: string;
  operator: string;
  resource: string;
  readWrite: (name: string) => string;
  /** PVC of the first and last instance. */
  volumes: (name: string, instances: number) => [string, string];
  /** Instance counts that can be chosen. */
  counts: number[];
  countHint: string;
  reservedDatabases: string[];
  reservedUsers: string[];
  minMemory?: string;
  minStorage: string;
  backups: boolean;
  parameters: Parameter[];
  presets: { id: string; label: string; instances: number; cpu: string; mem: string; storage: string; note: string }[];
}

export const ENGINES: Record<string, Engine> = {
  postgresql: {
    label: "PostgreSQL",
    short: "PG",
    operator: "CloudNativePG",
    resource: "postgresql.cnpg.io/v1 · Cluster",
    readWrite: (n) => `${n}-rw`,
    volumes: (n, i) => [`${n}-1`, `${n}-${i}`],
    counts: [1, 2, 3, 4, 5, 6, 7, 8, 9],
    countHint: "Between 1 and 9",
    reservedDatabases: ["postgres", "template0", "template1"],
    reservedUsers: ["postgres", "streaming_replica"],
    minStorage: "1Gi",
    backups: true,
    parameters: [
      { key: "max_connections", label: "Max connections", hint: "Default 100" },
      { key: "shared_buffers", label: "Shared buffers", hint: "About 25% of memory, e.g. 256MB" },
      { key: "effective_cache_size", label: "Effective cache size", hint: "About 75% of memory, e.g. 768MB" },
      { key: "work_mem", label: "Work memory", hint: "Per sort or hash, e.g. 8MB" },
      { key: "maintenance_work_mem", label: "Maintenance memory", hint: "For VACUUM and CREATE INDEX, e.g. 128MB" },
      { key: "log_min_duration_statement", label: "Log slow queries", hint: "e.g. 500ms; -1 turns it off" },
    ],
    presets: [
      { id: "dev", label: "Development", instances: 1, cpu: "250m", mem: "512Mi", storage: "5Gi", note: "1 instance, no failover" },
      { id: "standard", label: "Standard", instances: 2, cpu: "500m", mem: "1Gi", storage: "10Gi", note: "Primary + 1 replica" },
      { id: "ha", label: "Production HA", instances: 3, cpu: "2", mem: "4Gi", storage: "50Gi", note: "Primary + 2 replicas" },
    ],
  },
  mysql: {
    label: "MySQL",
    short: "MySQL",
    operator: "Percona Operator for MySQL",
    resource: "ps.percona.com/v1 · PerconaServerMySQL",
    readWrite: (n) => `${n}-mysql-primary`,
    volumes: (n, i) => [`datadir-${n}-mysql-0`, `datadir-${n}-mysql-${i - 1}`],
    counts: [1, 3, 5, 7, 9],
    countHint: "MySQL needs an odd number (1, 3, 5, 7 or 9) to elect a primary",
    reservedDatabases: ["mysql", "sys", "information_schema", "performance_schema", "mysql_innodb_cluster_metadata", "sys_operator"],
    reservedUsers: ["root", "operator", "monitor", "replication", "orchestrator", "xtrabackup", "heartbeat", "clusterset", "configurator"],
    minMemory: "2Gi",
    minStorage: "2Gi",
    backups: false,
    parameters: [
      { key: "max_connections", label: "Max connections", hint: "Default depends on memory, e.g. 200" },
      { key: "innodb_buffer_pool_size", label: "InnoDB buffer pool", hint: "Leave at least 1.25 GiB of memory free, e.g. 512M" },
      { key: "max_allowed_packet", label: "Max allowed packet", hint: "Largest single row or statement, e.g. 64M" },
      { key: "tmp_table_size", label: "Temporary table size", hint: "In memory, e.g. 64M" },
      { key: "wait_timeout", label: "Idle connection timeout", hint: "Seconds; default 28800" },
      { key: "innodb_lock_wait_timeout", label: "Lock wait timeout", hint: "Seconds; default 50" },
    ],
    presets: [
      { id: "dev", label: "Development", instances: 1, cpu: "500m", mem: "2Gi", storage: "5Gi", note: "1 instance, no failover" },
      { id: "standard", label: "Standard", instances: 3, cpu: "500m", mem: "2Gi", storage: "10Gi", note: "Primary + 2 replicas" },
      { id: "ha", label: "Production HA", instances: 3, cpu: "2", mem: "8Gi", storage: "50Gi", note: "Larger instances" },
    ],
  },
};

export const engineOf = (db: Pick<Database, "engine">): Engine => ENGINES[db.engine] ?? ENGINES.postgresql;
