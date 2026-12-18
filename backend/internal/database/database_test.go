package database

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/shjeon0708/kubedb-manager/backend/internal/apperr"
	"github.com/shjeon0708/kubedb-manager/backend/internal/kube"
	"github.com/shjeon0708/kubedb-manager/backend/internal/status"
)

func allowAll(ns string) bool { return ns == "db" }

func validRequest() CreateRequest {
	r := CreateRequest{Name: "orders", Namespace: "db"}
	r.Defaults()
	return r
}

func TestValidate(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*CreateRequest)
		field  string
	}{
		{"valid", func(*CreateRequest) {}, ""},
		{"uppercase name", func(r *CreateRequest) { r.Name = "Orders" }, "name"},
		{"name too long", func(r *CreateRequest) { r.Name = strings.Repeat("a", 41) }, "name"},
		{"foreign namespace", func(r *CreateRequest) { r.Namespace = "kube-system" }, "namespace"},
		{"unsupported version", func(r *CreateRequest) { r.Version = "12" }, "version"},
		{"zero instances", func(r *CreateRequest) { r.Instances = -1 }, "instances"},
		{"reserved database", func(r *CreateRequest) { r.Database = "postgres" }, "database"},
		{"reserved owner", func(r *CreateRequest) { r.Owner = "streaming_replica" }, "owner"},
		{"limit below request", func(r *CreateRequest) { r.Resources.MemoryLimit = "512Mi" }, "resources.memoryLimit"},
		{"bad cpu", func(r *CreateRequest) { r.Resources.CPURequest = "lots" }, "resources.cpuRequest"},
		{"tiny storage", func(r *CreateRequest) { r.Storage.Size = "500Mi" }, "storage.size"},
		{"bad schedule", func(r *CreateRequest) { r.Backup = BackupSettings{Enabled: true, Schedule: "* * *", RetentionDays: 7} }, "backup.schedule"},
		{"bad retention", func(r *CreateRequest) {
			r.Backup = BackupSettings{Enabled: true, Schedule: "daily", RetentionDays: 999}
		}, "backup.retentionDays"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := validRequest()
			tc.mutate(&r)
			err := r.Validate(allowAll)
			if tc.field == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			e := apperr.As(err)
			if e.Kind != apperr.Invalid || e.Fields[tc.field] == "" {
				t.Fatalf("want field error on %q, got %+v", tc.field, e)
			}
		})
	}
}

func TestBuildClusterAndSummarizeRoundTrip(t *testing.T) {
	r := validRequest()
	r.Version, r.Instances = "17", 3
	r.Storage = Storage{Size: "50Gi", StorageClass: "fast"}
	r.Backup = BackupSettings{Enabled: true, Schedule: "weekly", RetentionDays: 30, SnapshotClass: "csi-snap"}
	obj := BuildCluster(&r)

	if got := obj.GetLabels()[kube.LabelManagedBy]; got != kube.ManagerName {
		t.Fatalf("managed-by label = %q", got)
	}
	if img, _, _ := unstructured.NestedString(obj.Object, "spec", "imageName"); img != "ghcr.io/cloudnative-pg/postgresql:17" {
		t.Fatalf("image = %q", img)
	}
	if s, _, _ := unstructured.NestedString(obj.Object, "spec", "superuserSecret", "name"); s != "orders-superuser" {
		t.Fatalf("superuser secret = %q", s)
	}

	now := time.Now()
	obj.SetCreationTimestamp(metav1.NewTime(now.Add(-time.Hour)))
	_ = unstructured.SetNestedField(obj.Object, map[string]any{"phase": "Cluster in healthy state", "readyInstances": int64(3), "currentPrimary": "orders-1"}, "status")
	d := Summarize(obj, now)
	if d.ID != "db/orders" || d.Version != "17" || d.Instances != 3 || d.Status != status.Healthy || !d.Managed {
		t.Fatalf("unexpected summary: %+v", d)
	}
	if d.Storage.StorageClass != "fast" || d.Backup == nil || d.Backup.Schedule != "weekly" || d.Backup.RetentionDays != 30 || d.Backup.SnapshotClass != "csi-snap" {
		t.Fatalf("storage/backup not round-tripped: %+v %+v", d.Storage, d.Backup)
	}
	if d.Connection.ReadWriteService != "orders-rw.db.svc" || d.Connection.SecretName != "orders-app" {
		t.Fatalf("connection: %+v", d.Connection)
	}
}

func TestClusterStatus(t *testing.T) {
	cases := []struct {
		phase       string
		inst, ready int
		age         time.Duration
		want        status.Status
	}{
		{"", 3, 0, time.Minute, status.Progressing},
		{"", 3, 0, time.Hour, status.Unknown},
		{"Cluster in healthy state", 3, 3, 0, status.Healthy},
		{"Cluster in healthy state", 3, 2, 0, status.Warning},
		{"Cluster in healthy state", 3, 0, 0, status.Failed},
		{"Failing over", 3, 2, 0, status.Degraded},
		{"Switchover in progress", 3, 3, 0, status.Degraded},
		{"Unable to create required cluster objects", 3, 0, 0, status.Failed},
		{"Creating a new replica", 3, 1, 0, status.Progressing},
	}
	for _, tc := range cases {
		if got := clusterStatus(tc.phase, tc.inst, tc.ready, tc.age); got != tc.want {
			t.Errorf("clusterStatus(%q,%d,%d) = %s, want %s", tc.phase, tc.inst, tc.ready, got, tc.want)
		}
	}
}

func TestVersionFromImage(t *testing.T) {
	for img, want := range map[string]string{
		"ghcr.io/cloudnative-pg/postgresql:16":            "16",
		"ghcr.io/cloudnative-pg/postgresql:16.4-bookworm": "16.4",
		"postgres": "",
	} {
		if got := versionFromImage(img); got != want {
			t.Errorf("versionFromImage(%q) = %q, want %q", img, got, want)
		}
	}
}

func TestApplyReplicationLag(t *testing.T) {
	d := Database{Instances: 3, Status: status.Healthy}
	if dg := ApplyReplicationLag(&d, 1); dg != nil || d.Status != status.Healthy {
		t.Fatal("small lag must not change status")
	}
	if dg := ApplyReplicationLag(&d, 12.5); dg == nil || d.Status != status.Degraded {
		t.Fatalf("12.5s lag should degrade, got %s", d.Status)
	}
	single := Database{Instances: 1, Status: status.Healthy}
	if dg := ApplyReplicationLag(&single, 30); dg != nil {
		t.Fatal("single instance has no replicas to lag")
	}
}

// ---- service ----

func newTestService(t *testing.T, objs ...runtime.Object) (*Service, *fake.Clientset, *dynamicfake.FakeDynamicClient) {
	t.Helper()
	core := fake.NewSimpleClientset()
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), map[schema.GroupVersionResource]string{
		kube.CNPGCluster: "ClusterList", kube.CNPGScheduledBackup: "ScheduledBackupList", kube.PerconaMySQL: "PerconaServerMySQLList",
	}, objs...)
	pw := func() (string, error) { return "secret-pw", nil }
	svc := NewService(&kube.Clients{Core: core, Dynamic: dyn}, []string{"db"}, allowAll, pw, slog.New(slog.NewTextHandler(io.Discard, nil)))
	return svc, core, dyn
}

func TestCreateWritesSecretsClusterAndSchedule(t *testing.T) {
	svc, core, dyn := newTestService(t)
	r := validRequest()
	r.Backup = BackupSettings{Enabled: true}
	d, err := svc.Create(context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	if d.ID != "db/orders" {
		t.Fatalf("id = %s", d.ID)
	}
	for _, n := range []string{"orders-superuser", "orders-app"} {
		sec, err := core.CoreV1().Secrets("db").Get(context.Background(), n, metav1.GetOptions{})
		if err != nil {
			t.Fatalf("secret %s: %v", n, err)
		}
		if sec.Type != corev1.SecretTypeBasicAuth || sec.StringData["password"] != "secret-pw" {
			t.Fatalf("secret %s malformed: %+v", n, sec)
		}
	}
	sb, err := dyn.Resource(kube.CNPGScheduledBackup).Namespace("db").Get(context.Background(), "orders-scheduled", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("scheduled backup: %v", err)
	}
	if s, _, _ := unstructured.NestedString(sb.Object, "spec", "schedule"); s != SchedulePresets["daily"] {
		t.Fatalf("schedule = %q", s)
	}
}

func TestCreateRollsBackSecretsWhenClusterFails(t *testing.T) {
	svc, core, dyn := newTestService(t)
	dyn.PrependReactor("create", "clusters", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("admission webhook denied")
	})
	if _, err := svc.Create(context.Background(), validRequest()); err == nil {
		t.Fatal("expected error")
	}
	secrets, _ := core.CoreV1().Secrets("db").List(context.Background(), metav1.ListOptions{})
	if len(secrets.Items) != 0 {
		t.Fatalf("secrets left behind: %d", len(secrets.Items))
	}
}

func TestCreateRejectsDuplicate(t *testing.T) {
	r := validRequest()
	svc, _, _ := newTestService(t, BuildCluster(&r))
	_, err := svc.Create(context.Background(), r)
	if apperr.As(err).Kind != apperr.Conflict {
		t.Fatalf("want conflict, got %v", err)
	}
}

func TestDeleteRequiresConfirmationAndOwnership(t *testing.T) {
	r := validRequest()
	managed := BuildCluster(&r)
	foreign := BuildCluster(&CreateRequest{Name: "legacy", Namespace: "db"})
	foreign.SetLabels(nil)
	svc, _, dyn := newTestService(t, managed, foreign)
	ctx := context.Background()

	if err := svc.Delete(ctx, "db", "orders", "wrong"); apperr.As(err).Kind != apperr.Invalid {
		t.Fatalf("want invalid without confirmation, got %v", err)
	}
	if err := svc.Delete(ctx, "db", "legacy", "legacy"); apperr.As(err).Kind != apperr.Forbidden {
		t.Fatalf("want forbidden for unmanaged cluster, got %v", err)
	}
	if err := svc.Delete(ctx, "db", "orders", "orders"); err != nil {
		t.Fatal(err)
	}
	if _, err := dyn.Resource(kube.CNPGCluster).Namespace("db").Get(ctx, "orders", metav1.GetOptions{}); err == nil {
		t.Fatal("cluster still exists")
	}
}

func TestNamespaceGuard(t *testing.T) {
	svc, _, _ := newTestService(t)
	if _, err := svc.List(context.Background(), "kube-system"); apperr.As(err).Kind != apperr.Forbidden {
		t.Fatalf("want forbidden, got %v", err)
	}
	if _, err := svc.Get(context.Background(), "kube-system", "x"); apperr.As(err).Kind != apperr.Forbidden {
		t.Fatalf("want forbidden, got %v", err)
	}
}

func TestDiagnoseFindsOOMAndPendingVolume(t *testing.T) {
	d := Database{Instances: 2, ReadyInstances: 1, Status: status.Warning}
	got := Diagnose(d, []Instance{
		{Name: "orders-1", Role: "primary", Ready: true},
		{Name: "orders-2", LastTermination: "OOMKilled", Restarts: 5},
		{Name: "orders-3", PVC: "orders-3", PVCPhase: "Pending"},
	})
	codes := map[string]bool{}
	for _, g := range got {
		codes[g.Code] = true
	}
	for _, want := range []string{"InstancesNotReady", "OOMKilled", "VolumePending"} {
		if !codes[want] {
			t.Errorf("missing diagnosis %s in %v", want, codes)
		}
	}
}

func TestInstancesDuringProvisioning(t *testing.T) {
	svc, core, _ := newTestService(t)
	ctx := context.Background()
	created := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	labels := map[string]string{kube.LabelCNPGCluster: "orders"}
	isController := true
	job := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "orders-1-initdb-abcde", Namespace: "db", Labels: labels,
			OwnerReferences: []metav1.OwnerReference{{Kind: "Job", Name: "orders-1-initdb", Controller: &isController}}},
		Status: corev1.PodStatus{Phase: corev1.PodSucceeded},
	}
	pvc := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "orders-1", Namespace: "db", Labels: labels, CreationTimestamp: metav1.NewTime(created)},
		Status:     corev1.PersistentVolumeClaimStatus{Phase: corev1.ClaimPending},
	}
	if _, err := core.CoreV1().Pods("db").Create(ctx, job, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := core.CoreV1().PersistentVolumeClaims("db").Create(ctx, pvc, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		age       time.Duration
		want      status.Status
		diagnoses int
	}{
		{5 * time.Second, status.Progressing, 0},
		{10 * time.Minute, status.Failed, 1},
	} {
		svc.now = func() time.Time { return created.Add(tc.age) }
		got, err := svc.instances(ctx, postgres, Database{Name: "orders", Namespace: "db", Instances: 1})
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0].Name != "orders-1" {
			t.Fatalf("job pods must not be listed as instances: %+v", got)
		}
		if got[0].Status != tc.want {
			t.Errorf("after %s: status = %s, want %s", tc.age, got[0].Status, tc.want)
		}
		if n := len(Diagnose(Database{Instances: 2, Status: status.Progressing}, got)); n != tc.diagnoses {
			t.Errorf("after %s: %d diagnoses, want %d", tc.age, n, tc.diagnoses)
		}
	}
}

func TestUpdate(t *testing.T) {
	ctx := context.Background()
	r := validRequest()
	svc, core, dyn := newTestService(t, BuildCluster(&r))
	yes, n, size := true, 5, "20Gi"
	sc := &storagev1.StorageClass{ObjectMeta: metav1.ObjectMeta{Name: "fixed", Annotations: map[string]string{"storageclass.kubernetes.io/is-default-class": "true"}}}
	if _, err := core.StorageV1().StorageClasses().Create(ctx, sc, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}

	fieldError := func(req UpdateRequest, field string) {
		t.Helper()
		_, err := svc.Update(ctx, "db", "orders", req)
		if e := apperr.As(err); err == nil || e.Fields[field] == "" {
			t.Fatalf("want field error on %s, got %v", field, err)
		}
	}
	small, zero := "1Gi", 0
	fieldError(UpdateRequest{StorageSize: &size}, "storageSize") // the class cannot expand
	fieldError(UpdateRequest{StorageSize: &small}, "storageSize")
	fieldError(UpdateRequest{Instances: &zero}, "instances")
	fieldError(UpdateRequest{Parameters: map[string]string{"wal_level": "minimal"}}, "parameters.wal_level")
	fieldError(UpdateRequest{Parameters: map[string]string{"work_mem": "lots"}}, "parameters.work_mem")
	fieldError(UpdateRequest{Resources: &Resources{CPURequest: "2", CPULimit: "1", MemoryRequest: "1Gi", MemoryLimit: "1Gi"}}, "resources.cpuLimit")

	sc.AllowVolumeExpansion = &yes
	if _, err := core.StorageV1().StorageClasses().Update(ctx, sc, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	d, err := svc.Update(ctx, "db", "orders", UpdateRequest{Instances: &n, StorageSize: &size, Parameters: map[string]string{"max_connections": "200"}})
	if err != nil {
		t.Fatal(err)
	}
	if d.Instances != 5 || d.Storage.Size != "20Gi" || d.Parameters["max_connections"] != "200" || d.Resources.CPURequest != "500m" {
		t.Fatalf("unexpected result: %+v", d)
	}
	d, err = svc.Update(ctx, "db", "orders", UpdateRequest{Parameters: map[string]string{"max_connections": ""}})
	if err != nil || len(d.Parameters) != 0 {
		t.Fatalf("parameter not reset: %v %+v", err, d)
	}

	obj, _ := dyn.Resource(kube.CNPGCluster).Namespace("db").Get(ctx, "orders", metav1.GetOptions{})
	obj.SetLabels(nil)
	if _, err := dyn.Resource(kube.CNPGCluster).Namespace("db").Update(ctx, obj, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Update(ctx, "db", "orders", UpdateRequest{Instances: &n}); apperr.As(err).Kind != apperr.Forbidden {
		t.Fatalf("foreign database must be read-only, got %v", err)
	}
}
