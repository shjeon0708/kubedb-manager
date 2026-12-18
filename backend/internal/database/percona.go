package database

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/shjeon0708/kubedb-manager/backend/internal/kube"
	"github.com/shjeon0708/kubedb-manager/backend/internal/status"
)

const (
	// perconaCRVersion is the operator release the resource is written for.
	perconaCRVersion = "1.3.0"
	exporterImage    = "prom/mysqld-exporter:v0.17.2"
)

// mysqlImages are the server images tested with perconaCRVersion.
var mysqlImages = map[Version]string{"8.4": "percona/percona-server:8.4.11-11.1"}

// mysqlSettings are the MySQL settings offered in the UI, with the values each accepts.
// The operator owns replication, TLS and network settings, so anything else is refused.
var mysqlSettings = map[string]*regexp.Regexp{
	"max_connections":          regexp.MustCompile(`^[1-9][0-9]{1,4}$`),
	"innodb_buffer_pool_size":  mysqlSizeRe,
	"max_allowed_packet":       mysqlSizeRe,
	"tmp_table_size":           mysqlSizeRe,
	"wait_timeout":             regexp.MustCompile(`^[1-9][0-9]{0,6}$`),
	"innodb_lock_wait_timeout": regexp.MustCompile(`^[1-9][0-9]{0,5}$`),
}

var mysqlSizeRe = regexp.MustCompile(`^[1-9][0-9]{0,5}[MG]$`)

const mebibyte = int64(1 << 20)

// mysqlMemoryLines sizes the large MySQL buffers for a memory limit. MySQL and the operator default to
// a buffer pool of half the memory plus up to 1 GiB each for the group replication cache and for
// temporary tables, which gets small instances OOMKilled under load. Besides the pool, an instance
// was measured to need most of 1 GiB. The "loose_" prefix keeps these defaults apart from the
// settings a user chose: those follow later in my.cnf and win.
func mysqlMemoryLines(limit int64) []string {
	mib := limit / mebibyte
	pool := max(mib*3/4-1024, 128)
	instances := min(max(pool/1024, 1), 8)
	pool -= pool % (instances * 128) // MySQL rounds up to whole chunks of 128 MiB per pool instance
	return []string{
		fmt.Sprintf("loose_group_replication_message_cache_size=%d", 128*mebibyte),
		fmt.Sprintf("loose_innodb_buffer_pool_size=%dM", pool),
		fmt.Sprintf("loose_innodb_buffer_pool_instances=%d", instances),
		fmt.Sprintf("loose_temptable_max_ram=%dM", min(max(mib/16, 64), 1024)),
	}
}

// resizeMySQLMemory rewrites the memory defaults and checks a buffer pool size the user chose.
func resizeMySQLMemory(obj *unstructured.Unstructured) (field, msg string) {
	limit, err := resource.ParseQuantity(str(obj.Object, append(append([]string{}, mysql.resourcesPath...), "limits", "memory")...))
	if err != nil {
		return "", ""
	}
	lines := append([]string{"[mysqld]"}, mysqlMemoryLines(limit.Value())...)
	ours := map[string]bool{"[mysqld]": true, "": true}
	for _, l := range lines {
		k, _, _ := strings.Cut(l, "=")
		ours[k] = true
	}
	for _, l := range strings.Split(str(obj.Object, "spec", "mysql", "configuration"), "\n") {
		if k, _, _ := strings.Cut(l, "="); !ours[strings.TrimSpace(k)] {
			lines = append(lines, l)
		}
	}
	if err := unstructured.SetNestedField(obj.Object, strings.Join(lines, "\n")+"\n", "spec", "mysql", "configuration"); err != nil {
		return "parameters.innodb_buffer_pool_size", "Cannot change this field"
	}
	if v := mysqlParameters(obj)["innodb_buffer_pool_size"]; v != "" {
		pool, err := resource.ParseQuantity(v + "i") // my.cnf writes 1G for 1Gi
		if most := limit.Value()/mebibyte - 1280; err == nil && pool.Value()/mebibyte > most {
			return "parameters.innodb_buffer_pool_size", fmt.Sprintf("With a memory limit of %s, use %dM or less", limit.String(), most)
		}
	}
	return "", ""
}

// buildMySQL translates a validated request into a PerconaServerMySQL resource that uses group replication.
func buildMySQL(r *CreateRequest) *unstructured.Unstructured {
	pvc := map[string]any{
		"accessModes": []any{"ReadWriteOnce"},
		"resources":   map[string]any{"requests": map[string]any{"storage": r.Storage.Size}},
	}
	if r.Storage.StorageClass != "" {
		pvc["storageClassName"] = r.Storage.StorageClass
	}
	off := func() map[string]any { return map[string]any{"enabled": false} }
	labels := map[string]any{kube.LabelInstance: r.Name, "app.kubernetes.io/component": "database"}
	obj := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": kube.PerconaMySQL.GroupVersion().String(),
		"kind":       "PerconaServerMySQL",
		"metadata": map[string]any{
			"name": r.Name, "namespace": r.Namespace,
			"labels": map[string]any{kube.LabelManagedBy: kube.ManagerName},
			// The operator removes volumes and generated Secrets with the database, as CloudNativePG does.
			"finalizers": []any{"percona.com/delete-mysql-pods-in-order", "percona.com/delete-mysql-pvc", "percona.com/delete-ssl"},
		},
		"spec": map[string]any{
			"crVersion":             perconaCRVersion,
			"secretsName":           r.Name + "-secrets",
			"enableVolumeExpansion": true,
			"updateStrategy":        "SmartUpdate", // the primary is restarted last
			"upgradeOptions":        map[string]any{"apply": "disabled"},
			// One instance, and no proxy in front of the primary Service, are choices the operator asks to confirm.
			"unsafeFlags": map[string]any{"mysqlSize": true, "proxy": true, "proxySize": true},
			"users": []any{map[string]any{
				"name": r.Owner, "dbs": []any{r.Database}, "hosts": []any{"%"}, "grants": []any{"ALL"},
				"passwordSecretRef": map[string]any{"name": AppSecretName(r.Name), "key": "password"},
			}},
			"mysql": map[string]any{
				"clusterType":   "group-replication",
				"autoRecovery":  true,
				"image":         mysqlImages[r.Version],
				"size":          int64(r.Instances),
				"exposePrimary": map[string]any{"enabled": true},
				"resources": map[string]any{
					"requests": map[string]any{"cpu": r.Resources.CPURequest, "memory": r.Resources.MemoryRequest},
					"limits":   map[string]any{"cpu": r.Resources.CPULimit, "memory": r.Resources.MemoryLimit},
				},
				"volumeSpec": map[string]any{"persistentVolumeClaim": pvc},
				// The probes run a query, and with the operator's defaults a primary that is only short of CPU is
				// restarted. Allow slow answers; a member that dropped out of the group fails at once, so it
				// is still restarted within about a minute.
				"livenessProbe":  mysqlProbe(15, 10, 30, 6),
				"readinessProbe": mysqlProbe(30, 5, 10, 6),
				// The operator's default refuses two instances on one node; prefer to spread them instead.
				"affinity": map[string]any{"advanced": map[string]any{"podAntiAffinity": map[string]any{
					"preferredDuringSchedulingIgnoredDuringExecution": []any{map[string]any{
						"weight": int64(100),
						"podAffinityTerm": map[string]any{
							"topologyKey": "kubernetes.io/hostname", "labelSelector": map[string]any{"matchLabels": labels},
						},
					}},
				}}},
				"sidecars": []any{mysqlExporter(r.Name)},
			},
			"proxy":        map[string]any{"haproxy": off(), "router": off()},
			"orchestrator": off(),
			"backup":       off(),
		},
	}}
	resizeMySQLMemory(obj)
	return obj
}

func mysqlProbe(delay, period, timeout, failures int64) map[string]any {
	return map[string]any{
		"initialDelaySeconds": delay, "periodSeconds": period, "timeoutSeconds": timeout,
		"failureThreshold": failures, "successThreshold": int64(1),
	}
}

func mysqlExporter(name string) map[string]any {
	return map[string]any{
		"name": "exporter", "image": exporterImage,
		"args": []any{
			"--mysqld.address=127.0.0.1:3306", "--mysqld.username=monitor",
			// Also works around an exporter bug: without a connection option, a password containing "?" breaks the login.
			"--tls.insecure-skip-verify",
			"--collect.info_schema.innodb_tablespaces",
			"--collect.perf_schema.replication_applier_status_by_worker",
		},
		"env": []any{map[string]any{"name": "MYSQLD_EXPORTER_PASSWORD", "valueFrom": map[string]any{
			"secretKeyRef": map[string]any{"name": name + "-secrets", "key": "monitor"},
		}}},
		"ports": []any{map[string]any{"name": "metrics", "containerPort": int64(9104)}},
		"resources": map[string]any{
			"requests": map[string]any{"cpu": "10m", "memory": "32Mi"},
			"limits":   map[string]any{"memory": "128Mi"},
		},
	}
}

// summarizeMySQL converts a PerconaServerMySQL resource into the manager's Database model.
func summarizeMySQL(obj *unstructured.Unstructured, now time.Time) Database {
	name, ns := obj.GetName(), obj.GetNamespace()
	get := func(path ...string) string { return str(obj.Object, path...) }
	field := func(base []string, more ...string) string {
		return get(append(append([]string{}, base...), more...)...)
	}

	user, dbName := "root", ""
	secret := get("spec", "secretsName")
	if users, _, _ := unstructured.NestedSlice(obj.Object, "spec", "users"); len(users) > 0 {
		if u, ok := users[0].(map[string]any); ok {
			user, secret = str(u, "name"), str(u, "passwordSecretRef", "name")
			if dbs, _, _ := unstructured.NestedStringSlice(u, "dbs"); len(dbs) > 0 {
				dbName = dbs[0]
			}
		}
	}
	image := get("spec", "mysql", "image")
	d := Database{
		ID: ns + "/" + name, Name: name, Namespace: ns,
		Version: versionFromImage(image), Image: image,
		Instances:      int(num(obj.Object, mysql.instancesPath...)),
		ReadyInstances: int(num(obj.Object, "status", "mysql", "ready")),
		Phase:          get("status", "state"),
		Resources: Resources{
			CPURequest: field(mysql.resourcesPath, "requests", "cpu"), CPULimit: field(mysql.resourcesPath, "limits", "cpu"),
			MemoryRequest: field(mysql.resourcesPath, "requests", "memory"), MemoryLimit: field(mysql.resourcesPath, "limits", "memory"),
		},
		Storage:    Storage{Size: get(mysql.storageSizePath...), StorageClass: get(mysql.storageClassPath...)},
		Parameters: mysqlParameters(obj),
		Connection: Connection{
			ReadWriteService: fmt.Sprintf("%s-mysql-primary.%s.svc", name, ns),
			ReadOnlyService:  fmt.Sprintf("%s-mysql.%s.svc", name, ns),
			Port:             3306, Database: dbName, User: user, SecretName: secret,
		},
		Managed:   obj.GetLabels()[kube.LabelManagedBy] == kube.ManagerName,
		CreatedAt: obj.GetCreationTimestamp().Time,
	}
	since := d.CreatedAt
	for _, c := range Conditions(obj) {
		switch {
		case c.Type == "Ready" && c.LastTransitionTime.After(since):
			since = c.LastTransitionTime
		case c.Type == "Error" && c.Status == "True":
			d.PhaseReason = c.Message
		}
	}
	age := now.Sub(since)
	if since.IsZero() {
		age = 0
	}
	d.Status = mysqlStatus(d.Phase, d.Instances, d.ReadyInstances, age)
	return d
}

// mysqlStartGrace is how long a MySQL cluster may be unready before it counts as a problem.
// A rolling change of three small instances was measured at nine minutes.
const mysqlStartGrace = 15 * time.Minute

// mysqlStatus maps the operator's state onto the shared status vocabulary. The operator reports
// "initializing" both for a normal rollout and for a pod that never starts, so time decides.
func mysqlStatus(state string, instances, ready int, unreadyFor time.Duration) status.Status {
	broken := func() status.Status {
		switch {
		case ready == 0:
			return status.Failed
		case ready >= instances-1:
			return status.Warning // one member is missing, as during a long rolling change
		}
		return status.Degraded
	}
	switch state {
	case "ready":
		if ready < instances {
			return status.Progressing // the operator has not acted on a new size yet
		}
		return status.Healthy
	case "", "initializing", "stopping":
		if unreadyFor < mysqlStartGrace {
			return status.Progressing
		}
		return broken()
	case "error":
		// Reported for a moment while a new cluster has no topology yet.
		if unreadyFor < 2*time.Minute {
			return status.Progressing
		}
		return broken()
	case "paused":
		return status.Warning
	}
	return status.Unknown
}

// mysqlParameters reads the editable settings from the my.cnf fragment of the resource.
func mysqlParameters(obj *unstructured.Unstructured) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(str(obj.Object, "spec", "mysql", "configuration"), "\n") {
		k, v, ok := strings.Cut(line, "=")
		k = strings.TrimSpace(k)
		if _, editable := mysqlSettings[k]; ok && editable {
			out[k] = strings.TrimSpace(v)
		}
	}
	return out
}

// setMySQLParameter replaces one setting and leaves every other line of the fragment alone.
func setMySQLParameter(obj *unstructured.Unstructured, key, value string) error {
	lines := []string{}
	for _, line := range strings.Split(strings.TrimRight(str(obj.Object, "spec", "mysql", "configuration"), "\n"), "\n") {
		k, _, _ := strings.Cut(line, "=")
		if strings.TrimSpace(k) != key {
			lines = append(lines, line)
		}
	}
	if value != "" {
		lines = append(lines, key+"="+value)
	}
	return unstructured.SetNestedField(obj.Object, strings.Join(lines, "\n")+"\n", "spec", "mysql", "configuration")
}
