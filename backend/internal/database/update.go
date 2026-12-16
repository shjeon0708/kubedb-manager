package database

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	storagev1 "k8s.io/api/storage/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/shjeon0708/kubedb-manager/backend/internal/apperr"
	"github.com/shjeon0708/kubedb-manager/backend/internal/kube"
)

// UpdateRequest is the body of PATCH /api/v1/databases/{namespace}/{name}.
// Absent fields keep their current value.
type UpdateRequest struct {
	Instances   *int       `json:"instances,omitempty"`
	Resources   *Resources `json:"resources,omitempty"`
	StorageSize *string    `json:"storageSize,omitempty"`
	// Parameters sets PostgreSQL settings; an empty value returns one to its default.
	Parameters map[string]string `json:"parameters,omitempty"`
}

// EditableParameters are the PostgreSQL settings offered in the UI, with the values each accepts.
// The operator owns replication, TLS and archiving settings, so anything else is refused.
var EditableParameters = map[string]*regexp.Regexp{
	"max_connections":            regexp.MustCompile(`^[1-9][0-9]{1,4}$`),
	"shared_buffers":             memoryRe,
	"effective_cache_size":       memoryRe,
	"work_mem":                   memoryRe,
	"maintenance_work_mem":       memoryRe,
	"log_min_duration_statement": regexp.MustCompile(`^(-1|[0-9]{1,8}(ms|s|min)?)$`),
}

var memoryRe = regexp.MustCompile(`^[1-9][0-9]{0,6}(kB|MB|GB)$`)

// Update changes instances, resources, storage or parameters of a database created by KubeDB Manager.
// The operator applies the change with a rolling update.
func (s *Service) Update(ctx context.Context, ns, name string, req UpdateRequest) (*Database, error) {
	obj, err := s.cluster(ctx, ns, name)
	if err != nil {
		return nil, err
	}
	if obj.GetLabels()[kube.LabelManagedBy] != kube.ManagerName {
		return nil, apperr.New(apperr.Forbidden, "%s was not created by KubeDB Manager and is read-only here", name)
	}

	f := map[string]string{}
	set := func(v any, path ...string) {
		if err := unstructured.SetNestedField(obj.Object, v, path...); err != nil {
			f[path[len(path)-1]] = "Cannot change this field"
		}
	}

	if req.Instances != nil {
		if *req.Instances < 1 || *req.Instances > 9 {
			f["instances"] = "Instances must be between 1 and 9"
		} else {
			set(int64(*req.Instances), "spec", "instances")
		}
	}
	if r := req.Resources; r != nil {
		checkPair(f, "resources.cpu", r.CPURequest, r.CPULimit)
		checkPair(f, "resources.memory", r.MemoryRequest, r.MemoryLimit)
		set(map[string]any{
			"requests": map[string]any{"cpu": r.CPURequest, "memory": r.MemoryRequest},
			"limits":   map[string]any{"cpu": r.CPULimit, "memory": r.MemoryLimit},
		}, "spec", "resources")
	}
	if req.StorageSize != nil {
		msg, err := s.checkExpansion(ctx, obj, *req.StorageSize)
		if err != nil {
			return nil, err
		}
		if msg != "" {
			f["storageSize"] = msg
		} else {
			set(*req.StorageSize, "spec", "storage", "size")
		}
	}
	for k, v := range req.Parameters {
		re, ok := EditableParameters[k]
		switch {
		case !ok:
			f["parameters."+k] = "This parameter cannot be changed here"
		case v == "":
			unstructured.RemoveNestedField(obj.Object, "spec", "postgresql", "parameters", k)
		case !re.MatchString(v):
			f["parameters."+k] = "Invalid value"
		default:
			set(v, "spec", "postgresql", "parameters", k)
		}
	}
	if err := apperr.Validation(f); err != nil {
		return nil, err
	}

	// The object carries its resourceVersion, so a concurrent change is refused rather than overwritten.
	out, err := s.kube.Dynamic.Resource(kube.CNPGCluster).Namespace(ns).Update(ctx, obj, metav1.UpdateOptions{})
	if apierrors.IsConflict(err) {
		return nil, apperr.New(apperr.Conflict, "%s changed in the meantime. Reload and try again.", name)
	}
	if apierrors.IsInvalid(err) || apierrors.IsForbidden(err) {
		return nil, apperr.Wrap(apperr.BadRequest, err, "Kubernetes refused the change: %s", reason(err))
	}
	if err != nil {
		return nil, kubeErr(err, "update database")
	}
	d := Summarize(out, s.now())
	return &d, nil
}

// checkExpansion returns a field message when the volumes cannot take the new size.
// Kubernetes volumes never shrink, and only some StorageClasses can grow them.
func (s *Service) checkExpansion(ctx context.Context, obj *unstructured.Unstructured, size string) (string, error) {
	next, err := resource.ParseQuantity(size)
	if err != nil {
		return "Use a size such as 10Gi", nil
	}
	cur, err := resource.ParseQuantity(str(obj.Object, "spec", "storage", "size"))
	if err != nil {
		return "The current size is unknown", nil
	}
	switch next.Cmp(cur) {
	case -1:
		return fmt.Sprintf("Volumes cannot shrink; use %s or more", cur.String()), nil
	case 0:
		return "", nil
	}
	list, err := s.kube.Core.StorageV1().StorageClasses().List(ctx, metav1.ListOptions{})
	if err != nil {
		return "", kubeErr(err, "read storage classes")
	}
	name := str(obj.Object, "spec", "storage", "storageClass")
	for _, sc := range list.Items {
		if sc.Name == name || (name == "" && isDefaultClass(sc)) {
			if sc.AllowVolumeExpansion != nil && *sc.AllowVolumeExpansion {
				return "", nil
			}
			return fmt.Sprintf("StorageClass %s does not support expanding volumes", sc.Name), nil
		}
	}
	return "The StorageClass of this database was not found", nil
}

func isDefaultClass(sc storagev1.StorageClass) bool {
	return sc.Annotations["storageclass.kubernetes.io/is-default-class"] == "true"
}

// reason trims the API server's prefix so the operator's own explanation is what users read.
func reason(err error) string {
	msg := err.Error()
	if i := strings.Index(msg, "spec."); i > 0 {
		msg = msg[i:]
	}
	return msg
}

// parameters returns the editable PostgreSQL settings that are set on a Cluster.
func parameters(obj *unstructured.Unstructured) map[string]string {
	out := map[string]string{}
	for k := range EditableParameters {
		if v := str(obj.Object, "spec", "postgresql", "parameters", k); v != "" {
			out[k] = v
		}
	}
	return out
}
