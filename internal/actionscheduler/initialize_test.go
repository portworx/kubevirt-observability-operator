package actionscheduler

import (
	"context"
	"errors"
	"testing"

	actionsv1alpha1 "github.com/portworx/kubevirt-observability-operator/api/v1alpha1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func newInitializationStore(t *testing.T, objects ...client.Object) *Store {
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

	k8sClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(objects...).
		Build()

	return &Store{
		Client:    k8sClient,
		APIReader: k8sClient,
		Namespace: DefaultNamespace,
	}
}

func TestInitializeFreshStore(t *testing.T) {
	ctx := context.Background()
	store := newInitializationStore(t)

	if err := store.Initialize(ctx); err != nil {
		t.Fatal(err)
	}

	state, err := store.GetState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if state.Active == nil || len(state.Active) != 0 {
		t.Fatalf("expected empty initialized Active array: %+v", state)
	}

	// Initialization must be idempotent.
	if err := store.Initialize(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestInitializePreservesReservations(t *testing.T) {
	ctx := context.Background()
	store := newInitializationStore(t)

	if err := store.Initialize(ctx); err != nil {
		t.Fatal(err)
	}

	request := Admission{
		Namespace: "test",
		Name:      "action-a",
		UID:       "uid-a",
		Scope:     ScopeCluster,
	}
	if err := store.Acquire(ctx, request); err != nil {
		t.Fatal(err)
	}

	if err := store.Initialize(ctx); err != nil {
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

func TestInitializeRejectsExistingActionRequest(t *testing.T) {
	ar := &actionsv1alpha1.ActionRequest{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: "test",
			Name:      "existing-action",
			UID:       types.UID("uid-existing"),
		},
	}
	store := newInitializationStore(t, ar)

	err := store.Initialize(context.Background())
	if !errors.Is(err, ErrRecoveryRequired) {
		t.Fatalf("expected recovery required, got %v", err)
	}
}

func TestInitializeRejectsOrphanedActionJob(t *testing.T) {
	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: "test",
			Name:      "orphan-action",
			Labels: map[string]string{
				"app.kubernetes.io/managed-by":             "kubevirt-observability-operator",
				"kubevirt-observability.io/action-request": "missing-action",
			},
		},
	}
	store := newInitializationStore(t, job)

	err := store.Initialize(context.Background())
	if !errors.Is(err, ErrRecoveryRequired) {
		t.Fatalf("expected recovery required, got %v", err)
	}
}

func TestInitializeRejectsCorruptStore(t *testing.T) {
	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: DefaultNamespace,
			Name:      DefaultConfigMap,
		},
		Data: map[string]string{
			stateKey: `{"Active":null}`,
		},
	}
	store := newInitializationStore(t, cm)

	if err := store.Initialize(context.Background()); err == nil {
		t.Fatal("expected corrupt store rejection")
	}
}

func TestInitializeRejectsMissingClient(t *testing.T) {
	store := &Store{}
	if err := store.Initialize(context.Background()); err == nil {
		t.Fatal("expected missing client error")
	}
}
