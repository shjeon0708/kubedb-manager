// Package database turns user-level requests into custom resources of a database operator
// (CloudNativePG for PostgreSQL, Percona for MySQL) and turns their status back into the
// manager's database model.
//
// The manager never creates database pods itself: it writes one custom resource and the
// operator does the rest. The Kubernetes objects stay the source
// of truth; nothing here is cached or copied into the metadata store.
package database

import (
	"bytes"
	"encoding/json"
	"time"

	"github.com/shjeon0708/kubedb-manager/backend/internal/status"
)

// Engine identifiers.
const (
	EnginePostgreSQL = "postgresql"
	EngineMySQL      = "mysql"
)

// Version is an engine version such as "16" or "8.4". JSON numbers are accepted as well.
type Version string

// UnmarshalJSON reads a string or a number.
func (v *Version) UnmarshalJSON(b []byte) error {
	if !bytes.HasPrefix(b, []byte(`"`)) {
		var n json.Number
		if err := json.Unmarshal(b, &n); err != nil {
			return err
		}
		*v = Version(n)
		return nil
	}
	return json.Unmarshal(b, (*string)(v))
}

// DefaultImageRepo is the CloudNativePG PostgreSQL operand image repository.
const DefaultImageRepo = "ghcr.io/cloudnative-pg/postgresql"

// Resources are the CPU and memory settings for each instance.
type Resources struct {
	CPURequest    string `json:"cpuRequest"`
	CPULimit      string `json:"cpuLimit"`
	MemoryRequest string `json:"memoryRequest"`
	MemoryLimit   string `json:"memoryLimit"`
}

// Storage is the data volume of each instance.
type Storage struct {
	Size         string `json:"size"`
	StorageClass string `json:"storageClass"`
}

// BackupSettings configures scheduled backups taken by the operator.
type BackupSettings struct {
	Enabled bool `json:"enabled"`
	// Schedule is a preset (hourly, daily, weekly) or a six-field cron expression (with seconds).
	Schedule      string `json:"schedule,omitempty"`
	RetentionDays int    `json:"retentionDays,omitempty"`
	// SnapshotClass is the VolumeSnapshotClass used for volume-snapshot backups.
	SnapshotClass string `json:"snapshotClass,omitempty"`
}

// CreateRequest is the body of POST /api/v1/databases: what the create wizard collects.
type CreateRequest struct {
	// Engine is postgresql (default) or mysql.
	Engine    string         `json:"engine"`
	Name      string         `json:"name"`
	Namespace string         `json:"namespace"`
	Version   Version        `json:"version"`
	Instances int            `json:"instances"`
	Resources Resources      `json:"resources"`
	Storage   Storage        `json:"storage"`
	Database  string         `json:"database"`
	Owner     string         `json:"owner"`
	Backup    BackupSettings `json:"backup"`
}

// Connection says how applications reach the database. Passwords are never returned:
// they stay in the named Kubernetes Secret.
type Connection struct {
	ReadWriteService string `json:"readWriteService"`
	ReadOnlyService  string `json:"readOnlyService"`
	Port             int    `json:"port"`
	Database         string `json:"database"`
	User             string `json:"user"`
	SecretName       string `json:"secretName"`
}

// Database is the summary shown in lists and at the top of the detail page.
type Database struct {
	ID             string        `json:"id"` // "<namespace>/<name>"
	Name           string        `json:"name"`
	Namespace      string        `json:"namespace"`
	Engine         string        `json:"engine"`
	Version        string        `json:"version"`
	Image          string        `json:"image"`
	Instances      int           `json:"instances"`
	ReadyInstances int           `json:"readyInstances"`
	Status         status.Status `json:"status"`
	Phase          string        `json:"phase"`
	PhaseReason    string        `json:"phaseReason,omitempty"`
	CurrentPrimary string        `json:"currentPrimary,omitempty"`
	Resources      Resources     `json:"resources"`
	Storage        Storage       `json:"storage"`
	// Parameters are the engine settings changed from their defaults.
	Parameters map[string]string `json:"parameters"`
	Connection Connection        `json:"connection"`
	Backup     *BackupSettings   `json:"backup,omitempty"`
	Managed    bool              `json:"managed"`
	CreatedAt  time.Time         `json:"createdAt"`
}

// Instance is one database pod with its volume.
type Instance struct {
	Name            string        `json:"name"`
	Role            string        `json:"role"` // primary or replica
	Status          status.Status `json:"status"`
	Phase           string        `json:"phase"`
	Ready           bool          `json:"ready"`
	Restarts        int32         `json:"restarts"`
	LastTermination string        `json:"lastTermination,omitempty"`
	Node            string        `json:"node,omitempty"`
	PodIP           string        `json:"podIP,omitempty"`
	PVC             string        `json:"pvc,omitempty"`
	PVCPhase        string        `json:"pvcPhase,omitempty"`
	StorageSize     string        `json:"storageSize,omitempty"`
	CreatedAt       time.Time     `json:"createdAt"`
}

// Diagnosis is an explained finding: what is wrong, why, and what to check.
type Diagnosis struct {
	Severity status.Status `json:"severity"`
	Code     string        `json:"code"`
	Title    string        `json:"title"`
	Detail   string        `json:"detail"`
	Action   string        `json:"action"`
}

// Condition mirrors a Kubernetes status condition of the database resource.
type Condition struct {
	Type               string    `json:"type"`
	Status             string    `json:"status"`
	Reason             string    `json:"reason,omitempty"`
	Message            string    `json:"message,omitempty"`
	LastTransitionTime time.Time `json:"lastTransitionTime"`
}

// Detail is the full database view for the detail page.
type Detail struct {
	Database
	InstancesDetail []Instance  `json:"instanceList"`
	Diagnoses       []Diagnosis `json:"diagnoses"`
	Conditions      []Condition `json:"conditions"`
}
