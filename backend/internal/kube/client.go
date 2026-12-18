// Package kube builds the Kubernetes clients and names the resources the manager touches.
package kube

import (
	"fmt"

	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

// CloudNativePG resources.
var (
	CNPGCluster         = schema.GroupVersionResource{Group: "postgresql.cnpg.io", Version: "v1", Resource: "clusters"}
	CNPGBackup          = schema.GroupVersionResource{Group: "postgresql.cnpg.io", Version: "v1", Resource: "backups"}
	CNPGScheduledBackup = schema.GroupVersionResource{Group: "postgresql.cnpg.io", Version: "v1", Resource: "scheduledbackups"}
)

// PerconaMySQL is the MySQL cluster resource of the Percona Operator for MySQL.
var PerconaMySQL = schema.GroupVersionResource{Group: "ps.percona.com", Version: "v1", Resource: "perconaservermysqls"}

// Labels written on every resource the manager creates.
const (
	LabelManagedBy = "app.kubernetes.io/managed-by"
	ManagerName    = "kubedb-manager"
	// LabelCNPGCluster is the label CloudNativePG puts on a cluster's pods and PVCs.
	LabelCNPGCluster = "cnpg.io/cluster"
	// LabelCNPGRole marks pods as primary or replica.
	LabelCNPGRole = "cnpg.io/instanceRole"
	// LabelInstance holds the cluster name on the pods and PVCs of the Percona operator.
	LabelInstance = "app.kubernetes.io/instance"
	// LabelMySQLPrimary is "true" on the pod that accepts writes.
	LabelMySQLPrimary = "mysql.percona.com/primary"
)

// Clients bundles the typed and dynamic clients.
type Clients struct {
	Core    kubernetes.Interface
	Dynamic dynamic.Interface
}

// NewFromEnvironment uses the in-cluster ServiceAccount when running in a pod,
// otherwise the local kubeconfig (KUBECONFIG or ~/.kube/config).
func NewFromEnvironment() (*Clients, error) {
	cfg, err := rest.InClusterConfig()
	if err != nil {
		rules := clientcmd.NewDefaultClientConfigLoadingRules()
		cfg, err = clientcmd.NewNonInteractiveDeferredLoadingClientConfig(rules, &clientcmd.ConfigOverrides{}).ClientConfig()
		if err != nil {
			return nil, fmt.Errorf("no in-cluster config and no usable kubeconfig: %w", err)
		}
	}
	cfg.UserAgent = ManagerName
	core, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return nil, err
	}
	dyn, err := dynamic.NewForConfig(cfg)
	if err != nil {
		return nil, err
	}
	return &Clients{Core: core, Dynamic: dyn}, nil
}
