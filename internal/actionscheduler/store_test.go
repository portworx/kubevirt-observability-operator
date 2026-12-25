package actionscheduler

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()

	scheme := runtime.NewScheme()

	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}

	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      DefaultConfigMap,
			Namespace: DefaultNamespace,
		},
		Data: map[string]string{
			stateKey: `{"Active":[]}`,
		},
	}

	return &Store{
		Client: fake.NewClientBuilder().
			WithScheme(scheme).
			WithObjects(cm).
			Build(),
		Namespace: DefaultNamespace,
	}
}

func TestStorePersistsAdmissionAcrossInstances(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	request := Admission{
		Namespace: "test",
		Name:      "cluster-action",
		UID:       "uid-1",
		Scope:     ScopeCluster,
	}

	if err := store.Acquire(ctx, request); err != nil {
		t.Fatal(err)
	}

	// Simulate operator restart by creating a new Store instance
	// using the same Kubernetes client.
	restarted := &Store{
		Client:    store.Client,
		Namespace: store.Namespace,
		Name:      store.Name,
	}

	state, err := restarted.GetState(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if len(state.Active) != 1 {
		t.Fatalf("expected one persisted admission, got %d", len(state.Active))
	}

	if state.Active[0] != request {
		t.Fatalf("unexpected persisted admission: %+v", state.Active[0])
	}
}

func TestStoreRejectsConflictingClusterAction(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	first := Admission{
		Namespace: "test",
		Name:      "cluster-a",
		UID:       "uid-a",
		Scope:     ScopeCluster,
	}

	second := Admission{
		Namespace: "test",
		Name:      "cluster-b",
		UID:       "uid-b",
		Scope:     ScopeCluster,
	}

	if err := store.Acquire(ctx, first); err != nil {
		t.Fatal(err)
	}

	if err := store.Acquire(ctx, second); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected conflict, got %v", err)
	}
}

func TestStoreAllowsConcurrentResourceAdmissions(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	for _, name := range []string{"resource-a", "resource-b"} {
		if err := store.Acquire(ctx, Admission{
			Namespace: "test",
			Name:      name,
			UID:       name,
			Scope:     ScopeResource,
		}); err != nil {
			t.Fatal(err)
		}
	}

	state, err := store.GetState(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if len(state.Active) != 2 {
		t.Fatalf("expected two admissions, got %d", len(state.Active))
	}
}

func TestStoreReleasePreservesOtherAdmissions(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	first := Admission{
		Namespace: "test",
		Name:      "resource-a",
		UID:       "uid-a",
		Scope:     ScopeResource,
	}

	second := Admission{
		Namespace: "test",
		Name:      "resource-b",
		UID:       "uid-b",
		Scope:     ScopeResource,
	}

	for _, request := range []Admission{first, second} {
		if err := store.Acquire(ctx, request); err != nil {
			t.Fatal(err)
		}
	}

	if err := store.Release(ctx, first); err != nil {
		t.Fatal(err)
	}

	state, err := store.GetState(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if len(state.Active) != 1 || state.Active[0] != second {
		t.Fatalf("unexpected state after release: %+v", state.Active)
	}
}

func TestStoreRejectsRecreatedActionRequest(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	first := Admission{
		Namespace: "test",
		Name:      "action-a",
		UID:       "old-uid",
		Scope:     ScopeResource,
	}

	second := Admission{
		Namespace: "test",
		Name:      "action-a",
		UID:       "new-uid",
		Scope:     ScopeResource,
	}

	if err := store.Acquire(ctx, first); err != nil {
		t.Fatal(err)
	}

	if err := store.Acquire(ctx, second); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected UID conflict, got %v", err)
	}
}

func TestStoreConcurrentClusterAdmissions(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	const workers = 20

	var wg sync.WaitGroup
	var successes atomic.Int32
	var conflicts atomic.Int32
	var unexpected atomic.Int32

	start := make(chan struct{})

	for i := 0; i < workers; i++ {
		wg.Add(1)

		go func(i int) {
			defer wg.Done()

			<-start

			request := Admission{
				Namespace: "test",
				Name:      fmt.Sprintf("cluster-%d", i),
				UID:       fmt.Sprintf("uid-%d", i),
				Scope:     ScopeCluster,
			}

			err := store.Acquire(ctx, request)

			switch {
			case err == nil:
				successes.Add(1)

			case errors.Is(err, ErrConflict):
				conflicts.Add(1)

			default:
				unexpected.Add(1)
				t.Errorf("unexpected admission error: %v", err)
			}
		}(i)
	}

	close(start)
	wg.Wait()

	if unexpected.Load() != 0 {
		t.Fatalf("unexpected errors: %d", unexpected.Load())
	}

	if successes.Load() != 1 {
		t.Fatalf(
			"expected exactly one admitted cluster action, got %d",
			successes.Load(),
		)
	}

	if conflicts.Load() != workers-1 {
		t.Fatalf(
			"expected %d conflicts, got %d",
			workers-1,
			conflicts.Load(),
		)
	}

	state, err := store.GetState(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if len(state.Active) != 1 {
		t.Fatalf(
			"expected one persisted cluster admission, got %d",
			len(state.Active),
		)
	}
}

func TestStoreConcurrentResourceAdmissions(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	const workers = 20

	var wg sync.WaitGroup
	var unexpected atomic.Int32

	start := make(chan struct{})

	for i := 0; i < workers; i++ {
		wg.Add(1)

		go func(i int) {
			defer wg.Done()

			<-start

			request := Admission{
				Namespace: "test",
				Name:      fmt.Sprintf("resource-%d", i),
				UID:       fmt.Sprintf("uid-%d", i),
				Scope:     ScopeResource,
			}

			if err := store.Acquire(ctx, request); err != nil {
				unexpected.Add(1)
				t.Errorf("resource admission failed: %v", err)
			}
		}(i)
	}

	close(start)
	wg.Wait()

	if unexpected.Load() != 0 {
		t.Fatalf(
			"expected all resource admissions to succeed, got %d errors",
			unexpected.Load(),
		)
	}

	state, err := store.GetState(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if len(state.Active) != workers {
		t.Fatalf(
			"expected %d resource admissions, got %d",
			workers,
			len(state.Active),
		)
	}
}

func TestStoreFailsClosedWhenConfigMapMissing(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	// Simulate accidental deletion of the admission ConfigMap.
	cm := &corev1.ConfigMap{}

	if err := store.Client.Get(ctx, store.key(), cm); err != nil {
		t.Fatal(err)
	}

	if err := store.Client.Delete(ctx, cm); err != nil {
		t.Fatal(err)
	}

	request := Admission{
		Namespace: "test",
		Name:      "action-a",
		UID:       "uid-a",
		Scope:     ScopeCluster,
	}

	if _, err := store.GetState(ctx); !errors.Is(err, ErrStoreNotInitialized) {
		t.Fatalf("expected missing-store error from GetState, got %v", err)
	}

	if err := store.Acquire(ctx, request); !errors.Is(err, ErrStoreNotInitialized) {
		t.Fatalf("expected missing-store error from Acquire, got %v", err)
	}

	if err := store.Release(ctx, request); !errors.Is(err, ErrStoreNotInitialized) {
		t.Fatalf("expected missing-store error from Release, got %v", err)
	}

	// Acquire must never recreate a missing ConfigMap.
	err := store.Client.Get(ctx, store.key(), cm)
	if !apierrors.IsNotFound(err) {
		t.Fatalf("expected ConfigMap to remain missing, got %v", err)
	}
}

func TestAcquireFailsClosedWithoutInitializedStore(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	// Remove the ConfigMap created by the shared test fixture.
	// Acquire must fail closed when admission state is absent.
	existingCM := &corev1.ConfigMap{}
	if err := store.Client.Get(ctx, store.key(), existingCM); err != nil {
		t.Fatal(err)
	}
	if err := store.Client.Delete(ctx, existingCM); err != nil {
		t.Fatal(err)
	}

	request := Admission{
		Namespace: "test",
		Name:      "collect-portworx-diags",
		UID:       "uid-123",
		Scope:     ScopeCluster,
	}

	err := store.Acquire(ctx, request)
	if !errors.Is(err, ErrStoreNotInitialized) {
		t.Fatalf(
			"expected ErrStoreNotInitialized, got %v",
			err,
		)
	}

	cm := &corev1.ConfigMap{}
	err = store.Client.Get(ctx, store.key(), cm)

	if !apierrors.IsNotFound(err) {
		t.Fatalf(
			"Acquire unexpectedly created admission ConfigMap: %v",
			err,
		)
	}
}
