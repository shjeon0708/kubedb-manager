package database

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sort"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/yaml"

	"github.com/shjeon0708/kubedb-manager/backend/internal/apperr"
	"github.com/shjeon0708/kubedb-manager/backend/internal/kube"
	"github.com/shjeon0708/kubedb-manager/backend/internal/status"
)

// SecretGenerator returns a new random password. Replaced in tests.
type SecretGenerator func() (string, error)

// Service manages PostgreSQL databases through CloudNativePG.
type Service struct {
	kube       *kube.Clients
	namespaces []string
	allowed    func(string) bool
	password   SecretGenerator
	now        func() time.Time
	log        *slog.Logger
}

// NewService builds the database service for the given managed namespaces.
func NewService(c *kube.Clients, namespaces []string, allowed func(string) bool, gen SecretGenerator, log *slog.Logger) *Service {
	return &Service{kube: c, namespaces: namespaces, allowed: allowed, password: gen, now: time.Now, log: log}
}

func (s *Service) checkNamespace(ns string) error {
	if !s.allowed(ns) {
		return apperr.New(apperr.Forbidden, "Namespace %q is not managed by KubeDB Manager", ns)
	}
	return nil
}

// List returns the databases in one namespace, or in every managed namespace when ns is empty.
func (s *Service) List(ctx context.Context, ns string) ([]Database, error) {
	targets := s.namespaces
	if ns != "" {
		if err := s.checkNamespace(ns); err != nil {
			return nil, err
		}
		targets = []string{ns}
	}
	now := s.now()
	out := []Database{}
	for _, n := range targets {
		list, err := s.kube.Dynamic.Resource(kube.CNPGCluster).Namespace(n).List(ctx, metav1.ListOptions{})
		if err != nil {
			return nil, kubeErr(err, "list databases")
		}
		for i := range list.Items {
			out = append(out, Summarize(&list.Items[i], now))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// Get returns the full detail of one database, including its pods, volumes and diagnoses.
func (s *Service) Get(ctx context.Context, ns, name string) (*Detail, error) {
	obj, err := s.cluster(ctx, ns, name)
	if err != nil {
		return nil, err
	}
	d := Summarize(obj, s.now())
	instances, err := s.instances(ctx, ns, name, d.CurrentPrimary)
	if err != nil {
		return nil, err
	}
	// A pod-level problem makes a cluster the operator still calls healthy a Warning.
	if d.Status == status.Healthy {
		for _, in := range instances {
			if in.Status == status.Failed || in.Status == status.Warning {
				d.Status = status.Warning
			}
		}
	}
	return &Detail{
		Database:        d,
		InstancesDetail: instances,
		Diagnoses:       Diagnose(d, instances),
		Conditions:      Conditions(obj),
	}, nil
}

// Manifest returns the Cluster resource as YAML, without server-side bookkeeping fields.
func (s *Service) Manifest(ctx context.Context, ns, name string) ([]byte, error) {
	obj, err := s.cluster(ctx, ns, name)
	if err != nil {
		return nil, err
	}
	unstructured.RemoveNestedField(obj.Object, "metadata", "managedFields")
	unstructured.RemoveNestedField(obj.Object, "metadata", "annotations", "kubectl.kubernetes.io/last-applied-configuration")
	return yaml.Marshal(obj.Object)
}

// Preview returns the Cluster resource a create request would produce, without creating it.
func (s *Service) Preview(req CreateRequest) ([]byte, error) {
	req.Defaults()
	if err := req.Validate(s.allowed); err != nil {
		return nil, err
	}
	return yaml.Marshal(BuildCluster(&req).Object)
}

// Create writes the credentials Secrets, the Cluster resource and, when asked, the ScheduledBackup.
// If the Cluster cannot be created, the Secrets made by this call are removed again.
func (s *Service) Create(ctx context.Context, req CreateRequest) (*Database, error) {
	req.Defaults()
	if err := req.Validate(s.allowed); err != nil {
		return nil, err
	}

	clusters := s.kube.Dynamic.Resource(kube.CNPGCluster).Namespace(req.Namespace)
	if _, err := clusters.Get(ctx, req.Name, metav1.GetOptions{}); err == nil {
		return nil, apperr.New(apperr.Conflict, "A database named %s already exists in %s", req.Name, req.Namespace)
	} else if !apierrors.IsNotFound(err) {
		return nil, kubeErr(err, "check for an existing database")
	}

	secrets := s.kube.Core.CoreV1().Secrets(req.Namespace)
	var created []string
	rollback := func() {
		for _, n := range created {
			// Use a fresh context: the request context may be what failed.
			if err := secrets.Delete(context.Background(), n, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
				s.log.Error("rollback: delete secret", "namespace", req.Namespace, "secret", n, "err", err)
			}
		}
	}

	for _, sec := range []struct{ name, user string }{
		{SuperuserSecretName(req.Name), "postgres"},
		{AppSecretName(req.Name), req.Owner},
	} {
		pw, err := s.password()
		if err != nil {
			rollback()
			return nil, apperr.Wrap(apperr.Internal, err, "Could not generate a password")
		}
		_, err = secrets.Create(ctx, &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{
				Name: sec.name, Namespace: req.Namespace,
				Labels: map[string]string{kube.LabelManagedBy: kube.ManagerName, kube.LabelCNPGCluster: req.Name},
			},
			Type:       corev1.SecretTypeBasicAuth,
			StringData: map[string]string{"username": sec.user, "password": pw},
		}, metav1.CreateOptions{})
		if err != nil {
			rollback()
			if apierrors.IsAlreadyExists(err) {
				return nil, apperr.New(apperr.Conflict, "Secret %s already exists; choose another database name", sec.name)
			}
			return nil, kubeErr(err, "create credentials")
		}
		created = append(created, sec.name)
	}

	obj, err := clusters.Create(ctx, BuildCluster(&req), metav1.CreateOptions{})
	if err != nil {
		rollback()
		if apierrors.IsAlreadyExists(err) {
			return nil, apperr.New(apperr.Conflict, "A database named %s already exists in %s", req.Name, req.Namespace)
		}
		return nil, kubeErr(err, "create database")
	}

	// Make the Secrets children of the Cluster so Kubernetes garbage-collects them with it.
	owner := ownerRef(obj)
	for _, n := range created {
		patch := []byte(`{"metadata":{"ownerReferences":[` + owner + `]}}`)
		if _, err := secrets.Patch(ctx, n, types.MergePatchType, patch, metav1.PatchOptions{}); err != nil {
			s.log.Warn("set secret owner", "namespace", req.Namespace, "secret", n, "err", err)
		}
	}

	if req.Backup.Enabled {
		sb := BuildScheduledBackup(&req)
		sb.SetOwnerReferences([]metav1.OwnerReference{{
			APIVersion: obj.GetAPIVersion(), Kind: obj.GetKind(), Name: obj.GetName(), UID: obj.GetUID(),
		}})
		if _, err := s.kube.Dynamic.Resource(kube.CNPGScheduledBackup).Namespace(req.Namespace).Create(ctx, sb, metav1.CreateOptions{}); err != nil {
			// The database exists; report the backup problem without undoing it.
			s.log.Error("create scheduled backup", "namespace", req.Namespace, "database", req.Name, "err", err)
		}
	}

	d := Summarize(obj, s.now())
	return &d, nil
}

// Delete removes a database. The caller must repeat the database name in confirm,
// and only databases created by KubeDB Manager can be deleted here.
func (s *Service) Delete(ctx context.Context, ns, name, confirm string) error {
	if confirm != name {
		return apperr.Validation(map[string]string{"confirm": "Type the database name to confirm deletion"})
	}
	obj, err := s.cluster(ctx, ns, name)
	if err != nil {
		return err
	}
	if obj.GetLabels()[kube.LabelManagedBy] != kube.ManagerName {
		return apperr.New(apperr.Forbidden, "%s was not created by KubeDB Manager and is read-only here", name)
	}
	if err := s.kube.Dynamic.Resource(kube.CNPGCluster).Namespace(ns).Delete(ctx, name, metav1.DeleteOptions{}); err != nil {
		return kubeErr(err, "delete database")
	}
	// Secrets carry an owner reference and are garbage-collected; this also covers
	// Secrets made before owner references were set.
	for _, n := range []string{SuperuserSecretName(name), AppSecretName(name)} {
		sec, err := s.kube.Core.CoreV1().Secrets(ns).Get(ctx, n, metav1.GetOptions{})
		if err != nil || sec.Labels[kube.LabelManagedBy] != kube.ManagerName {
			continue
		}
		if err := s.kube.Core.CoreV1().Secrets(ns).Delete(ctx, n, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
			s.log.Warn("delete secret", "namespace", ns, "secret", n, "err", err)
		}
	}
	return nil
}

func (s *Service) cluster(ctx context.Context, ns, name string) (*unstructured.Unstructured, error) {
	if err := s.checkNamespace(ns); err != nil {
		return nil, err
	}
	obj, err := s.kube.Dynamic.Resource(kube.CNPGCluster).Namespace(ns).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, kubeErr(err, "get database")
	}
	return obj, nil
}

// volumeBindGrace is how long a new volume may stay Pending before it counts as a failure.
const volumeBindGrace = 2 * time.Minute

// volumeStuck tells a claim that stays Pending from the few seconds every new instance needs to bind.
func (s *Service) volumeStuck(pvc corev1.PersistentVolumeClaim) bool {
	return pvc.Status.Phase == corev1.ClaimPending && s.now().Sub(pvc.CreationTimestamp.Time) > volumeBindGrace
}

func (s *Service) instances(ctx context.Context, ns, name, primary string) ([]Instance, error) {
	sel := metav1.ListOptions{LabelSelector: kube.LabelCNPGCluster + "=" + name}
	pods, err := s.kube.Core.CoreV1().Pods(ns).List(ctx, sel)
	if err != nil {
		return nil, kubeErr(err, "list pods")
	}
	pvcs, err := s.kube.Core.CoreV1().PersistentVolumeClaims(ns).List(ctx, sel)
	if err != nil {
		return nil, kubeErr(err, "list volumes")
	}
	pvcByName := map[string]corev1.PersistentVolumeClaim{}
	for _, p := range pvcs.Items {
		pvcByName[p.Name] = p
	}

	out := []Instance{}
	seen := map[string]bool{}
	for _, p := range pods.Items {
		// CloudNativePG also labels its initdb/join job pods and poolers; keep the instance pods only.
		if _, ok := p.Labels["cnpg.io/podRole"]; ok && p.Labels["cnpg.io/podRole"] != "instance" {
			continue
		}
		// Job pods do not carry podRole in every release, so check the owner as well.
		if owner := metav1.GetControllerOf(&p); owner != nil && owner.Kind == "Job" {
			continue
		}
		in := instanceFromPod(p, primary)
		// CloudNativePG names each instance's data PVC after the pod.
		if pvc, ok := pvcByName[p.Name]; ok {
			in.PVC, in.PVCPhase = pvc.Name, string(pvc.Status.Phase)
			if q, ok := pvc.Spec.Resources.Requests[corev1.ResourceStorage]; ok {
				in.StorageSize = q.String()
			}
			if s.volumeStuck(pvc) {
				in.Status = status.Failed
			}
		}
		seen[p.Name] = true
		out = append(out, in)
	}
	// A PVC without a pod is an instance that could not be scheduled yet.
	for _, pvc := range pvcs.Items {
		if seen[pvc.Name] || pvc.Labels["cnpg.io/pvcRole"] == "PG_WAL" {
			continue
		}
		in := Instance{Name: pvc.Name, Role: "replica", Phase: "Pending", Status: status.Progressing,
			PVC: pvc.Name, PVCPhase: string(pvc.Status.Phase), CreatedAt: pvc.CreationTimestamp.Time}
		if s.volumeStuck(pvc) {
			in.Status = status.Failed
		}
		out = append(out, in)
	}
	sort.Slice(out, func(i, j int) bool {
		if (out[i].Role == "primary") != (out[j].Role == "primary") {
			return out[i].Role == "primary"
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

func instanceFromPod(p corev1.Pod, primary string) Instance {
	role := "replica"
	if p.Name == primary || p.Labels[kube.LabelCNPGRole] == "primary" || p.Labels["role"] == "primary" {
		role = "primary"
	}
	in := Instance{
		Name: p.Name, Role: role, Phase: string(p.Status.Phase),
		Node: p.Spec.NodeName, PodIP: p.Status.PodIP, CreatedAt: p.CreationTimestamp.Time,
	}
	for _, c := range p.Status.Conditions {
		if c.Type == corev1.PodReady && c.Status == corev1.ConditionTrue {
			in.Ready = true
		}
	}
	for _, cs := range p.Status.ContainerStatuses {
		if cs.Name != "postgres" && len(p.Status.ContainerStatuses) > 1 {
			continue
		}
		in.Restarts = cs.RestartCount
		if t := cs.LastTerminationState.Terminated; t != nil {
			in.LastTermination = t.Reason
		}
		if w := cs.State.Waiting; w != nil && w.Reason != "" {
			in.Phase = w.Reason // e.g. CrashLoopBackOff, ImagePullBackOff
		}
	}
	switch {
	case in.Ready && in.LastTermination == "OOMKilled", in.Ready && in.Restarts >= 3:
		in.Status = status.Warning
	case in.Ready:
		in.Status = status.Healthy
	case p.Status.Phase == corev1.PodPending:
		in.Status = status.Progressing
	case in.Phase == "CrashLoopBackOff" || p.Status.Phase == corev1.PodFailed:
		in.Status = status.Failed
	default:
		in.Status = status.Degraded
	}
	return in
}

func ownerRef(obj *unstructured.Unstructured) string {
	b, _ := json.Marshal(metav1.OwnerReference{
		APIVersion: obj.GetAPIVersion(), Kind: obj.GetKind(), Name: obj.GetName(), UID: obj.GetUID(),
	})
	return string(b)
}

// kubeErr maps a Kubernetes API error onto an application error.
func kubeErr(err error, action string) error {
	var apiStatus apierrors.APIStatus
	switch {
	case apierrors.IsNotFound(err):
		// A 404 that names no object means the resource type itself is missing:
		// the CloudNativePG CRDs are not installed.
		if errors.As(err, &apiStatus) && (apiStatus.Status().Details == nil || apiStatus.Status().Details.Name == "") {
			return apperr.Wrap(apperr.Unavailable, err, "CloudNativePG is not installed in this cluster")
		}
		return apperr.Wrap(apperr.NotFound, err, "Database not found")
	case apierrors.IsAlreadyExists(err):
		return apperr.Wrap(apperr.Conflict, err, "Resource already exists")
	case apierrors.IsForbidden(err):
		return apperr.Wrap(apperr.Forbidden, err, "KubeDB Manager's ServiceAccount is not allowed to %s", action)
	case apierrors.IsInvalid(err):
		return apperr.Wrap(apperr.BadRequest, err, "Kubernetes rejected the request to %s", action)
	}
	return apperr.Wrap(apperr.Upstream, err, "Kubernetes API error while trying to %s", action)
}
