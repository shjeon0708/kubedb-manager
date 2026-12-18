package database

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	k8stesting "k8s.io/client-go/testing"

	"github.com/shjeon0708/kubedb-manager/backend/internal/apperr"
	"github.com/shjeon0708/kubedb-manager/backend/internal/kube"
	"github.com/shjeon0708/kubedb-manager/backend/internal/status"
)

func mysqlRequest() CreateRequest {
	r := CreateRequest{Engine: EngineMySQL, Name: "shop", Namespace: "db"}
	r.Defaults()
	return r
}

func TestVersionAcceptsStringsAndNumbers(t *testing.T) {
	for in, want := range map[string]Version{`"8.4"`: "8.4", `16`: "16", `"16"`: "16"} {
		var v Version
		if err := json.Unmarshal([]byte(in), &v); err != nil || v != want {
			t.Errorf("%s: got %q, %v", in, v, err)
		}
	}
	var v Version
	if json.Unmarshal([]byte(`{}`), &v) == nil {
		t.Error("an object is not a version")
	}
}

func TestValidateMySQL(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*CreateRequest)
		field  string
	}{
		{"valid", func(*CreateRequest) {}, ""},
		{"single instance", func(r *CreateRequest) { r.Instances = 1 }, ""},
		{"even instances cannot elect a primary", func(r *CreateRequest) { r.Instances = 2 }, "instances"},
		{"too little memory to bootstrap", func(r *CreateRequest) { r.Resources.MemoryRequest = "1Gi" }, "resources.memoryRequest"},
		{"postgres version", func(r *CreateRequest) { r.Version = "16" }, "version"},
		{"operator account", func(r *CreateRequest) { r.Owner = "monitor" }, "owner"},
		{"long user", func(r *CreateRequest) { r.Owner = strings.Repeat("u", 33) }, "owner"},
		{"system schema", func(r *CreateRequest) { r.Database = "mysql" }, "database"},
		{"backups", func(r *CreateRequest) { r.Backup.Enabled = true }, "backup.enabled"},
		{"unknown engine", func(r *CreateRequest) { r.Engine = "oracle" }, "engine"},
		{"name colliding with MySQL pods", func(r *CreateRequest) { r.Engine, r.Version, r.Name = EnginePostgreSQL, "16", "shop-mysql" }, "name"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := mysqlRequest()
			tc.mutate(&r)
			err := r.Validate(allowAll)
			if tc.field == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if apperr.As(err).Fields[tc.field] == "" {
				t.Fatalf("want an error on %s, got %v", tc.field, err)
			}
		})
	}
}

func TestMySQLStatus(t *testing.T) {
	for _, tc := range []struct {
		state       string
		size, ready int
		unreadyFor  time.Duration
		want        status.Status
	}{
		{"", 3, 0, 0, status.Progressing},
		{"ready", 3, 3, time.Hour, status.Healthy},
		{"ready", 5, 3, time.Hour, status.Progressing},
		{"initializing", 3, 1, time.Minute, status.Progressing},
		{"initializing", 3, 1, time.Hour, status.Degraded},
		{"initializing", 3, 2, 9 * time.Minute, status.Progressing},
		{"initializing", 3, 2, time.Hour, status.Warning},
		{"initializing", 1, 0, time.Hour, status.Failed},
		{"error", 3, 1, time.Minute, status.Progressing},
		{"error", 3, 1, 5 * time.Minute, status.Degraded},
		{"paused", 3, 0, 0, status.Warning},
	} {
		if got := mysqlStatus(tc.state, tc.size, tc.ready, tc.unreadyFor); got != tc.want {
			t.Errorf("%q %d/%d after %s: got %s, want %s", tc.state, tc.ready, tc.size, tc.unreadyFor, got, tc.want)
		}
	}
}

func TestMySQLLifecycle(t *testing.T) {
	ctx := context.Background()
	svc, core, dyn := newTestService(t)
	d, err := svc.Create(ctx, mysqlRequest())
	if err != nil {
		t.Fatal(err)
	}
	if d.Engine != EngineMySQL || d.Version != "8.4.11" || d.Instances != 3 || !d.Managed || d.Status != status.Progressing {
		t.Fatalf("created: %+v", d)
	}
	c := d.Connection
	if c.ReadWriteService != "shop-mysql-primary.db.svc" || c.Port != 3306 || c.User != "app" || c.Database != "app" || c.SecretName != "shop-app" {
		t.Fatalf("connection: %+v", c)
	}
	secrets, _ := core.CoreV1().Secrets("db").List(ctx, metav1.ListOptions{})
	if len(secrets.Items) != 1 || secrets.Items[0].Name != "shop-app" {
		t.Fatalf("secrets: %+v", secrets.Items)
	}

	// Names identify a database across engines.
	if _, err := svc.Create(ctx, CreateRequest{Name: "shop", Namespace: "db"}); apperr.As(err).Kind != apperr.Conflict {
		t.Fatalf("want conflict, got %v", err)
	}

	five, two := 5, 2
	if _, err := svc.Update(ctx, "db", "shop", UpdateRequest{Instances: &two}); apperr.As(err).Fields["instances"] == "" {
		t.Fatalf("even size accepted: %v", err)
	}
	if _, err := svc.Update(ctx, "db", "shop", UpdateRequest{Parameters: map[string]string{"work_mem": "8MB"}}); apperr.As(err).Fields["parameters.work_mem"] == "" {
		t.Fatalf("PostgreSQL setting accepted: %v", err)
	}
	// A line break must not smuggle another setting into my.cnf.
	if _, err := svc.Update(ctx, "db", "shop", UpdateRequest{Parameters: map[string]string{"max_connections": "200\nskip-grant-tables"}}); apperr.As(err).Fields["parameters.max_connections"] == "" {
		t.Fatalf("injected setting accepted: %v", err)
	}
	if d, err = svc.Update(ctx, "db", "shop", UpdateRequest{Instances: &five, Parameters: map[string]string{"max_connections": "200", "innodb_buffer_pool_size": "700M"}}); err != nil {
		t.Fatal(err)
	}
	if d.Instances != 5 || d.Parameters["max_connections"] != "200" || d.Parameters["innodb_buffer_pool_size"] != "700M" {
		t.Fatalf("updated: %+v", d)
	}
	if d, err = svc.Update(ctx, "db", "shop", UpdateRequest{Parameters: map[string]string{"max_connections": ""}}); err != nil || len(d.Parameters) != 1 {
		t.Fatalf("reset: %v %+v", err, d)
	}
	// Defaults follow the memory limit, and the user's setting stays last so that it wins.
	mem := Resources{CPURequest: "1", CPULimit: "1", MemoryRequest: "4Gi", MemoryLimit: "4Gi"}
	if _, err = svc.Update(ctx, "db", "shop", UpdateRequest{Resources: &mem}); err != nil {
		t.Fatal(err)
	}
	obj, _ := dyn.Resource(kube.PerconaMySQL).Namespace("db").Get(ctx, "shop", metav1.GetOptions{})
	want := "[mysqld]\n" + strings.Join(mysqlMemoryLines(4<<30), "\n") + "\ninnodb_buffer_pool_size=700M\n"
	if cnf := str(obj.Object, "spec", "mysql", "configuration"); cnf != want {
		t.Fatalf("configuration = %q", cnf)
	}
	// A pool that leaves no room for the rest of MySQL would be OOMKilled.
	for _, req := range []UpdateRequest{
		{Parameters: map[string]string{"innodb_buffer_pool_size": "3G"}},
		{Parameters: map[string]string{"innodb_buffer_pool_size": "1G"}, Resources: &Resources{CPURequest: "1", CPULimit: "1", MemoryRequest: "2Gi", MemoryLimit: "2Gi"}},
	} {
		if _, err := svc.Update(ctx, "db", "shop", req); apperr.As(err).Fields["parameters.innodb_buffer_pool_size"] == "" {
			t.Fatalf("oversized buffer pool accepted: %v", err)
		}
	}

	if err := svc.Delete(ctx, "db", "shop", "shop"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Get(ctx, "db", "shop"); apperr.As(err).Kind != apperr.NotFound {
		t.Fatalf("want not found, got %v", err)
	}
}

func TestMySQLMemoryLines(t *testing.T) {
	for gib, want := range map[int64]string{2: "512M 1", 3: "1280M 1", 4: "2048M 2", 8: "5120M 5", 64: "48128M 8"} {
		l := mysqlMemoryLines(gib << 30)
		got := strings.TrimPrefix(l[1], "loose_innodb_buffer_pool_size=") + " " + strings.TrimPrefix(l[2], "loose_innodb_buffer_pool_instances=")
		if got != want {
			t.Errorf("%dGi: got %s, want %s", gib, got, want)
		}
	}
}

func TestDeletingDatabaseIsProgressing(t *testing.T) {
	r := mysqlRequest()
	obj := Build(&r)
	now := metav1.Now()
	obj.SetDeletionTimestamp(&now)
	if d := Summarize(obj, now.Time); d.Status != status.Progressing || d.Phase != "Deleting" {
		t.Fatalf("got %s %q", d.Status, d.Phase)
	}
}

func TestMySQLInstances(t *testing.T) {
	ctx := context.Background()
	r := mysqlRequest()
	r.Instances = 1
	svc, core, _ := newTestService(t, Build(&r))
	labels := map[string]string{kube.LabelInstance: "shop", "app.kubernetes.io/component": "database"}
	primary := map[string]string{kube.LabelMySQLPrimary: "true"}
	for k, v := range labels {
		primary[k] = v
	}
	pods := []*corev1.Pod{
		{ObjectMeta: metav1.ObjectMeta{Name: "shop-mysql-0", Namespace: "db", Labels: primary}, Status: corev1.PodStatus{
			Phase: corev1.PodRunning, Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}},
			ContainerStatuses: []corev1.ContainerStatus{{Name: "exporter", RestartCount: 9}, {Name: "mysql", RestartCount: 1}},
		}},
		{ObjectMeta: metav1.ObjectMeta{Name: "shop-web", Namespace: "db", Labels: map[string]string{kube.LabelInstance: "shop"}}},
	}
	for _, p := range pods {
		if _, err := core.CoreV1().Pods("db").Create(ctx, p, metav1.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	// The second volume is left over from scaling in.
	for _, n := range []string{"datadir-shop-mysql-0", "datadir-shop-mysql-1"} {
		if _, err := core.CoreV1().PersistentVolumeClaims("db").Create(ctx, &corev1.PersistentVolumeClaim{
			ObjectMeta: metav1.ObjectMeta{Name: n, Namespace: "db", Labels: labels}, Status: corev1.PersistentVolumeClaimStatus{Phase: corev1.ClaimBound},
		}, metav1.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	d, err := svc.Get(ctx, "db", "shop")
	if err != nil {
		t.Fatal(err)
	}
	if len(d.InstancesDetail) != 1 || d.CurrentPrimary != "shop-mysql-0" {
		t.Fatalf("instances: %+v primary %q", d.InstancesDetail, d.CurrentPrimary)
	}
	if in := d.InstancesDetail[0]; in.PVC != "datadir-shop-mysql-0" || in.Restarts != 1 || in.Status != status.Healthy {
		t.Fatalf("instance: %+v", in)
	}
}

// Installs that only have CloudNativePG must keep working.
func TestMissingMySQLOperator(t *testing.T) {
	ctx := context.Background()
	r := validRequest()
	svc, _, dyn := newTestService(t, BuildCluster(&r))
	dyn.PrependReactor("*", "perconaservermysqls", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, &apierrors.StatusError{ErrStatus: metav1.Status{Reason: metav1.StatusReasonNotFound, Code: 404, Message: "the server could not find the requested resource"}}
	})
	if dbs, err := svc.List(ctx, ""); err != nil || len(dbs) != 1 {
		t.Fatalf("list: %v %v", dbs, err)
	}
	if _, err := svc.Get(ctx, "db", "orders"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Get(ctx, "db", "nope"); apperr.As(err).Kind != apperr.NotFound {
		t.Fatalf("want not found, got %v", err)
	}
	if _, err := svc.Create(ctx, mysqlRequest()); apperr.As(err).Kind != apperr.Unavailable {
		t.Fatalf("want unavailable, got %v", err)
	}
	if _, err := svc.Create(ctx, CreateRequest{Name: "billing", Namespace: "db"}); err != nil {
		t.Fatalf("PostgreSQL create: %v", err)
	}
	dyn.PrependReactor("list", "clusters", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, &apierrors.StatusError{ErrStatus: metav1.Status{Reason: metav1.StatusReasonNotFound, Code: 404}}
	})
	if _, err := svc.List(ctx, ""); apperr.As(err).Kind != apperr.Unavailable {
		t.Fatalf("want unavailable without any operator, got %v", err)
	}
}

func TestExternalMySQLIsSummarized(t *testing.T) {
	obj := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "ps.percona.com/v1", "kind": "PerconaServerMySQL",
		"metadata": map[string]any{"name": "legacy", "namespace": "db"},
		"spec":     map[string]any{"secretsName": "legacy-secrets", "mysql": map[string]any{"size": int64(3)}},
	}}
	d := Summarize(obj, time.Now())
	if d.Managed || d.Connection.User != "root" || d.Connection.SecretName != "legacy-secrets" {
		t.Fatalf("%+v", d)
	}
}
