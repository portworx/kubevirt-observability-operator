package actionscheduler

import (
	"context"
	"errors"
	"testing"
	"time"

	actionsv1alpha1 "github.com/portworx/kubevirt-observability-operator/api/v1alpha1"
	"github.com/portworx/kubevirt-observability-operator/internal/actions"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func newBootstrapTestStore(t *testing.T) *Store {
	t.Helper()

	scheme := runtime.NewScheme()

	if err := batchv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}

	for _, add := range []func(*runtime.Scheme) error{
		corev1.AddToScheme,
		actionsv1alpha1.AddToScheme,
	} {
		if err := add(scheme); err != nil {
			t.Fatal(err)
		}
	}

	k8sClient := fake.NewClientBuilder().
		WithScheme(scheme).
		Build()

	return &Store{
		Client:    k8sClient,
		APIReader: k8sClient,
		Namespace: DefaultNamespace,
	}
}

func TestBootstrapWithoutActions(t *testing.T) {
	ctx := context.Background()
	store := newBootstrapTestStore(t)

	if err := store.Bootstrap(ctx); err != nil {
		t.Fatal(err)
	}

	cm := &corev1.ConfigMap{}
	err := store.Client.Get(ctx, store.key(), cm)
	if !apierrors.IsNotFound(err) {
		t.Fatalf("expected no admission ConfigMap, got %v", err)
	}
}

func TestBootstrapWithActions(t *testing.T) {
	ctx := context.Background()
	store := newBootstrapTestStore(t)

	configStore := &actions.Store{
		Client: store.Client,
	}

	action := actions.Action{
		Name:    "test-action",
		Enabled: true,
		Match: actions.Match{
			AlertNames: []string{"TestAlert"},
		},
		Type:    actions.TypeCRD,
		Scope:   actions.ScopeCluster,
		Timeout: 20 * time.Minute,
		CRD: &actions.CRDAction{
			APIVersion: "portworx.io/v1",
			Kind:       "PortworxDiag",
			Namespace:  "portworx",
			Template: map[string]interface{}{
				"spec": map[string]interface{}{
					"portworx": map[string]interface{}{
						"podDiags": true,
					},
				},
			},
			Completion: actions.CRDCompletion{
				Field:         "status.phase",
				SuccessValues: []string{"Completed"},
			},
		},
	}

	if err := configStore.Apply(ctx, action); err != nil {
		t.Fatal(err)
	}

	if err := store.Bootstrap(ctx); err != nil {
		t.Fatal(err)
	}

	state, err := store.GetState(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if len(state.Active) != 0 {
		t.Fatalf("expected empty admission state, got %+v", state.Active)
	}
}

func TestBootstrapPreservesExistingReservations(t *testing.T) {
	ctx := context.Background()
	store := newBootstrapTestStore(t)

	if err := store.Initialize(ctx); err != nil {
		t.Fatal(err)
	}

	request := Admission{
		Namespace: "test",
		Name:      "existing-action",
		UID:       "uid-1",
		Scope:     ScopeCluster,
	}

	if err := store.Acquire(ctx, request); err != nil {
		t.Fatal(err)
	}

	if err := store.Bootstrap(ctx); err != nil {
		t.Fatal(err)
	}

	state, err := store.GetState(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if len(state.Active) != 1 || state.Active[0] != request {
		t.Fatalf("reservation was lost: %+v", state.Active)
	}
}

func TestBootstrapRejectsUnrecoverableExecutions(t *testing.T) {
	ctx := context.Background()
	store := newBootstrapTestStore(t)

	ar := &actionsv1alpha1.ActionRequest{}
	ar.Name = "existing-action"
	ar.Namespace = "test"
	ar.UID = types.UID("uid-1")

	if err := store.Client.Create(ctx, ar); err != nil {
		t.Fatal(err)
	}

	err := store.Bootstrap(ctx)
	if !errors.Is(err, ErrRecoveryRequired) {
		t.Fatalf("expected recovery error, got %v", err)
	}
}
