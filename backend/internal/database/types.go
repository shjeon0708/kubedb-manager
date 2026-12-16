// Package database turns user-level PostgreSQL requests into CloudNativePG resources
// and turns CloudNativePG status back into the manager's database model.
//
// The manager never creates PostgreSQL pods itself: it writes a Cluster custom
// resource and the operator does the rest. The Kubernetes objects stay the source
// of truth; nothing here is cached or copied into the metadata store.
package database

import (
	"time"

	"github.com/shjeon0708/kubedb-manager/backend/internal/status"
)

// Engine identifiers. Only PostgreSQL (CloudNativePG) is supported in v0.1.
const EnginePostgreSQL = "postgresql"

// SupportedVersions are the PostgreSQL major versions offered in the create wizard.
var SupportedVersions = []int{15, 16, 17}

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
	Name      string         `json:"name"`
	Namespace string         `json:"namespace"`
	Version   int            `json:"version"`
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
	// Parameters are the PostgreSQL settings changed from their defaults.
	Parameters map[string]string `json:"parameters"`
	Connection Connection        `json:"connection"`
	Backup     *BackupSettings   `json:"backup,omitempty"`
	Managed    bool              `json:"managed"`
	CreatedAt  time.Time         `json:"createdAt"`
}

// Instance is one PostgreSQL pod with its volume.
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

// Condition mirrors a Kubernetes status condition of the Cluster resource.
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
