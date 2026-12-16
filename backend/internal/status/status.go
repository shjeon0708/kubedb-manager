// Package status defines the single health vocabulary shared by every screen and API.
package status

// Status is the common health state shown in the dashboard, tables, detail pages and alerts.
type Status string

const (
	Healthy     Status = "Healthy"     // green: everything is running as specified
	Progressing Status = "Progressing" // blue: an operation (create, scale, failover) is in flight
	Warning     Status = "Warning"     // yellow: works, but needs attention soon
	Degraded    Status = "Degraded"    // orange: part of the service is impaired
	Failed      Status = "Failed"      // red: not serving or an operation failed
	Unknown     Status = "Unknown"     // grey: state cannot be determined
)

// severity orders states from best to worst so aggregates can take the worst one.
var severity = map[Status]int{Healthy: 0, Progressing: 1, Unknown: 2, Warning: 3, Degraded: 4, Failed: 5}

// Level orders states from 0 (Healthy) to 5 (Failed), for alert conditions.
func (s Status) Level() int { return severity[s] }

// Worst returns the most severe of the given states (Healthy when none are given).
func Worst(states ...Status) Status {
	out := Healthy
	for _, s := range states {
		if severity[s] > severity[out] {
			out = s
		}
	}
	return out
}
