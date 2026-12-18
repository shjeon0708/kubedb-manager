package database

import (
	"regexp"
	"time"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/shjeon0708/kubedb-manager/backend/internal/kube"
	"github.com/shjeon0708/kubedb-manager/backend/internal/status"
)

// engine holds everything that differs between PostgreSQL and MySQL.
type engine struct {
	id       string
	label    string
	operator string
	gvr      schema.GroupVersionResource
	versions []Version

	// clusterLabel carries the database name on pods and PVCs; container runs the server.
	clusterLabel, container string
	// pvcPrefix precedes the pod name in the name of its data volume.
	pvcPrefix string

	// Where the custom resource keeps the fields that can be edited.
	instancesPath, resourcesPath, storageSizePath, storageClassPath []string
	parameters                                                      map[string]*regexp.Regexp
	setParameter                                                    func(obj *unstructured.Unstructured, key, value string) error

	// fitMemory adapts settings to the memory limit; it returns a field message for settings that do not fit.
	fitMemory func(obj *unstructured.Unstructured) (field, msg string)

	build     func(*CreateRequest) *unstructured.Unstructured
	summarize func(*unstructured.Unstructured, time.Time) Database
	// secrets lists the credentials the manager creates, as Secret name to user name.
	secrets func(name, owner string) []credential

	reservedDBs, reservedUsers []string
	minMemory, minStorage      string
	// quorum is true when the instance count must be odd.
	quorum bool
}

type credential struct{ secret, user string }

var (
	postgres = &engine{
		id: EnginePostgreSQL, label: "PostgreSQL", operator: "CloudNativePG", gvr: kube.CNPGCluster,
		versions:     []Version{"15", "16", "17"},
		clusterLabel: kube.LabelCNPGCluster, container: "postgres",
		instancesPath: []string{"spec", "instances"}, resourcesPath: []string{"spec", "resources"},
		storageSizePath: []string{"spec", "storage", "size"}, storageClassPath: []string{"spec", "storage", "storageClass"},
		secrets: func(name, owner string) []credential {
			return []credential{{SuperuserSecretName(name), "postgres"}, {AppSecretName(name), owner}}
		},
		reservedDBs:   []string{"postgres", "template0", "template1"},
		reservedUsers: []string{"postgres", "streaming_replica"},
		minStorage:    "1Gi",
	}
	mysql = &engine{
		id: EngineMySQL, label: "MySQL", operator: "Percona Operator for MySQL", gvr: kube.PerconaMySQL,
		versions:     []Version{"8.4"},
		clusterLabel: kube.LabelInstance, container: "mysql", pvcPrefix: "datadir-",
		instancesPath: []string{"spec", "mysql", "size"}, resourcesPath: []string{"spec", "mysql", "resources"},
		storageSizePath:  []string{"spec", "mysql", "volumeSpec", "persistentVolumeClaim", "resources", "requests", "storage"},
		storageClassPath: []string{"spec", "mysql", "volumeSpec", "persistentVolumeClaim", "storageClassName"},
		secrets: func(name, owner string) []credential {
			return []credential{{AppSecretName(name), owner}}
		},
		reservedDBs: []string{"mysql", "sys", "information_schema", "performance_schema", "mysql_innodb_cluster_metadata", "sys_operator"},
		// Accounts of the server and the operator.
		reservedUsers: []string{"root", "operator", "monitor", "replication", "orchestrator", "xtrabackup", "heartbeat", "clusterset", "configurator"},
		// Bootstrapping the group with 1Gi ends in OOMKilled.
		minMemory: "2Gi", minStorage: "2Gi",
		quorum: true,
	}
	engines = []*engine{postgres, mysql}
)

// The functions refer back to the engines, so they are set here to avoid an initialization cycle.
func init() {
	postgres.build, postgres.summarize = BuildCluster, summarizePostgres
	postgres.parameters, postgres.setParameter = postgresSettings, setPostgresParameter
	mysql.build, mysql.summarize = buildMySQL, summarizeMySQL
	mysql.parameters, mysql.setParameter = mysqlSettings, setMySQLParameter
	mysql.fitMemory = resizeMySQLMemory
}

func engineByID(id string) *engine {
	for _, e := range engines {
		if e.id == id {
			return e
		}
	}
	return nil
}

// engineOf returns the engine that owns a custom resource.
func engineOf(obj *unstructured.Unstructured) *engine {
	if obj.GroupVersionKind().Group == kube.PerconaMySQL.Group {
		return mysql
	}
	return postgres
}

// EngineInfo describes an engine for the create wizard.
type EngineInfo struct {
	ID        string    `json:"id"`
	Label     string    `json:"label"`
	Versions  []Version `json:"versions"`
	MinMemory string    `json:"minMemory,omitempty"`
}

// Engines lists the supported engines.
func Engines() []EngineInfo {
	out := make([]EngineInfo, 0, len(engines))
	for _, e := range engines {
		out = append(out, EngineInfo{ID: e.id, Label: e.label, Versions: e.versions, MinMemory: e.minMemory})
	}
	return out
}

// Build returns the custom resource of a validated request.
func Build(r *CreateRequest) *unstructured.Unstructured { return engineByID(r.Engine).build(r) }

// Summarize converts a custom resource into the manager's Database model.
func Summarize(obj *unstructured.Unstructured, now time.Time) Database {
	e := engineOf(obj)
	d := e.summarize(obj, now)
	d.Engine = e.id
	if obj.GetDeletionTimestamp() != nil {
		d.Status, d.Phase, d.PhaseReason = status.Progressing, "Deleting", ""
	}
	return d
}
