// Package cluster reports on the Kubernetes cluster the manager is connected to:
// nodes, storage, the managed namespaces and which database operators are installed.
package cluster

import (
	"context"
	"slices"
	"sort"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/shjeon0708/kubedb-manager/backend/internal/apperr"
	"github.com/shjeon0708/kubedb-manager/backend/internal/kube"
	"github.com/shjeon0708/kubedb-manager/backend/internal/status"
)

// LocalID identifies the cluster the manager runs in. The API is shaped for several
// clusters so that multi-cluster support can be added without breaking clients.
const LocalID = "local"

// Summary is one row of the cluster list.
type Summary struct {
	ID                string        `json:"id"`
	Name              string        `json:"name"`
	Status            status.Status `json:"status"`
	KubernetesVersion string        `json:"kubernetesVersion"`
	NodeCount         int           `json:"nodeCount"`
	ReadyNodes        int           `json:"readyNodes"`
	// Operator is CloudNativePG; Operators lists every supported operator.
	Operator  Operator   `json:"operator"`
	Operators []Operator `json:"operators"`
}

// Detail adds the nodes, storage classes and namespaces.
type Detail struct {
	Summary
	Nodes          []Node         `json:"nodes"`
	StorageClasses []StorageClass `json:"storageClasses"`
	Namespaces     []Namespace    `json:"namespaces"`
}

// Operator is the install state of a database operator.
type Operator struct {
	Engine    string        `json:"engine"`
	Name      string        `json:"name"`
	Installed bool          `json:"installed"`
	Version   string        `json:"version,omitempty"`
	Namespace string        `json:"namespace,omitempty"`
	Ready     bool          `json:"ready"`
	Status    status.Status `json:"status"`
	Message   string        `json:"message,omitempty"`
}

// Node is a Kubernetes node with its capacity.
type Node struct {
	Name              string        `json:"name"`
	Status            status.Status `json:"status"`
	Roles             []string      `json:"roles"`
	KubeletVersion    string        `json:"kubeletVersion"`
	CPUCapacity       string        `json:"cpuCapacity"`
	MemoryCapacity    string        `json:"memoryCapacity"`
	CPUAllocatable    string        `json:"cpuAllocatable"`
	MemoryAllocatable string        `json:"memoryAllocatable"`
	Pods              int           `json:"pods"`
	Conditions        []string      `json:"conditions"` // pressure conditions that are true
	CreatedAt         time.Time     `json:"createdAt"`
}

// StorageClass is a StorageClass the wizard can offer.
type StorageClass struct {
	Name                 string `json:"name"`
	Provisioner          string `json:"provisioner"`
	Default              bool   `json:"default"`
	AllowVolumeExpansion bool   `json:"allowVolumeExpansion"`
	ReclaimPolicy        string `json:"reclaimPolicy"`
	VolumeBindingMode    string `json:"volumeBindingMode"`
}

// Namespace is a managed namespace with its workload counts.
type Namespace struct {
	Name      string `json:"name"`
	Exists    bool   `json:"exists"`
	Pods      int    `json:"pods"`
	PodsReady int    `json:"podsReady"`
	PVCs      int    `json:"pvcs"`
	PVCsBound int    `json:"pvcsBound"`
}

// Service reads cluster state.
type Service struct {
	kube       *kube.Clients
	namespaces []string
	operators  OperatorNamespaces
}

// OperatorNamespaces says where the operators run. An empty value means their Deployment is not read.
type OperatorNamespaces struct{ PostgreSQL, MySQL string }

// NewService builds the cluster service.
func NewService(c *kube.Clients, namespaces []string, operators OperatorNamespaces) *Service {
	return &Service{kube: c, namespaces: namespaces, operators: operators}
}

// List returns the connected clusters (one, for now).
func (s *Service) List(ctx context.Context) ([]Summary, error) {
	d, err := s.Get(ctx, LocalID)
	if err != nil {
		return nil, err
	}
	return []Summary{d.Summary}, nil
}

// Get returns a cluster with its nodes, storage classes and namespaces.
func (s *Service) Get(ctx context.Context, id string) (*Detail, error) {
	if id != LocalID {
		return nil, apperr.New(apperr.NotFound, "Cluster %q not found", id)
	}
	d := &Detail{
		Summary: Summary{ID: LocalID, Name: "in-cluster"},
		// Empty lists, not null, in the JSON response.
		Nodes: []Node{}, StorageClasses: []StorageClass{}, Namespaces: []Namespace{},
	}

	if v, err := s.kube.Core.Discovery().ServerVersion(); err == nil {
		d.KubernetesVersion = v.GitVersion
	} else {
		return nil, apperr.Wrap(apperr.Upstream, err, "Cannot reach the Kubernetes API server")
	}

	nodes, err := s.kube.Core.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, apperr.Wrap(apperr.Upstream, err, "Cannot list nodes")
	}
	podsPerNode := s.podsPerNode(ctx)
	for _, n := range nodes.Items {
		node := toNode(n)
		node.Pods = podsPerNode[n.Name]
		d.Nodes = append(d.Nodes, node)
		if node.Status == status.Healthy || node.Status == status.Warning {
			d.ReadyNodes++
		}
	}
	d.NodeCount = len(d.Nodes)

	if scs, err := s.kube.Core.StorageV1().StorageClasses().List(ctx, metav1.ListOptions{}); err == nil {
		for _, sc := range scs.Items {
			out := StorageClass{
				Name: sc.Name, Provisioner: sc.Provisioner,
				Default: sc.Annotations["storageclass.kubernetes.io/is-default-class"] == "true",
			}
			if sc.AllowVolumeExpansion != nil {
				out.AllowVolumeExpansion = *sc.AllowVolumeExpansion
			}
			if sc.ReclaimPolicy != nil {
				out.ReclaimPolicy = string(*sc.ReclaimPolicy)
			}
			if sc.VolumeBindingMode != nil {
				out.VolumeBindingMode = string(*sc.VolumeBindingMode)
			}
			d.StorageClasses = append(d.StorageClasses, out)
		}
	}
	sort.Slice(d.StorageClasses, func(i, j int) bool { return d.StorageClasses[i].Name < d.StorageClasses[j].Name })

	for _, ns := range s.namespaces {
		d.Namespaces = append(d.Namespaces, s.namespace(ctx, ns))
	}
	d.Operator = s.operator(ctx, Operator{Engine: "postgresql", Name: "CloudNativePG", Namespace: s.operators.PostgreSQL}, kube.CNPGCluster, "cnpg", "cloudnative-pg")
	my := s.operator(ctx, Operator{Engine: "mysql", Name: "Percona Operator for MySQL", Namespace: s.operators.MySQL}, kube.PerconaMySQL, "ps-operator", "percona-server-mysql-operator")
	if !my.Installed {
		// MySQL is optional, so a missing operator is not a fault of the cluster.
		my.Status, my.Message = status.Unknown, "Not installed. Install this operator to create MySQL databases."
	}
	d.Operators = []Operator{d.Operator, my}

	nodeState := status.Healthy
	if d.ReadyNodes < d.NodeCount {
		nodeState = status.Degraded
	}
	d.Status = status.Worst(nodeState, d.Operator.Status)
	if my.Status == status.Failed {
		d.Status = status.Worst(d.Status, my.Status)
	}
	return d, nil
}

// StorageClasses lists the storage classes for the create wizard.
func (s *Service) StorageClasses(ctx context.Context) ([]StorageClass, error) {
	d, err := s.Get(ctx, LocalID)
	if err != nil {
		return nil, err
	}
	return d.StorageClasses, nil
}

func (s *Service) podsPerNode(ctx context.Context) map[string]int {
	out := map[string]int{}
	for _, ns := range s.namespaces {
		pods, err := s.kube.Core.CoreV1().Pods(ns).List(ctx, metav1.ListOptions{})
		if err != nil {
			continue
		}
		for _, p := range pods.Items {
			out[p.Spec.NodeName]++
		}
	}
	return out
}

func (s *Service) namespace(ctx context.Context, name string) Namespace {
	out := Namespace{Name: name}
	if _, err := s.kube.Core.CoreV1().Namespaces().Get(ctx, name, metav1.GetOptions{}); err != nil {
		return out
	}
	out.Exists = true
	if pods, err := s.kube.Core.CoreV1().Pods(name).List(ctx, metav1.ListOptions{}); err == nil {
		out.Pods = len(pods.Items)
		for _, p := range pods.Items {
			for _, c := range p.Status.Conditions {
				if c.Type == corev1.PodReady && c.Status == corev1.ConditionTrue {
					out.PodsReady++
				}
			}
		}
	}
	if pvcs, err := s.kube.Core.CoreV1().PersistentVolumeClaims(name).List(ctx, metav1.ListOptions{}); err == nil {
		out.PVCs = len(pvcs.Items)
		for _, p := range pvcs.Items {
			if p.Status.Phase == corev1.ClaimBound {
				out.PVCsBound++
			}
		}
	}
	return out
}

// operator completes op with what the cluster reports. names are substrings of the operator's Deployment name.
func (s *Service) operator(ctx context.Context, op Operator, gvr schema.GroupVersionResource, names ...string) Operator {
	if _, err := s.kube.Core.Discovery().ServerResourcesForGroupVersion(gvr.GroupVersion().String()); err != nil {
		op.Status = status.Failed
		op.Message = op.Name + " CRDs are not installed. Install the operator before creating databases."
		return op
	}
	op.Installed = true
	if op.Namespace == "" {
		op.Status = status.Unknown
		op.Message = "CRDs found; set the operator's namespace in the Helm values to see its health"
		return op
	}
	deps, err := s.kube.Core.AppsV1().Deployments(op.Namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		op.Status = status.Unknown
		if apierrors.IsForbidden(err) {
			op.Message = "CRDs found; not allowed to read the operator Deployment in " + op.Namespace
		} else {
			op.Message = "CRDs found; operator Deployment state unknown"
		}
		return op
	}
	var dep *appsv1.Deployment
	for i := range deps.Items {
		if slices.ContainsFunc(names, func(n string) bool { return strings.Contains(deps.Items[i].Name, n) }) {
			dep = &deps.Items[i]
			break
		}
	}
	if dep == nil {
		op.Status = status.Warning
		op.Message = "CRDs found but no operator Deployment in " + op.Namespace
		return op
	}
	for _, c := range dep.Spec.Template.Spec.Containers {
		if i := strings.LastIndex(c.Image, ":"); i >= 0 {
			op.Version = c.Image[i+1:]
		}
	}
	op.Ready = dep.Status.ReadyReplicas > 0
	if op.Ready {
		op.Status = status.Healthy
	} else {
		op.Status = status.Failed
		op.Message = "Operator Deployment has no ready replicas"
	}
	return op
}

func toNode(n corev1.Node) Node {
	out := Node{
		Name:              n.Name,
		KubeletVersion:    n.Status.NodeInfo.KubeletVersion,
		CPUCapacity:       n.Status.Capacity.Cpu().String(),
		MemoryCapacity:    n.Status.Capacity.Memory().String(),
		CPUAllocatable:    n.Status.Allocatable.Cpu().String(),
		MemoryAllocatable: n.Status.Allocatable.Memory().String(),
		CreatedAt:         n.CreationTimestamp.Time,
		Status:            status.Unknown,
		Conditions:        []string{},
	}
	for label := range n.Labels {
		if r, ok := strings.CutPrefix(label, "node-role.kubernetes.io/"); ok {
			out.Roles = append(out.Roles, r)
		}
	}
	sort.Strings(out.Roles)
	if len(out.Roles) == 0 {
		out.Roles = []string{"worker"}
	}
	for _, c := range n.Status.Conditions {
		switch {
		case c.Type == corev1.NodeReady && c.Status == corev1.ConditionTrue:
			out.Status = status.Healthy
		case c.Type == corev1.NodeReady:
			out.Status = status.Failed
		case c.Status == corev1.ConditionTrue:
			out.Conditions = append(out.Conditions, string(c.Type))
		}
	}
	if out.Status == status.Healthy && len(out.Conditions) > 0 {
		out.Status = status.Warning
	}
	if n.Spec.Unschedulable && out.Status == status.Healthy {
		out.Status = status.Warning
		out.Conditions = append(out.Conditions, "Unschedulable")
	}
	return out
}
