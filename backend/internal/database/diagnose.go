package database

import (
	"fmt"
	"strings"

	"github.com/shjeon0708/kubedb-manager/backend/internal/status"
)

// Diagnose explains the current state: each finding says what is wrong, the likely
// cause and what to check, so the operator does not start from a raw status string.
func Diagnose(d Database, instances []Instance) []Diagnosis {
	out := []Diagnosis{}
	add := func(sev status.Status, code, title, detail, action string) {
		out = append(out, Diagnosis{Severity: sev, Code: code, Title: title, Detail: detail, Action: action})
	}

	label, limitAdvice := "PostgreSQL", "Raise the memory limit or lower shared_buffers and work_mem so PostgreSQL fits inside the limit."
	if d.Engine == EngineMySQL {
		label, limitAdvice = "MySQL", "Raise the memory limit or lower innodb_buffer_pool_size so MySQL fits inside the limit."
	}
	phase := strings.ToLower(d.Phase)
	switch {
	case strings.Contains(phase, "failing over"):
		add(status.Degraded, "FailoverInProgress", "Failover in progress",
			"The primary became unavailable and the operator is promoting a replica. Writes fail until the new primary is ready.",
			"Watch the Events tab. Check why the previous primary pod stopped: node failure, OOMKilled or eviction.")
	case strings.Contains(phase, "switchover"):
		add(status.Progressing, "SwitchoverInProgress", "Switchover in progress",
			"The primary role is moving to another instance. Clients reconnect through the -rw service.",
			"No action needed unless it lasts more than a few minutes.")
	}

	if d.Status == status.Warning || d.Status == status.Degraded || d.Status == status.Failed {
		if missing := d.Instances - d.ReadyInstances; missing > 0 {
			add(d.Status, "InstancesNotReady",
				fmt.Sprintf("%d of %d instances not ready", missing, d.Instances),
				"Some "+label+" instances are not accepting connections. High availability is reduced until they recover.",
				"Open the Instances tab to see which pod is not ready, then check its events and logs.")
		}
	}

	for _, in := range instances {
		if in.PVCPhase == "Pending" && in.Status != status.Progressing {
			add(status.Failed, "VolumePending", "Volume for "+in.Name+" is Pending",
				"The PersistentVolumeClaim "+in.PVC+" has not been bound, so the instance cannot start.",
				"Check that the StorageClass exists, has a working provisioner and that the cluster has capacity.")
		}
		if in.LastTermination == "OOMKilled" {
			add(status.Warning, "OOMKilled", in.Name+" was OOMKilled",
				"The container exceeded its memory limit and was killed by the kernel.",
				limitAdvice)
		} else if in.Restarts >= 3 {
			add(status.Warning, "FrequentRestarts", fmt.Sprintf("%s restarted %d times", in.Name, in.Restarts),
				"Repeated restarts usually mean a crash loop, failed probes or resource pressure.",
				"Read the previous container logs and the pod events on the Events tab.")
		}
	}
	if d.Instances == 1 && d.Status == status.Healthy {
		add(status.Warning, "SingleInstance", "No replica",
			"This database runs a single instance. A node or pod failure means downtime and no automatic failover.",
			"Use 3 instances for production workloads.")
	}
	if d.Engine == EngineMySQL && d.PhaseReason != "" && d.Status != status.Healthy {
		add(d.Status, "OperatorError", "The operator reports an error", d.PhaseReason,
			"Check the Events tab and the logs of the Percona operator.")
	}
	return out
}

// Replication lag thresholds, in seconds.
const (
	LagWarning  = 3.0
	LagDegraded = 10.0
)

// ApplyReplicationLag folds a measured replication lag into the database status and
// returns the matching diagnosis, or nil when the lag is within bounds.
func ApplyReplicationLag(d *Database, lag float64) *Diagnosis {
	if d.Instances < 2 || lag < LagWarning {
		return nil
	}
	sev := status.Warning
	if lag >= LagDegraded {
		sev = status.Degraded
	}
	d.Status = status.Worst(d.Status, sev)
	detail := "A replica is not keeping up with the primary's WAL. Reads from the -ro service may return stale data, and a failover now could lose recent transactions."
	action := "Check the network between instances, the WAL receiver on the lagging replica and whether the replica has enough CPU and disk throughput."
	if d.Engine == EngineMySQL {
		detail = "A replica is applying transactions more slowly than the primary commits them. Reads from that replica return stale data."
		action = "Check whether the replica has enough CPU and disk throughput, and split very large transactions."
	}
	return &Diagnosis{
		Severity: sev,
		Code:     "ReplicationLag",
		Title:    fmt.Sprintf("Replication lag %.1f seconds", lag),
		Detail:   detail,
		Action:   action,
	}
}
