// Types mirror the Go API (backend/internal/*). Keep them in sync with docs/api-specification.md.

export type Status = "Healthy" | "Progressing" | "Warning" | "Degraded" | "Failed" | "Unknown";

export interface Resources {
  cpuRequest: string;
  cpuLimit: string;
  memoryRequest: string;
  memoryLimit: string;
}

export interface StorageSpec {
  size: string;
  storageClass: string;
}

export interface BackupSettings {
  enabled: boolean;
  schedule?: string;
  retentionDays?: number;
  snapshotClass?: string;
}

export interface Connection {
  readWriteService: string;
  readOnlyService: string;
  port: number;
  database: string;
  user: string;
  secretName: string;
}

export interface Database {
  id: string;
  name: string;
  namespace: string;
  engine: string;
  version: string;
  image: string;
  instances: number;
  readyInstances: number;
  status: Status;
  phase: string;
  phaseReason?: string;
  currentPrimary?: string;
  resources: Resources;
  storage: StorageSpec;
  parameters: Record<string, string>;
  connection: Connection;
  backup?: BackupSettings;
  managed: boolean;
  createdAt: string;
}

export interface Instance {
  name: string;
  role: "primary" | "replica";
  status: Status;
  phase: string;
  ready: boolean;
  restarts: number;
  lastTermination?: string;
  node?: string;
  podIP?: string;
  pvc?: string;
  pvcPhase?: string;
  storageSize?: string;
  createdAt: string;
}

export interface Diagnosis {
  severity: Status;
  code: string;
  title: string;
  detail: string;
  action: string;
}

export interface Condition {
  type: string;
  status: string;
  reason?: string;
  message?: string;
  lastTransitionTime: string;
}

export interface DatabaseDetail extends Database {
  instanceList: Instance[];
  diagnoses: Diagnosis[];
  conditions: Condition[];
}

export interface CreateDatabaseRequest {
  engine: string;
  name: string;
  namespace: string;
  version: string;
  instances: number;
  resources: Resources;
  storage: StorageSpec;
  database: string;
  owner: string;
  backup: BackupSettings;
}

/** Absent fields keep their value; an empty parameter returns to its default. */
export interface UpdateDatabaseRequest {
  instances?: number;
  resources?: Resources;
  storageSize?: string;
  parameters?: Record<string, string>;
}

export interface KubeEvent {
  id: string;
  time: string;
  type: "Normal" | "Warning";
  severity: Status;
  category: string;
  reason: string;
  message: string;
  count: number;
  namespace: string;
  object: string;
  database?: string;
  cause?: string;
  action?: string;
}

export interface Operator {
  engine: string;
  name: string;
  installed: boolean;
  version?: string;
  namespace?: string;
  ready: boolean;
  status: Status;
  message?: string;
}

export interface ClusterSummary {
  id: string;
  name: string;
  status: Status;
  kubernetesVersion: string;
  nodeCount: number;
  readyNodes: number;
  operator: Operator;
  operators: Operator[];
}

export interface Node {
  name: string;
  status: Status;
  roles: string[];
  kubeletVersion: string;
  cpuCapacity: string;
  memoryCapacity: string;
  cpuAllocatable: string;
  memoryAllocatable: string;
  pods: number;
  conditions: string[];
  createdAt: string;
}

export interface StorageClass {
  name: string;
  provisioner: string;
  default: boolean;
  allowVolumeExpansion: boolean;
  reclaimPolicy: string;
  volumeBindingMode: string;
}

export interface NamespaceInfo {
  name: string;
  exists: boolean;
  pods: number;
  podsReady: number;
  pvcs: number;
  pvcsBound: number;
}

export interface ClusterDetail extends ClusterSummary {
  nodes: Node[];
  storageClasses: StorageClass[];
  namespaces: NamespaceInfo[];
}

export type MetricKey =
  | "cpu"
  | "memory"
  | "storage"
  | "connections"
  | "tps"
  | "cacheHitRatio"
  | "replicationLag"
  | "walRate";

export interface Point {
  t: number;
  v: number;
}

export interface MetricSeries {
  start: string;
  end: string;
  stepSeconds: number;
  series: Record<MetricKey, Point[]>;
  current: Record<MetricKey, number>;
  source: string;
}

export interface Overview {
  counts: { clusters: number; databases: number; healthy: number; attention: number; instances: number };
  byStatus: Partial<Record<Status, number>>;
  cluster?: ClusterSummary;
  needsAttention: { database: Database; diagnosis: Diagnosis }[];
  recentDatabases: Database[];
  recentEvents: KubeEvent[];
  usage: {
    id: string;
    name: string;
    status: Status;
    metrics: Record<MetricKey, number>;
    limits: Partial<Record<MetricKey, number>>;
  }[];
  monitoring: string;
}

export interface SystemInfo {
  version: string;
  demo: boolean;
  monitoring: string;
  engines: { id: string; label: string; versions: string[]; minMemory?: string }[];
  backupSchedules: Record<string, string>;
  replicationLagSec: { warning: number; degraded: number };
}

export interface User {
  name: string;
  role: string;
}

export type AlertSeverity = "info" | "warning" | "critical";

export interface AlertRule {
  id: string;
  name: string;
  enabled: boolean;
  metric: string;
  operator: ">" | ">=" | "<" | "<=";
  threshold: number;
  forMinutes: number;
  severity: AlertSeverity;
  /** Empty means every database. */
  databases: string[];
  notify: boolean;
  /** Empty means every enabled channel. */
  channels: string[];
  /** 0 sends one message only. */
  repeatMinutes: number;
  notifyResolved: boolean;
}

export interface AlertChannel {
  id: string;
  name: string;
  type: string;
  enabled: boolean;
  /** Secrets arrive masked; sending the mask back keeps the stored value. */
  config: Record<string, string>;
  lastDelivery?: { time: string; error?: string };
}

export interface AlertMetric {
  key: string;
  label: string;
  group: string;
  unit: string;
  description: string;
  operator: AlertRule["operator"];
  threshold: number;
  forMinutes: number;
  min: number;
  max?: number;
  options?: { value: number; label: string }[];
  needsMetrics: boolean;
  /** Set when only this engine reports the value. */
  engine?: string;
}

export interface AlertChannelType {
  type: string;
  label: string;
  help: string;
  fields: { key: string; label: string; placeholder?: string; hint?: string; required: boolean; secret: boolean }[];
}

export interface ActiveAlert {
  ruleId: string;
  name: string;
  severity: AlertSeverity;
  database: string;
  summary: string;
  value: number;
  state: "pending" | "firing";
  since: string;
}

export interface Alerts {
  active: ActiveAlert[];
  rules: AlertRule[];
  channels: AlertChannel[];
  history: { time: string; state: "firing" | "resolved"; name: string; severity: AlertSeverity; database: string; summary: string }[];
  metrics: AlertMetric[];
  channelTypes: AlertChannelType[];
  lastCheck?: string;
  problem?: string;
}
