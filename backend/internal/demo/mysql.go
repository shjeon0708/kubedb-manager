package demo

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/shjeon0708/kubedb-manager/backend/internal/kube"
)

func setMySQLStatus(obj *unstructured.Unstructured, state string, ready int, since time.Time) {
	_ = unstructured.SetNestedField(obj.Object, map[string]any{
		"state": state,
		"mysql": map[string]any{"ready": int64(ready), "state": state},
		"conditions": []any{map[string]any{
			"type": "Ready", "status": boolStr(state == mysqlReady), "reason": "Ready", "lastTransitionTime": since.UTC().Format(time.RFC3339),
		}},
	}, "status")
}

func createMySQLInstance(ctx context.Context, c *kube.Clients, ns, name string, i int, size string, created time.Time) {
	labels := map[string]string{kube.LabelInstance: name, "app.kubernetes.io/component": "database"}
	podLabels := map[string]string{kube.LabelInstance: name, "app.kubernetes.io/component": "database"}
	if i == 0 {
		podLabels[kube.LabelMySQLPrimary] = "true"
	}
	pod := fmt.Sprintf("%s-mysql-%d", name, i)
	at := metav1.NewTime(created)
	_, _ = c.Core.CoreV1().Pods(ns).Create(ctx, &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: pod, Namespace: ns, Labels: podLabels, CreationTimestamp: at},
		Spec:       corev1.PodSpec{NodeName: fmt.Sprintf("worker-%d", i%3+1)},
		Status: corev1.PodStatus{
			Phase: corev1.PodRunning, PodIP: fmt.Sprintf("10.42.%d.%d", i+1, 30+len(name)),
			Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}},
			ContainerStatuses: []corev1.ContainerStatus{
				{Name: "mysql", Ready: true, State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}},
			},
		},
	}, metav1.CreateOptions{})
	_, _ = c.Core.CoreV1().PersistentVolumeClaims(ns).Create(ctx, &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "datadir-" + pod, Namespace: ns, Labels: labels, CreationTimestamp: at},
		Spec: corev1.PersistentVolumeClaimSpec{Resources: corev1.VolumeResourceRequirements{
			Requests: corev1.ResourceList{corev1.ResourceStorage: resource.MustParse(size)},
		}},
		Status: corev1.PersistentVolumeClaimStatus{Phase: corev1.ClaimBound},
	}, metav1.CreateOptions{})
}

// reconcileMySQL adds or removes one instance per tick until each MySQL database has the requested size.
func reconcileMySQL(ctx context.Context, c *kube.Clients, ns string, log *slog.Logger) {
	dbs := c.Dynamic.Resource(kube.PerconaMySQL).Namespace(ns)
	list, err := dbs.List(ctx, metav1.ListOptions{})
	if err != nil {
		return
	}
	live := map[string]bool{}
	for i := range list.Items {
		obj := &list.Items[i]
		name := obj.GetName()
		live[name] = true
		want, _, _ := unstructured.NestedInt64(obj.Object, "spec", "mysql", "size")
		size, _, _ := unstructured.NestedString(obj.Object, "spec", "mysql", "volumeSpec", "persistentVolumeClaim", "resources", "requests", "storage")
		pods, err := c.Core.CoreV1().Pods(ns).List(ctx, metav1.ListOptions{LabelSelector: kube.LabelInstance + "=" + name})
		if err != nil {
			continue
		}
		n := len(pods.Items)
		state, _, _ := unstructured.NestedString(obj.Object, "status", "state")
		if n == int(want) && state == mysqlReady {
			continue
		}
		switch {
		case state == "": // show the empty cluster for one tick
			if obj.GetCreationTimestamp().Time.IsZero() {
				obj.SetCreationTimestamp(metav1.NewTime(time.Now()))
			}
			recordEvent(ctx, c, ns, "PerconaServerMySQL", name, corev1.EventTypeNormal, "CreatingCluster", "Creating cluster "+name, time.Now(), 1)
		case n < int(want):
			createMySQLInstance(ctx, c, ns, name, n, size, time.Now())
			n++
		case n > int(want):
			n--
			pod := fmt.Sprintf("%s-mysql-%d", name, n)
			_ = c.Core.CoreV1().Pods(ns).Delete(ctx, pod, metav1.DeleteOptions{})
		}
		next := "initializing"
		if n == int(want) {
			next = mysqlReady
		}
		setMySQLStatus(obj, next, n, time.Now())
		if _, err := dbs.UpdateStatus(ctx, obj, metav1.UpdateOptions{}); err != nil {
			log.Debug("demo: update status", "database", name, "err", err)
		}
	}

	sel := metav1.ListOptions{LabelSelector: kube.LabelInstance}
	if pods, err := c.Core.CoreV1().Pods(ns).List(ctx, sel); err == nil {
		for _, p := range pods.Items {
			if !live[p.Labels[kube.LabelInstance]] {
				_ = c.Core.CoreV1().Pods(ns).Delete(ctx, p.Name, metav1.DeleteOptions{})
			}
		}
	}
	if pvcs, err := c.Core.CoreV1().PersistentVolumeClaims(ns).List(ctx, sel); err == nil {
		for _, p := range pvcs.Items {
			if !live[p.Labels[kube.LabelInstance]] {
				_ = c.Core.CoreV1().PersistentVolumeClaims(ns).Delete(ctx, p.Name, metav1.DeleteOptions{})
			}
		}
	}
}
