package actionscheduler

import (
	"context"
	"errors"
	"testing"

	actionsv1alpha1 "github.com/portworx/kubevirt-observability-operator/api/v1alpha1"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func newSplitHistoryStore(
	t *testing.T,
	authoritativeObjects ...client.Object,
) *Store {
	t.Helper()

	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{
		corev1.AddToScheme,
		batchv1.AddToScheme,
		actionsv1alpha1.AddToScheme,
	} {
		if err := add(scheme); err != nil {
			t.Fatal(err)
		}
	}

	// The cached client sees an empty cluster.
	staleClient := fake.NewClientBuilder().
		WithScheme(scheme).
		Build()

	// The authoritative reader sees actual execution history.
	directReader := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(authoritativeObjects...).
		Build()

	return &Store{
		Client:    staleClient,
		APIReader: directReader,
		Namespace: DefaultNamespace,
	}
}

func TestInitializeUsesAuthoritativeHistory(t *testing.T) {
	tests := []struct {
		name   string
		object client.Object
	}{
		{
			name: "ActionRequest hidden from cached client",
			object: &actionsv1alpha1.ActionRequest{
				ObjectMeta: metav1.ObjectMeta{
					Namespace: "test",
					Name:      "existing-action",
					UID:       types.UID("uid-existing"),
				},
			},
		},
		{
			name: "action Job hidden from cached client",
			object: &batchv1.Job{
				ObjectMeta: metav1.ObjectMeta{
					Namespace: "test",
					Name:      "existing-job",
					Labels: map[string]string{
						"app.kubernetes.io/managed-by":             "kubevirt-observability-operator",
						"kubevirt-observability.io/action-request": "existing-action",
					},
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			store := newSplitHistoryStore(t, tt.object)

			err := store.Initialize(ctx)
			if !errors.Is(err, ErrRecoveryRequired) {
				t.Fatalf(
					"expected ErrRecoveryRequired, got %v",
					err,
				)
			}

			cm := &corev1.ConfigMap{}
			err = store.Client.Get(ctx, store.key(), cm)
			if !apierrors.IsNotFound(err) {
				t.Fatalf(
					"admission store must not be created: %v",
					err,
				)
			}
		})
	}
}

func TestInitializeRejectsMissingAPIReader(t *testing.T) {
	store := newInitializationStore(t)
	store.APIReader = nil

	err := store.Initialize(context.Background())
	if err == nil {
		t.Fatal("expected missing APIReader to reject initialization")
	}
}

func TestBootstrapRejectsMissingAPIReader(t *testing.T) {
	store := newBootstrapTestStore(t)
	store.APIReader = nil

	err := store.Bootstrap(context.Background())
	if err == nil {
		t.Fatal("expected missing APIReader to reject bootstrap")
	}
}
