// Package events turns Kubernetes events in the managed namespaces into a
// troubleshooting feed: each event is tied to a database and, for known
// failure reasons, carries a probable cause and a next step.
package events

import (
	"context"
	"sort"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/shjeon0708/kubedb-manager/backend/internal/apperr"
	"github.com/shjeon0708/kubedb-manager/backend/internal/kube"
	"github.com/shjeon0708/kubedb-manager/backend/internal/status"
)

// Event is one entry of the troubleshooting feed.
type Event struct {
	ID        string        `json:"id"`
	Time      time.Time     `json:"time"`
	Type      string        `json:"type"` // Normal or Warning
	Severity  status.Status `json:"severity"`
	Category  string        `json:"category"`
	Reason    string        `json:"reason"`
	Message   string        `json:"message"`
	Count     int32         `json:"count"`
	Namespace string        `json:"namespace"`
	Object    string        `json:"object"` // Kind/name
	Database  string        `json:"database,omitempty"`
	Cause     string        `json:"cause,omitempty"`
	Action    string        `json:"action,omitempty"`
}

// Filter narrows the feed.
type Filter struct {
	Namespace string
	Database  string
	Type      string // "", Normal or Warning
	Limit     int
}

// Service reads events.
type Service struct {
	kube       *kube.Clients
	namespaces []string
	allowed    func(string) bool
}

// NewService builds the events service.
func NewService(c *kube.Clients, namespaces []string, allowed func(string) bool) *Service {
	return &Service{kube: c, namespaces: namespaces, allowed: allowed}
}

// List returns events newest first.
func (s *Service) List(ctx context.Context, f Filter) ([]Event, error) {
	targets := s.namespaces
	if f.Namespace != "" {
		if !s.allowed(f.Namespace) {
			return nil, apperr.New(apperr.Forbidden, "Namespace %q is not managed by KubeDB Manager", f.Namespace)
		}
		targets = []string{f.Namespace}
	}
	out := []Event{}
	for _, ns := range targets {
		dbs := s.databaseNames(ctx, ns)
		list, err := s.kube.Core.CoreV1().Events(ns).List(ctx, metav1.ListOptions{})
		if err != nil {
			return nil, apperr.Wrap(apperr.Upstream, err, "Cannot list events in %s", ns)
		}
		for _, e := range list.Items {
			ev := convert(e, dbs)
			if f.Database != "" && ev.Database != f.Database {
				continue
			}
			if f.Type != "" && !strings.EqualFold(ev.Type, f.Type) {
				continue
			}
			out = append(out, ev)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Time.After(out[j].Time) })
	if f.Limit > 0 && len(out) > f.Limit {
		out = out[:f.Limit]
	}
	return out, nil
}

func (s *Service) databaseNames(ctx context.Context, ns string) []string {
	names := []string{}
	for _, gvr := range []schema.GroupVersionResource{kube.CNPGCluster, kube.PerconaMySQL} {
		list, err := s.kube.Dynamic.Resource(gvr).Namespace(ns).List(ctx, metav1.ListOptions{})
		if err != nil {
			continue // that operator is not installed
		}
		for _, it := range list.Items {
			names = append(names, it.GetName())
		}
	}
	// Longest first so "prod-replica" wins over "prod" when matching prefixes.
	sort.Slice(names, func(i, j int) bool { return len(names[i]) > len(names[j]) })
	return names
}

func convert(e corev1.Event, dbs []string) Event {
	t := e.LastTimestamp.Time
	if t.IsZero() {
		t = e.EventTime.Time
	}
	if t.IsZero() {
		t = e.CreationTimestamp.Time
	}
	ev := Event{
		ID: string(e.UID), Time: t, Type: e.Type, Reason: e.Reason, Message: e.Message,
		Count: e.Count, Namespace: e.Namespace,
		Object: e.InvolvedObject.Kind + "/" + e.InvolvedObject.Name,
	}
	ev.Database = databaseOf(e.InvolvedObject, dbs)
	ev.Category, ev.Severity, ev.Cause, ev.Action = classify(e)
	return ev
}

// databaseOf maps an event's object to the database it belongs to. CloudNativePG names
// pods, PVCs, services and jobs "<cluster>-<suffix>"; the MySQL operator also puts "datadir-" before PVC names.
func databaseOf(ref corev1.ObjectReference, dbs []string) string {
	if ref.Kind == "Cluster" || ref.Kind == "PerconaServerMySQL" {
		return ref.Name
	}
	name := ref.Name
	if ref.Kind == "PersistentVolumeClaim" {
		name = strings.TrimPrefix(name, "datadir-")
	}
	for _, db := range dbs {
		if name == db || strings.HasPrefix(name, db+"-") {
			return db
		}
	}
	return ""
}

type rule struct {
	match    func(e corev1.Event) bool
	category string
	severity status.Status
	cause    string
	action   string
}

func reason(rs ...string) func(corev1.Event) bool {
	return func(e corev1.Event) bool {
		for _, r := range rs {
			if strings.EqualFold(e.Reason, r) {
				return true
			}
		}
		return false
	}
}

func contains(sub string) func(corev1.Event) bool {
	return func(e corev1.Event) bool {
		return strings.Contains(strings.ToLower(e.Message), sub) || strings.Contains(strings.ToLower(e.Reason), sub)
	}
}

var rules = []rule{
	{contains("oomkill"), "Resources", status.Failed,
		"The database container used more memory than its limit.",
		"Raise the memory limit, or lower shared_buffers / work_mem (PostgreSQL) or innodb_buffer_pool_size (MySQL)."},
	{contains("failover"), "Failover", status.Degraded,
		"The primary stopped responding and a replica is being promoted.",
		"Check why the old primary failed (node, OOM, eviction) and confirm the new primary is serving writes."},
	{contains("switchover"), "Failover", status.Progressing,
		"The primary role is being moved to another instance.",
		"Usually planned (upgrade or rolling restart). No action needed unless it does not finish."},
	{reason("FailedScheduling"), "Scheduling", status.Warning,
		"No node satisfies the pod's CPU, memory, affinity or volume requirements.",
		"Compare the requested resources with node capacity on the Clusters page, or lower the requests."},
	{reason("ProvisioningFailed", "FailedBinding"), "Storage", status.Failed,
		"The StorageClass could not create a volume for the claim.",
		"Check the StorageClass provisioner and its quota or capacity."},
	{reason("FailedMount", "FailedAttachVolume"), "Storage", status.Failed,
		"The volume could not be attached or mounted on the node.",
		"Check the CSI driver pods and whether the volume is still attached to another node."},
	{reason("BackOff", "CrashLoopBackOff"), "Pod", status.Warning,
		"A container keeps exiting shortly after starting.",
		"Read the previous container logs: kubectl logs <pod> --previous."},
	{reason("Unhealthy"), "Pod", status.Warning,
		"Readiness or liveness probes are failing.",
		"The instance may be overloaded, recovering or unable to reach the primary."},
	{reason("Evicted"), "Pod", status.Warning,
		"The node evicted the pod under resource pressure.",
		"Check node memory and disk pressure on the Clusters page."},
	{func(e corev1.Event) bool { return e.Type == corev1.EventTypeWarning && contains("backup")(e) }, "Backup", status.Failed,
		"A backup did not complete.",
		"Open the Backups page for the failed backup and its error."},
	{contains("backup"), "Backup", status.Healthy, "", ""},
}

func classify(e corev1.Event) (category string, sev status.Status, cause, action string) {
	for _, r := range rules {
		if r.match(e) {
			return r.category, r.severity, r.cause, r.action
		}
	}
	if e.Type == corev1.EventTypeWarning {
		return "Other", status.Warning, "", ""
	}
	return "Lifecycle", status.Healthy, "", ""
}
