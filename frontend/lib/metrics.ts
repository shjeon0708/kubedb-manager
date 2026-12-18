import { formatBytes, formatCores, formatNumber, formatPercent, formatSeconds } from "./format";
import type { MetricKey } from "./types";

/** Display metadata for each metric the API returns. */
export const METRICS: Record<MetricKey, { label: string; unit: string; format: (v: number) => string; tick?: (v: number) => string; category: string }> = {
  cpu: { label: "CPU usage", unit: "cores", format: formatCores, category: "CPU" },
  memory: { label: "Memory usage", unit: "bytes", format: formatBytes, category: "Memory" },
  storage: { label: "Disk usage", unit: "bytes", format: formatBytes, category: "Storage" },
  connections: { label: "Active connections", unit: "", format: (v) => formatNumber(v), category: "Connection" },
  tps: { label: "Transactions / sec", unit: "tps", format: (v) => formatNumber(v, 1), tick: (v) => formatNumber(v), category: "Transaction" },
  cacheHitRatio: { label: "Cache hit ratio", unit: "%", format: (v) => formatPercent(v, 2), tick: (v) => formatPercent(v, 0), category: "Cache" },
  replicationLag: { label: "Replication lag", unit: "s", format: formatSeconds, category: "Replication" },
  walRate: { label: "WAL generation", unit: "B/s", format: (v) => `${formatBytes(v)}/s`, tick: formatBytes, category: "WAL" },
};

/** MySQL measures some values differently. */
export const metricLabel = (metric: MetricKey, engine?: string): string => {
  if (engine === "mysql" && metric === "tps") return "Queries / sec";
  if (engine === "mysql" && metric === "walRate") return "Redo log generation";
  return METRICS[metric].label;
};

export const METRIC_ORDER: MetricKey[] = ["cpu", "memory", "storage", "connections", "tps", "cacheHitRatio", "replicationLag", "walRate"];

export const RANGES = [
  { value: "15m", label: "Last 15 minutes" },
  { value: "1h", label: "Last 1 hour" },
  { value: "6h", label: "Last 6 hours" },
  { value: "24h", label: "Last 24 hours" },
  { value: "7d", label: "Last 7 days" },
];
