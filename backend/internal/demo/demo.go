// Package demo runs the manager against in-memory fake Kubernetes clients seeded
// with sample databases, and simulates the operators reconciling new clusters,
// so the whole UI can be explored without a cluster (KDM_DEMO=true).
package demo

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/version"
	fakediscovery "k8s.io/client-go/discovery/fake"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/shjeon0708/kubedb-manager/backend/internal/cluster"
	"github.com/shjeon0708/kubedb-manager/backend/internal/database"
	"github.com/shjeon0708/kubedb-manager/backend/internal/kube"
)

// Operators says where the demo operator Deployments live.
var Operators = cluster.OperatorNamespaces{PostgreSQL: "cnpg-system", MySQL: "percona-mysql"}

var uid atomic.Int64

func newUID() types.UID { return types.UID(fmt.Sprintf("demo-%06d", uid.Add(1))) }

type sample struct {
	ns, name       string
	version        database.Version
	instances      int
	cpu, mem, size string
	age            time.Duration
	phase          string
	ready          int
	backup         bool
	oomPod         int // pod index with an OOMKilled history, -1 for none
}

var samples = []sample{
	{"production", "production", "16", 3, "2", "4Gi", "50Gi", 41 * 24 * time.Hour, "Cluster in healthy state", 3, true, -1},
	{"production", "orders", "16", 3, "1", "2Gi", "100Gi", 27 * 24 * time.Hour, "Cluster in healthy state", 3, true, -1},
	{"production", "billing", "16", 2, "1", "2Gi", "40Gi", 19 * 24 * time.Hour, "Cluster in healthy state", 1, true, 2},
	{"staging", "staging", "16", 1, "500m", "1Gi", "20Gi", 12 * 24 * time.Hour, "Cluster in healthy state", 1, true, -1},
	{"staging", "analytics", "17", 2, "1", "4Gi", "80Gi", 6 * 24 * time.Hour, "Cluster in healthy state", 2, false, -1},
	{"development", "development", "17", 1, "250m", "512Mi", "10Gi", 4 * time.Minute, "", 0, false, -1},
	{"production", "shop", mysqlVersion, 3, "1", "4Gi", "60Gi", 33 * 24 * time.Hour, mysqlReady, 3, false, -1},
}

// mysqlVersion marks a sample as a MySQL database; mysqlReady is the operator's healthy state.
const (
	mysqlVersion = "8.4"
	mysqlReady   = "ready"
)

// NewClients builds fake clients seeded with nodes, storage classes, the operator,
// sample databases with their pods, volumes and events.
func NewClients(now time.Time) *kube.Clients {
	scheme := runtime.NewScheme()
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(scheme, map[schema.GroupVersionResource]string{
		kube.CNPGCluster:         "ClusterList",
		kube.CNPGBackup:          "BackupList",
		kube.CNPGScheduledBackup: "ScheduledBackupList",
		kube.PerconaMySQL:        "PerconaServerMySQLList",
	})
	core := fake.NewSimpleClientset()
	disc := core.Discovery().(*fakediscovery.FakeDiscovery)
	disc.FakedServerVersion = &version.Info{GitVersion: "v1.31.4", Major: "1", Minor: "31"}
	disc.Resources = []*metav1.APIResourceList{{
		GroupVersion: kube.CNPGCluster.GroupVersion().String(),
		APIResources: []metav1.APIResource{
			{Name: "clusters", Kind: "Cluster", Namespaced: true},
			{Name: "backups", Kind: "Backup", Namespaced: true},
			{Name: "scheduledbackups", Kind: "ScheduledBackup", Namespaced: true},
		},
	}, {
		GroupVersion: kube.PerconaMySQL.GroupVersion().String(),
		APIResources: []metav1.APIResource{{Name: "perconaservermysqls", Kind: "PerconaServerMySQL", Namespaced: true}},
	}}

	ctx := context.Background()
	c := &kube.Clients{Core: core, Dynamic: dyn}
	seedInfra(ctx, c, now)
	for _, s := range samples {
		seedDatabase(ctx, c, s, now)
	}
	return c
}

func seedInfra(ctx context.Context, c *kube.Clients, now time.Time) {
	for _, ns := range []string{"production", "staging", "development", Operators.PostgreSQL, Operators.MySQL} {
		_, _ = c.Core.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: ns}}, metav1.CreateOptions{})
	}
	nodes := []struct {
		name, role, cpu, mem string
		pressure             bool
	}{
		{"cp-1", "control-plane", "4", "8Gi", false},
		{"worker-1", "", "8", "32Gi", false},
		{"worker-2", "", "8", "32Gi", false},
		{"worker-3", "", "8", "32Gi", true},
	}
	for _, n := range nodes {
		labels := map[string]string{"kubernetes.io/hostname": n.name}
		if n.role != "" {
			labels["node-role.kubernetes.io/"+n.role] = ""
		}
		conds := []corev1.NodeCondition{{Type: corev1.NodeReady, Status: corev1.ConditionTrue}}
		if n.pressure {
			conds = append(conds, corev1.NodeCondition{Type: corev1.NodeMemoryPressure, Status: corev1.ConditionTrue})
		}
		res := corev1.ResourceList{corev1.ResourceCPU: resource.MustParse(n.cpu), corev1.ResourceMemory: resource.MustParse(n.mem)}
		_, _ = c.Core.CoreV1().Nodes().Create(ctx, &corev1.Node{
			ObjectMeta: metav1.ObjectMeta{Name: n.name, Labels: labels, CreationTimestamp: metav1.NewTime(now.Add(-90 * 24 * time.Hour))},
			Status: corev1.NodeStatus{
				Capacity: res, Allocatable: res, Conditions: conds,
				NodeInfo: corev1.NodeSystemInfo{KubeletVersion: "v1.31.4"},
			},
		}, metav1.CreateOptions{})
	}

	yes := true
	del := corev1.PersistentVolumeReclaimDelete
	wait := storagev1.VolumeBindingWaitForFirstConsumer
	for _, sc := range []struct {
		name, prov string
		def        bool
	}{{"local-path", "rancher.io/local-path", true}, {"longhorn", "driver.longhorn.io", false}} {
		ann := map[string]string{}
		if sc.def {
			ann["storageclass.kubernetes.io/is-default-class"] = "true"
		}
		_, _ = c.Core.StorageV1().StorageClasses().Create(ctx, &storagev1.StorageClass{
			ObjectMeta: metav1.ObjectMeta{Name: sc.name, Annotations: ann}, Provisioner: sc.prov,
			AllowVolumeExpansion: &yes, ReclaimPolicy: &del, VolumeBindingMode: &wait,
		}, metav1.CreateOptions{})
	}

	one := int32(1)
	for _, op := range []struct{ ns, name, image string }{
		{Operators.PostgreSQL, "cnpg-controller-manager", "ghcr.io/cloudnative-pg/cloudnative-pg:1.25.1"},
		{Operators.MySQL, "ps-operator", "percona/percona-server-mysql-operator:1.3.0"},
	} {
		_, _ = c.Core.AppsV1().Deployments(op.ns).Create(ctx, &appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{Name: op.name, Namespace: op.ns},
			Spec: appsv1.DeploymentSpec{Replicas: &one, Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{
				Containers: []corev1.Container{{Name: "manager", Image: op.image}},
			}}},
			Status: appsv1.DeploymentStatus{ReadyReplicas: 1, Replicas: 1},
		}, metav1.CreateOptions{})
	}
}

func seedDatabase(ctx context.Context, c *kube.Clients, s sample, now time.Time) {
	req := database.CreateRequest{
		Name: s.name, Namespace: s.ns, Version: s.version, Instances: s.instances,
		Resources: database.Resources{CPURequest: s.cpu, CPULimit: s.cpu, MemoryRequest: s.mem, MemoryLimit: s.mem},
		Storage:   database.Storage{Size: s.size, StorageClass: "local-path"},
		Database:  "app", Owner: "app",
		Backup: database.BackupSettings{Enabled: s.backup, Schedule: "daily", RetentionDays: 14},
	}
	if s.version == mysqlVersion {
		req.Engine = database.EngineMySQL
	}
	req.Defaults()
	obj := database.Build(&req)
	created := now.Add(-s.age)
	obj.SetCreationTimestamp(metav1.NewTime(created))
	obj.SetUID(newUID())
	if s.phase != "" {
		setStatus(obj, s.phase, s.ready, s.name+"-1", created)
	}
	if req.Engine == database.EngineMySQL {
		setMySQLStatus(obj, s.phase, s.ready, created)
		_, _ = c.Dynamic.Resource(kube.PerconaMySQL).Namespace(s.ns).Create(ctx, obj, metav1.CreateOptions{})
		for i := range s.instances {
			createMySQLInstance(ctx, c, s.ns, s.name, i, s.size, created)
		}
		return
	}
	_, _ = c.Dynamic.Resource(kube.CNPGCluster).Namespace(s.ns).Create(ctx, obj, metav1.CreateOptions{})
	if s.phase == "" {
		return // still being reconciled by the simulator
	}
	for i := 1; i <= s.instances; i++ {
		ready := i <= s.ready
		oom := i == s.oomPod
		createInstance(ctx, c, s.ns, s.name, i, s.size, ready, oom, created)
	}
	recordEvent(ctx, c, s.ns, "Cluster", s.name, corev1.EventTypeNormal, "CreatingCluster", "Creating cluster "+s.name, created, 1)
	if s.ready < s.instances {
		pod := fmt.Sprintf("%s-%d", s.name, s.oomPod)
		recordEvent(ctx, c, s.ns, "Pod", pod, corev1.EventTypeWarning, "OOMKilling", "Memory cgroup out of memory: Killed process (postgres), container postgres OOMKilled", now.Add(-7*time.Minute), 4)
		recordEvent(ctx, c, s.ns, "Pod", pod, corev1.EventTypeWarning, "BackOff", "Back-off restarting failed container postgres", now.Add(-3*time.Minute), 9)
		recordEvent(ctx, c, s.ns, "Pod", pod, corev1.EventTypeWarning, "Unhealthy", "Readiness probe failed: HTTP probe failed with statuscode: 500", now.Add(-2*time.Minute), 14)
	}
	if s.name == "production" {
		recordEvent(ctx, c, s.ns, "Cluster", s.name, corev1.EventTypeNormal, "SwitchoverCompleted", "Switchover completed: production-1 is the new primary", now.Add(-6*24*time.Hour), 1)
		recordEvent(ctx, c, s.ns, "Pod", "production-3", corev1.EventTypeWarning, "Unhealthy", "Readiness probe failed: replica is lagging behind the primary (WAL receiver restarting)", now.Add(-18*time.Minute), 6)
	}
	if s.backup {
		recordEvent(ctx, c, s.ns, "ScheduledBackup", s.name+"-scheduled", corev1.EventTypeNormal, "BackupSchedule", "Scheduled backup "+s.name+" completed", now.Add(-5*time.Hour), 1)
	}
	if s.name == "staging" {
		recordEvent(ctx, c, s.ns, "Backup", s.name+"-20261214", corev1.EventTypeWarning, "BackupFailed", "Backup failed: VolumeSnapshot staging-1 did not become ready in time", now.Add(-26*time.Hour), 1)
	}
}

func setStatus(obj *unstructured.Unstructured, phase string, ready int, primary string, since time.Time) {
	instances, _, _ := unstructured.NestedInt64(obj.Object, "spec", "instances")
	_ = unstructured.SetNestedField(obj.Object, map[string]any{
		"phase":          phase,
		"readyInstances": int64(ready),
		"instances":      instances,
		"currentPrimary": primary,
		"targetPrimary":  primary,
		"conditions": []any{map[string]any{
			"type": "Ready", "status": boolStr(int64(ready) == instances), "reason": strings.ReplaceAll(phase, " ", ""),
			"message": phase, "lastTransitionTime": since.UTC().Format(time.RFC3339),
		}},
	}, "status")
}

func boolStr(b bool) string {
	if b {
		return "True"
	}
	return "False"
}

func createInstance(ctx context.Context, c *kube.Clients, ns, cluster string, i int, size string, ready, oom bool, created time.Time) {
	name := fmt.Sprintf("%s-%d", cluster, i)
	role := "replica"
	if i == 1 {
		role = "primary"
	}
	labels := map[string]string{kube.LabelCNPGCluster: cluster, kube.LabelCNPGRole: role, "cnpg.io/podRole": "instance"}
	readyCond := corev1.ConditionFalse
	if ready {
		readyCond = corev1.ConditionTrue
	}
	cs := corev1.ContainerStatus{Name: "postgres", Ready: ready, State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}}
	if oom {
		cs.RestartCount = 4
		cs.LastTerminationState.Terminated = &corev1.ContainerStateTerminated{Reason: "OOMKilled", ExitCode: 137}
		cs.State = corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff"}}
	}
	_, _ = c.Core.CoreV1().Pods(ns).Create(ctx, &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns, Labels: labels, CreationTimestamp: metav1.NewTime(created.Add(time.Duration(i) * time.Minute))},
		Spec:       corev1.PodSpec{NodeName: fmt.Sprintf("worker-%d", (i-1)%3+1)},
		Status: corev1.PodStatus{
			Phase: corev1.PodRunning, PodIP: fmt.Sprintf("10.42.%d.%d", i, 10+len(cluster)),
			Conditions:        []corev1.PodCondition{{Type: corev1.PodReady, Status: readyCond}},
			ContainerStatuses: []corev1.ContainerStatus{cs},
		},
	}, metav1.CreateOptions{})
	_, _ = c.Core.CoreV1().PersistentVolumeClaims(ns).Create(ctx, &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns, Labels: map[string]string{kube.LabelCNPGCluster: cluster, "cnpg.io/pvcRole": "PG_DATA"}, CreationTimestamp: metav1.NewTime(created)},
		Spec: corev1.PersistentVolumeClaimSpec{Resources: corev1.VolumeResourceRequirements{
			Requests: corev1.ResourceList{corev1.ResourceStorage: resource.MustParse(size)},
		}},
		Status: corev1.PersistentVolumeClaimStatus{Phase: corev1.ClaimBound},
	}, metav1.CreateOptions{})
}

func recordEvent(ctx context.Context, c *kube.Clients, ns, kind, name, typ, reason, msg string, at time.Time, count int32) {
	_, _ = c.Core.CoreV1().Events(ns).Create(ctx, &corev1.Event{
		ObjectMeta:     metav1.ObjectMeta{Name: fmt.Sprintf("%s.%d", name, uid.Add(1)), Namespace: ns, UID: newUID(), CreationTimestamp: metav1.NewTime(at)},
		InvolvedObject: corev1.ObjectReference{Kind: kind, Name: name, Namespace: ns},
		Type:           typ, Reason: reason, Message: msg, Count: count,
		FirstTimestamp: metav1.NewTime(at), LastTimestamp: metav1.NewTime(at),
	}, metav1.CreateOptions{})
}

// Simulate plays the operator: clusters without status get instances one by one
// and become healthy; pods and volumes of deleted clusters are removed.
func Simulate(ctx context.Context, c *kube.Clients, namespaces []string, log *slog.Logger) {
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		for _, ns := range namespaces {
			reconcile(ctx, c, ns, log)
		}
	}
}

func reconcile(ctx context.Context, c *kube.Clients, ns string, log *slog.Logger) {
	reconcileMySQL(ctx, c, ns, log)
	list, err := c.Dynamic.Resource(kube.CNPGCluster).Namespace(ns).List(ctx, metav1.ListOptions{})
	if err != nil {
		return
	}
	live := map[string]bool{}
	for i := range list.Items {
		obj := &list.Items[i]
		live[obj.GetName()] = true
		phase, _, _ := unstructured.NestedString(obj.Object, "status", "phase")
		instances, _, _ := unstructured.NestedInt64(obj.Object, "spec", "instances")
		ready, _, _ := unstructured.NestedInt64(obj.Object, "status", "readyInstances")
		name := obj.GetName()
		size, _, _ := unstructured.NestedString(obj.Object, "spec", "storage", "size")
		if phase == "Cluster in healthy state" {
			if !scale(ctx, c, ns, name, size, int(instances)) {
				continue
			}
			ready = instances
		}
		switch {
		case phase == "":
			// The fake API server does not stamp new objects; a real one does.
			if obj.GetCreationTimestamp().Time.IsZero() {
				obj.SetCreationTimestamp(metav1.NewTime(time.Now()))
			}
			setStatus(obj, "Setting up primary", 0, name+"-1", time.Now())
			recordEvent(ctx, c, ns, "Cluster", name, corev1.EventTypeNormal, "CreatingCluster", "Creating cluster "+name, time.Now(), 1)
		case ready < instances:
			createInstance(ctx, c, ns, name, int(ready)+1, size, true, false, time.Now())
			ready++
			next := "Creating a new replica"
			if ready == instances {
				next = "Cluster in healthy state"
			}
			setStatus(obj, next, int(ready), name+"-1", time.Now())
			recordEvent(ctx, c, ns, "Pod", fmt.Sprintf("%s-%d", name, ready), corev1.EventTypeNormal, "Started", "Started PostgreSQL instance", time.Now(), 1)
		default:
			setStatus(obj, "Cluster in healthy state", int(ready), name+"-1", time.Now())
		}
		if _, err := c.Dynamic.Resource(kube.CNPGCluster).Namespace(ns).UpdateStatus(ctx, obj, metav1.UpdateOptions{}); err != nil {
			log.Debug("demo: update status", "cluster", name, "err", err)
		}
	}

	sel := metav1.ListOptions{LabelSelector: kube.LabelCNPGCluster}
	if pods, err := c.Core.CoreV1().Pods(ns).List(ctx, sel); err == nil {
		for _, p := range pods.Items {
			if !live[p.Labels[kube.LabelCNPGCluster]] {
				_ = c.Core.CoreV1().Pods(ns).Delete(ctx, p.Name, metav1.DeleteOptions{})
			}
		}
	}
	if pvcs, err := c.Core.CoreV1().PersistentVolumeClaims(ns).List(ctx, sel); err == nil {
		for _, p := range pvcs.Items {
			if !live[p.Labels[kube.LabelCNPGCluster]] {
				_ = c.Core.CoreV1().PersistentVolumeClaims(ns).Delete(ctx, p.Name, metav1.DeleteOptions{})
			}
		}
	}
}

// scale adds or removes one instance of a healthy database so that it approaches the requested
// count, and reports whether the count has just been reached.
func scale(ctx context.Context, c *kube.Clients, ns, name, size string, want int) bool {
	pods, err := c.Core.CoreV1().Pods(ns).List(ctx, metav1.ListOptions{LabelSelector: kube.LabelCNPGCluster + "=" + name})
	if err != nil || len(pods.Items) == want {
		return false
	}
	n := len(pods.Items)
	if n < want {
		n++
		createInstance(ctx, c, ns, name, n, size, true, false, time.Now())
		return n == want
	}
	last := fmt.Sprintf("%s-%d", name, n)
	_ = c.Core.CoreV1().Pods(ns).Delete(ctx, last, metav1.DeleteOptions{})
	_ = c.Core.CoreV1().PersistentVolumeClaims(ns).Delete(ctx, last, metav1.DeleteOptions{})
	return n-1 == want
}
