package controllers

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	actionsv1alpha1 "github.com/portworx/kubevirt-observability-operator/api/v1alpha1"
	"github.com/portworx/kubevirt-observability-operator/internal/actionscheduler"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"

	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

type countingDiagClient struct {
	client.Client
	createAttempts atomic.Int64
}

func (c *countingDiagClient) Create(
	ctx context.Context,
	obj client.Object,
	opts ...client.CreateOption,
) error {
	if obj.GetObjectKind().GroupVersionKind().Kind == "PortworxDiag" {
		c.createAttempts.Add(1)
	}
	return c.Client.Create(ctx, obj, opts...)
}

func TestReconcileCRDConcurrentCreateOnce(t *testing.T) {
	ctx := context.Background()
	scheme := runtime.NewScheme()

	for _, add := range []func(*runtime.Scheme) error{
		corev1.AddToScheme,
		actionsv1alpha1.AddToScheme,
	} {
		if err := add(scheme); err != nil {
			t.Fatal(err)
		}
	}

	gvk := schema.GroupVersionKind{
		Group:   "portworx.io",
		Version: "v1",
		Kind:    "PortworxDiag",
	}
	scheme.AddKnownTypeWithName(gvk, &unstructured.Unstructured{})

	ar := &actionsv1alpha1.ActionRequest{
		ObjectMeta: metav1.ObjectMeta{
			Namespace:  "test",
			Name:       "collect-diags-concurrent",
			UID:        types.UID("uid-concurrent"),
			Finalizers: []string{actionRequestFinalizer},
		},
		Spec: actionsv1alpha1.ActionRequestSpec{
			Scope: actionsv1alpha1.ActionScopeCluster,
			Execution: actionsv1alpha1.ActionExecutionSpec{
				Type: actionsv1alpha1.ActionTypeCRD,
				CRD: &actionsv1alpha1.CRDExecutionSpec{
					APIVersion: "portworx.io/v1",
					Kind:       "PortworxDiag",
					Namespace:  "portworx",
					Template: runtime.RawExtension{
						Raw: []byte(`{"spec":{"portworx":{"podDiags":true}}}`),
					},
				},
			},
		},
	}

	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      actionscheduler.DefaultConfigMap,
			Namespace: actionscheduler.DefaultNamespace,
		},
		Data: map[string]string{
			"state.json": `{"Active":[]}`,
		},
	}

	baseClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(cm, ar).
		WithStatusSubresource(ar).
		Build()

	countingClient := &countingDiagClient{
		Client: baseClient,
	}

	scheduler := &actionscheduler.Store{
		Client:    baseClient,
		APIReader: baseClient,
	}

	const workers = 20

	var wg sync.WaitGroup
	errorsCh := make(chan error, workers)

	for i := 0; i < workers; i++ {
		wg.Add(1)

		go func() {
			defer wg.Done()

			// Each worker uses an independent reconciler and
			// a fresh ActionRequest copy.
			r := &ActionRequestReconciler{
				Client:    countingClient,
				APIReader: baseClient,
				Scheduler: scheduler,
			}

			current := &actionsv1alpha1.ActionRequest{}

			if err := baseClient.Get(
				ctx,
				types.NamespacedName{
					Namespace: ar.Namespace,
					Name:      ar.Name,
				},
				current,
			); err != nil {
				errorsCh <- err
				return
			}

			_, err := r.reconcileCRD(ctx, current)
			if err != nil {
				errorsCh <- err
			}
		}()
	}

	wg.Wait()
	close(errorsCh)

	for err := range errorsCh {
		t.Errorf("unexpected concurrent reconciliation error: %v", err)
	}

	attempts := countingClient.createAttempts.Load()
	if attempts != 1 {
		t.Fatalf(
			"expected exactly one PortworxDiag Create attempt, got %d",
			attempts,
		)
	}

	list := &unstructured.UnstructuredList{}
	list.SetAPIVersion("portworx.io/v1")
	list.SetKind("PortworxDiagList")

	if err := baseClient.List(
		ctx, list, client.InNamespace("portworx"),
	); err != nil {
		t.Fatal(err)
	}

	if len(list.Items) != 1 {
		t.Fatalf(
			"expected exactly one PortworxDiag, got %d",
			len(list.Items),
		)
	}

	request := actionscheduler.Admission{
		Namespace: ar.Namespace,
		Name:      ar.Name,
		UID:       string(ar.UID),
		Scope:     actionscheduler.ScopeCluster,
	}

	state, err := scheduler.GetState(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if len(state.Active) != 1 ||
		state.Active[0] != request {
		t.Fatalf("unexpected admission state: %+v", state.Active)
	}

	key := actionscheduler.CreationKey(request)

	if state.Creation[key] != actionscheduler.CreationCreating &&
		state.Creation[key] != actionscheduler.CreationRunning {
		t.Fatalf(
			"unexpected creation phase: %q",
			state.Creation[key],
		)
	}

	if state.CreationClaims[key] == "" {
		t.Fatal("creation claim token was not persisted")
	}

	fmt.Printf(
		"Concurrent reconciliation verified: %d workers, %d Create attempt\n",
		workers,
		attempts,
	)
}
