// Package alerts evaluates user-defined conditions against the databases and notifies
// the channels the user set up. Prometheus stores the metrics; this package only compares
// current values with thresholds, so the rules can be edited in the UI without PromQL.
package alerts

// Metric keys a rule can use. Values are in the unit shown in the catalog.
const (
	Status            = "status"
	InstancesDown     = "instancesDown"
	UptimeMinutes     = "uptimeMinutes"
	CPUPercent        = "cpuPercent"
	MemoryPercent     = "memoryPercent"
	StoragePercent    = "storagePercent"
	Connections       = "connections"
	ConnectionPercent = "connectionPercent"
	TPS               = "tps"
	CacheHitPercent   = "cacheHitPercent"
	LongTransaction   = "longTransactionSeconds"
	LockWaits         = "lockWaits"
	ReplicationLag    = "replicationLagSeconds"
	WALRateMB         = "walRateMB"
	WALPending        = "walPending"
	XIDAge            = "xidAgeMillions"
)

// Option names one value of a metric that is a level rather than a number.
type Option struct {
	Value float64 `json:"value"`
	Label string  `json:"label"`
}

// Metric describes a condition in the rule editor.
type Metric struct {
	Key         string   `json:"key"`
	Label       string   `json:"label"`
	Group       string   `json:"group"`
	Unit        string   `json:"unit"`
	Description string   `json:"description"`
	Operator    string   `json:"operator"`  // suggested
	Threshold   float64  `json:"threshold"` // suggested
	ForMinutes  int      `json:"forMinutes"`
	Min         float64  `json:"min"`
	Max         *float64 `json:"max,omitempty"`
	Options     []Option `json:"options,omitempty"`
	// NeedsMetrics is true when the value comes from Prometheus rather than Kubernetes.
	NeedsMetrics bool `json:"needsMetrics"`
	// Engine is set when only that engine reports the value.
	Engine string `json:"engine,omitempty"`
}

func upTo(v float64) *float64 { return &v }

// Metrics is the catalog, in display order.
var Metrics = []Metric{
	{Key: Status, Label: "Database status", Group: "Availability", Operator: ">=", Threshold: 4, ForMinutes: 2, Min: 3, Max: upTo(5),
		Description: "The overall health shown in the console",
		Options:     []Option{{3, "Warning or worse"}, {4, "Degraded or worse"}, {5, "Failed"}}},
	{Key: InstancesDown, Label: "Instances not ready", Group: "Availability", Unit: "instances", Operator: ">=", Threshold: 1, ForMinutes: 5,
		Description: "How many instances are missing or not accepting connections"},
	{Key: UptimeMinutes, Label: "Time since restart", Group: "Availability", Unit: "minutes", Operator: "<", Threshold: 5, NeedsMetrics: true,
		Description: "Use < to learn that an instance restarted recently"},
	{Key: CPUPercent, Label: "CPU usage", Group: "Resources", Unit: "%", Operator: ">", Threshold: 85, ForMinutes: 10, NeedsMetrics: true,
		Description: "Share of the CPU limit, all instances together"},
	{Key: MemoryPercent, Label: "Memory usage", Group: "Resources", Unit: "%", Operator: ">", Threshold: 90, ForMinutes: 10, NeedsMetrics: true,
		Description: "Share of the memory limit, all instances together"},
	{Key: StoragePercent, Label: "Disk usage", Group: "Resources", Unit: "%", Operator: ">", Threshold: 80, ForMinutes: 5, Max: upTo(100), NeedsMetrics: true,
		Description: "Share of the volume size, all instances together"},
	{Key: ConnectionPercent, Label: "Connections in use", Group: "Workload", Unit: "%", Operator: ">", Threshold: 80, ForMinutes: 5, Max: upTo(100), NeedsMetrics: true,
		Description: "Share of max_connections on the busiest instance"},
	{Key: Connections, Label: "Number of connections", Group: "Workload", Unit: "connections", Operator: ">", Threshold: 100, ForMinutes: 5, NeedsMetrics: true,
		Description: "Open connections, all instances together"},
	{Key: TPS, Label: "Transactions per second", Group: "Workload", Unit: "tps", Operator: ">", Threshold: 1000, ForMinutes: 5, NeedsMetrics: true,
		Description: "Queries per second for MySQL. Use < to learn that traffic stopped"},
	{Key: LongTransaction, Label: "Longest transaction", Group: "Workload", Unit: "seconds", Operator: ">", Threshold: 300, ForMinutes: 1, NeedsMetrics: true, Engine: "postgresql",
		Description: "How long the oldest open transaction has been running"},
	{Key: LockWaits, Label: "Sessions waiting for a lock", Group: "Workload", Unit: "sessions", Operator: ">", Threshold: 5, ForMinutes: 2, NeedsMetrics: true,
		Description: "Queries blocked by other queries"},
	{Key: CacheHitPercent, Label: "Cache hit ratio", Group: "Workload", Unit: "%", Operator: "<", Threshold: 90, ForMinutes: 15, Max: upTo(100), NeedsMetrics: true,
		Description: "Reads served from memory. No value while the database is idle"},
	{Key: ReplicationLag, Label: "Replication lag", Group: "Replication", Unit: "seconds", Operator: ">", Threshold: 10, ForMinutes: 2, NeedsMetrics: true,
		Description: "Delay of the slowest replica"},
	{Key: WALRateMB, Label: "WAL / redo log generation", Group: "Replication", Unit: "MB/s", Operator: ">", Threshold: 50, ForMinutes: 10, NeedsMetrics: true,
		Description: "Write volume of the transaction log"},
	{Key: WALPending, Label: "WAL files waiting to be archived", Group: "Replication", Unit: "files", Operator: ">", Threshold: 20, ForMinutes: 10, NeedsMetrics: true, Engine: "postgresql",
		Description: "A growing number means archiving is failing and can fill the disk"},
	{Key: XIDAge, Label: "Transaction ID age", Group: "Maintenance", Unit: "million", Operator: ">", Threshold: 1000, ForMinutes: 60, NeedsMetrics: true, Engine: "postgresql",
		Description: "PostgreSQL stops accepting writes near 2,000 million. Vacuum lowers it"},
}

func metric(key string) (Metric, bool) {
	for _, m := range Metrics {
		if m.Key == key {
			return m, true
		}
	}
	return Metric{}, false
}

// defaultRules are active from the first start, so a new install is watched before anyone edits a rule.
func defaultRules() []Rule {
	out := []Rule{}
	for _, d := range []struct{ key, sev string }{
		{Status, Critical}, {InstancesDown, Warning}, {StoragePercent, Critical}, {MemoryPercent, Warning},
		{ConnectionPercent, Warning}, {ReplicationLag, Warning}, {LongTransaction, Info},
	} {
		m, _ := metric(d.key)
		out = append(out, Rule{
			ID: "default-" + d.key, Name: m.Label, Enabled: true, Metric: m.Key, Operator: m.Operator, Threshold: m.Threshold,
			ForMinutes: m.ForMinutes, Severity: d.sev, Databases: []string{}, Notify: true, Channels: []string{},
			RepeatMinutes: 240, NotifyResolved: true,
		})
	}
	return out
}
