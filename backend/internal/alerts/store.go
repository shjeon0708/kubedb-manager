package alerts

import (
	"context"
	"encoding/json"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/util/retry"
)

// Store persists the document. Load returns nil when nothing has been saved yet.
type Store interface {
	Load(ctx context.Context) (*Document, error)
	Save(ctx context.Context, d *Document) error
}

// MemoryStore forgets everything on restart. Used in demo mode and tests.
type MemoryStore struct{ raw []byte }

// Load returns the saved document.
func (m *MemoryStore) Load(context.Context) (*Document, error) { return decode(m.raw) }

// Save keeps a copy of the document.
func (m *MemoryStore) Save(_ context.Context, d *Document) (err error) {
	m.raw, err = json.Marshal(d)
	return err
}

const secretKey = "alerts.json"

// SecretStore keeps the document in a Kubernetes Secret, because channels hold tokens and passwords.
// The Helm chart creates the empty Secret, so the API needs no permission on any other one.
type SecretStore struct {
	Client          kubernetes.Interface
	Namespace, Name string
}

// Load reads the Secret.
func (s *SecretStore) Load(ctx context.Context) (*Document, error) {
	sec, err := s.Client.CoreV1().Secrets(s.Namespace).Get(ctx, s.Name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	return decode(sec.Data[secretKey])
}

// Save replaces the document in the Secret.
func (s *SecretStore) Save(ctx context.Context, d *Document) error {
	b, err := json.Marshal(d)
	if err != nil {
		return err
	}
	return retry.OnError(retry.DefaultRetry, apierrors.IsConflict, func() error {
		sec, err := s.Client.CoreV1().Secrets(s.Namespace).Get(ctx, s.Name, metav1.GetOptions{})
		if err != nil {
			return err
		}
		if sec.Data == nil {
			sec.Data = map[string][]byte{}
		}
		sec.Data[secretKey] = b
		_, err = s.Client.CoreV1().Secrets(s.Namespace).Update(ctx, sec, metav1.UpdateOptions{})
		return err
	})
}

func decode(raw []byte) (*Document, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var d Document
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, err
	}
	return &d, nil
}
