package api

import "k8s.io/apimachinery/pkg/api/resource"

// quantity converts a Kubernetes quantity ("500m", "4Gi") to a float, or 0 when unset.
func quantity(s string) float64 {
	if s == "" {
		return 0
	}
	q, err := resource.ParseQuantity(s)
	if err != nil {
		return 0
	}
	return q.AsApproximateFloat64()
}
