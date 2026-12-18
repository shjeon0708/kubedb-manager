package database

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/shjeon0708/kubedb-manager/backend/internal/kube"
	"github.com/shjeon0708/kubedb-manager/backend/internal/status"
)

// Annotations the manager keeps on the Cluster resource.
const (
	annBackupSchedule  = "kubedb-manager.io/backup-schedule"
	annBackupRetention = "kubedb-manager.io/backup-retention-days"
)

// SuperuserSecretName and AppSecretName are the Secrets the manager creates for a database.
func SuperuserSecretName(name string) string { return name + "-superuser" }
func AppSecretName(name string) string       { return name + "-app" }

// ImageFor returns the operand image of a PostgreSQL major version.
func ImageFor(version Version) string { return fmt.Sprintf("%s:%s", DefaultImageRepo, version) }

// BuildCluster translates a validated request into a CloudNativePG Cluster resource.
func BuildCluster(r *CreateRequest) *unstructured.Unstructured {
	storage := map[string]any{"size": r.Storage.Size}
	if r.Storage.StorageClass != "" {
		storage["storageClass"] = r.Storage.StorageClass
	}
	annotations := map[string]any{}
	spec := map[string]any{
		"instances": int64(r.Instances),
		"imageName": ImageFor(r.Version),
		// Let the operator switch the primary over on its own during rolling updates.
		"primaryUpdateStrategy": "unsupervised",
		"enableSuperuserAccess": true,
		"superuserSecret":       map[string]any{"name": SuperuserSecretName(r.Name)},
		"storage":               storage,
		"resources": map[string]any{
			"requests": map[string]any{"cpu": r.Resources.CPURequest, "memory": r.Resources.MemoryRequest},
			"limits":   map[string]any{"cpu": r.Resources.CPULimit, "memory": r.Resources.MemoryLimit},
		},
		"bootstrap": map[string]any{
			"initdb": map[string]any{
				"database": r.Database,
				"owner":    r.Owner,
				"secret":   map[string]any{"name": AppSecretName(r.Name)},
			},
		},
		"affinity": map[string]any{
			"enablePodAntiAffinity": true,
			"topologyKey":           "kubernetes.io/hostname",
			"podAntiAffinityType":   "preferred",
		},
		"monitoring": map[string]any{"enablePodMonitor": false},
	}
	if r.Backup.Enabled {
		snap := map[string]any{}
		if r.Backup.SnapshotClass != "" {
			snap["className"] = r.Backup.SnapshotClass
		}
		spec["backup"] = map[string]any{"volumeSnapshot": snap}
		annotations[annBackupSchedule] = r.Backup.Schedule
		annotations[annBackupRetention] = strconv.Itoa(r.Backup.RetentionDays)
	}

	meta := map[string]any{
		"name":      r.Name,
		"namespace": r.Namespace,
		"labels":    map[string]any{kube.LabelManagedBy: kube.ManagerName},
	}
	if len(annotations) > 0 {
		meta["annotations"] = annotations
	}
	return &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": kube.CNPGCluster.GroupVersion().String(),
		"kind":       "Cluster",
		"metadata":   meta,
		"spec":       spec,
	}}
}

// BuildScheduledBackup creates the ScheduledBackup that takes the periodic backups.
func BuildScheduledBackup(r *CreateRequest) *unstructured.Unstructured {
	return &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": kube.CNPGScheduledBackup.GroupVersion().String(),
		"kind":       "ScheduledBackup",
		"metadata": map[string]any{
			"name":      r.Name + "-scheduled",
			"namespace": r.Namespace,
			"labels":    map[string]any{kube.LabelManagedBy: kube.ManagerName, kube.LabelCNPGCluster: r.Name},
		},
		"spec": map[string]any{
			"schedule":             CronFor(r.Backup.Schedule),
			"method":               "volumeSnapshot",
			"backupOwnerReference": "self",
			"immediate":            true,
			"cluster":              map[string]any{"name": r.Name},
		},
	}}
}

// summarizePostgres converts a Cluster resource into the manager's Database model.
func summarizePostgres(obj *unstructured.Unstructured, now time.Time) Database {
	name, ns := obj.GetName(), obj.GetNamespace()
	image := str(obj.Object, "spec", "imageName")
	instances := int(num(obj.Object, "spec", "instances"))
	ready := int(num(obj.Object, "status", "readyInstances"))
	phase := str(obj.Object, "status", "phase")
	dbName := str(obj.Object, "spec", "bootstrap", "initdb", "database")
	owner := str(obj.Object, "spec", "bootstrap", "initdb", "owner")
	if dbName == "" {
		dbName = "app"
	}
	if owner == "" {
		owner = dbName
	}

	d := Database{
		ID:             ns + "/" + name,
		Name:           name,
		Namespace:      ns,
		Engine:         EnginePostgreSQL,
		Version:        versionFromImage(image),
		Image:          image,
		Instances:      instances,
		ReadyInstances: ready,
		Phase:          phase,
		PhaseReason:    str(obj.Object, "status", "phaseReason"),
		CurrentPrimary: str(obj.Object, "status", "currentPrimary"),
		Resources: Resources{
			CPURequest:    str(obj.Object, "spec", "resources", "requests", "cpu"),
			CPULimit:      str(obj.Object, "spec", "resources", "limits", "cpu"),
			MemoryRequest: str(obj.Object, "spec", "resources", "requests", "memory"),
			MemoryLimit:   str(obj.Object, "spec", "resources", "limits", "memory"),
		},
		Storage: Storage{
			Size:         str(obj.Object, "spec", "storage", "size"),
			StorageClass: str(obj.Object, "spec", "storage", "storageClass"),
		},
		Parameters: postgresParameters(obj),
		Connection: Connection{
			ReadWriteService: fmt.Sprintf("%s-rw.%s.svc", name, ns),
			ReadOnlyService:  fmt.Sprintf("%s-ro.%s.svc", name, ns),
			Port:             5432,
			Database:         dbName,
			User:             owner,
			SecretName:       AppSecretName(name),
		},
		Managed:   obj.GetLabels()[kube.LabelManagedBy] == kube.ManagerName,
		CreatedAt: obj.GetCreationTimestamp().Time,
	}
	if sched := obj.GetAnnotations()[annBackupSchedule]; sched != "" {
		ret, _ := strconv.Atoi(obj.GetAnnotations()[annBackupRetention])
		d.Backup = &BackupSettings{
			Enabled:       true,
			Schedule:      sched,
			RetentionDays: ret,
			SnapshotClass: str(obj.Object, "spec", "backup", "volumeSnapshot", "className"),
		}
	}
	age := now.Sub(d.CreatedAt)
	if d.CreatedAt.IsZero() {
		age = 0 // just created; the API server has not reported a timestamp yet
	}
	d.Status = clusterStatus(phase, instances, ready, age)
	return d
}

// clusterStatus maps CloudNativePG's free-text phase onto the shared status vocabulary.
func clusterStatus(phase string, instances, ready int, age time.Duration) status.Status {
	p := strings.ToLower(phase)
	switch {
	case p == "":
		if age < 10*time.Minute {
			return status.Progressing
		}
		return status.Unknown
	case strings.Contains(p, "healthy"):
		switch {
		case ready >= instances:
			return status.Healthy
		case ready == 0:
			return status.Failed
		default:
			return status.Warning
		}
	case strings.Contains(p, "failing over"), strings.Contains(p, "switchover"):
		return status.Degraded
	case strings.Contains(p, "unable"), strings.Contains(p, "cannot"), strings.Contains(p, "fail"):
		return status.Failed
	default:
		return status.Progressing
	}
}

// Conditions reads the Cluster's status conditions.
func Conditions(obj *unstructured.Unstructured) []Condition {
	raw, _, _ := unstructured.NestedSlice(obj.Object, "status", "conditions")
	out := make([]Condition, 0, len(raw))
	for _, c := range raw {
		m, ok := c.(map[string]any)
		if !ok {
			continue
		}
		t, _ := time.Parse(time.RFC3339, str(m, "lastTransitionTime"))
		out = append(out, Condition{
			Type: str(m, "type"), Status: str(m, "status"), Reason: str(m, "reason"),
			Message: str(m, "message"), LastTransitionTime: t,
		})
	}
	return out
}

func versionFromImage(image string) string {
	i := strings.LastIndex(image, ":")
	if i < 0 {
		return ""
	}
	tag := image[i+1:]
	// Tags look like "16", "16.4" or "16.4-bookworm"; keep the version part.
	if j := strings.IndexAny(tag, "-@"); j >= 0 {
		tag = tag[:j]
	}
	return tag
}

func str(obj map[string]any, path ...string) string {
	v, _, _ := unstructured.NestedFieldNoCopy(obj, path...)
	switch t := v.(type) {
	case string:
		return t
	case int64:
		return strconv.FormatInt(t, 10)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	}
	return ""
}

func num(obj map[string]any, path ...string) int64 {
	v, _, _ := unstructured.NestedFieldNoCopy(obj, path...)
	switch t := v.(type) {
	case int64:
		return t
	case int:
		return int64(t)
	case float64:
		return int64(t)
	}
	return 0
}

// postgresParameters returns the editable settings that are set on a Cluster.
func postgresParameters(obj *unstructured.Unstructured) map[string]string {
	out := map[string]string{}
	for k := range postgres.parameters {
		if v := str(obj.Object, "spec", "postgresql", "parameters", k); v != "" {
			out[k] = v
		}
	}
	return out
}

func setPostgresParameter(obj *unstructured.Unstructured, key, value string) error {
	if value == "" {
		unstructured.RemoveNestedField(obj.Object, "spec", "postgresql", "parameters", key)
		return nil
	}
	return unstructured.SetNestedField(obj.Object, value, "spec", "postgresql", "parameters", key)
}
