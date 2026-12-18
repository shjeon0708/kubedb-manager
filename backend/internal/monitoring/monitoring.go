// Package monitoring reads database metrics. The Prometheus provider queries the
// metrics CloudNativePG, the MySQL exporter and the kubelet expose; the demo provider generates
// plausible series so the UI can be explored without a cluster.
package monitoring

import (
	"context"
	"fmt"
	"time"

	"github.com/shjeon0708/kubedb-manager/backend/internal/apperr"
)

// Metric keys returned by the API.
const (
	CPU            = "cpu"            // cores
	Memory         = "memory"         // bytes
	Storage        = "storage"        // bytes used
	Connections    = "connections"    // active backends
	TPS            = "tps"            // commits + rollbacks per second; queries per second for MySQL
	CacheHitRatio  = "cacheHitRatio"  // 0..1
	ReplicationLag = "replicationLag" // seconds, worst replica
	WALRate        = "walRate"        // bytes per second (redo log for MySQL)
)

// Values used only by alert rules, returned by Provider.Health next to the metrics above.
const (
	ConnectionRatio = "connectionRatio" // 0..1 of max_connections, busiest instance
	LongTransaction = "longTransaction" // seconds
	LockWaits       = "lockWaits"       // sessions
	Uptime          = "uptime"          // seconds, most recently started instance
	WALPending      = "walPending"      // WAL files not archived yet
	XIDAge          = "xidAge"          // transactions
)

// AllMetrics is the order the API and UI present metrics in.
var AllMetrics = []string{CPU, Memory, Storage, Connections, TPS, CacheHitRatio, ReplicationLag, WALRate}

// Point is one sample. T is Unix seconds.
type Point struct {
	T int64   `json:"t"`
	V float64 `json:"v"`
}

// Range is a query window.
type Range struct {
	Start time.Time
	End   time.Time
	Step  time.Duration
}

// Target identifies a database's pods and volumes.
type Target struct {
	Namespace string
	Name      string
	MySQL     bool
	Instances int
	// Totals across instances (cores, bytes). Used by the demo provider to stay within limits.
	CPULimit, MemoryLimit, StorageSize float64
}

// Series is the metrics response of one database.
type Series struct {
	Start   time.Time          `json:"start"`
	End     time.Time          `json:"end"`
	Step    int64              `json:"stepSeconds"`
	Series  map[string][]Point `json:"series"`
	Current map[string]float64 `json:"current"`
	Source  string             `json:"source"` // prometheus or demo
}

// Provider fetches metrics.
type Provider interface {
	Range(ctx context.Context, t Target, r Range) (*Series, error)
	Current(ctx context.Context, t Target) (map[string]float64, error)
	Health(ctx context.Context, t Target) (map[string]float64, error)
	Name() string
}

// Presets are the time ranges offered in the UI.
var Presets = map[string]time.Duration{
	"15m": 15 * time.Minute,
	"1h":  time.Hour,
	"6h":  6 * time.Hour,
	"24h": 24 * time.Hour,
	"7d":  7 * 24 * time.Hour,
}

// ParseRange resolves a preset or an explicit start/end (RFC 3339) into a Range of about 120 points.
func ParseRange(preset, start, end string, now time.Time) (Range, error) {
	var r Range
	switch {
	case start != "" || end != "":
		s, err1 := time.Parse(time.RFC3339, start)
		e, err2 := time.Parse(time.RFC3339, end)
		if err1 != nil || err2 != nil || !s.Before(e) {
			return r, apperr.New(apperr.BadRequest, "start and end must be RFC 3339 times with start before end")
		}
		if e.Sub(s) > 31*24*time.Hour {
			return r, apperr.New(apperr.BadRequest, "The range may span at most 31 days")
		}
		r.Start, r.End = s, e
	default:
		if preset == "" {
			preset = "1h"
		}
		d, ok := Presets[preset]
		if !ok {
			return r, apperr.New(apperr.BadRequest, "range must be one of 15m, 1h, 6h, 24h, 7d")
		}
		r.End, r.Start = now, now.Add(-d)
	}
	r.Step = r.End.Sub(r.Start) / 120
	if r.Step < 15*time.Second {
		r.Step = 15 * time.Second
	}
	r.Step = r.Step.Truncate(time.Second)
	return r, nil
}

// Disabled is the provider used when no Prometheus is configured.
type Disabled struct{}

func (Disabled) Name() string { return "disabled" }

func (Disabled) Range(context.Context, Target, Range) (*Series, error) {
	return nil, errDisabled
}

func (Disabled) Current(context.Context, Target) (map[string]float64, error) {
	return nil, errDisabled
}

// Health is not available without Prometheus.
func (Disabled) Health(context.Context, Target) (map[string]float64, error) {
	return nil, errDisabled
}

var errDisabled = apperr.New(apperr.Unavailable, "Monitoring is not configured. Set KDM_PROMETHEUS_URL to a Prometheus that scrapes the databases.")

func (t Target) selectors() (pods, volumes string) {
	pod := t.Name + "-[0-9]+"
	pvc := pod
	if t.MySQL {
		pod = t.Name + "-mysql-[0-9]+"
		pvc = "datadir-" + pod
	}
	return fmt.Sprintf(`namespace=%q,pod=~%q`, t.Namespace, pod), fmt.Sprintf(`namespace=%q,persistentvolumeclaim=~%q`, t.Namespace, pvc)
}

// LagReader returns the worst replication lag (seconds) per database, keyed "<namespace>/<name>".
// It is one query for all databases, so lists can be checked cheaply.
type LagReader interface {
	ReplicationLag(ctx context.Context, targets []Target) (map[string]float64, error)
}

// ReplicationLag is not available without Prometheus; callers treat this as "no data".
func (Disabled) ReplicationLag(context.Context, []Target) (map[string]float64, error) {
	return map[string]float64{}, nil
}
