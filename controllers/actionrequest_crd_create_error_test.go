package controllers

import (
	"context"
	"errors"
	"strings"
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

// createThenErrorClient simulates the API server creating a CRD
// successfully, followed by the client receiving a network error.
type createThenErrorClient struct {
	client.Client
	injected bool
}

func (c *createThenErrorClient) Create(
	ctx context.Context,
	obj client.Object,
	opts ...client.CreateOption,
) error {
	if obj.GetObjectKind().GroupVersionKind().Kind == "PortworxDiag" &&
		!c.injected {
		c.injected = true

		if err := c.Client.Create(ctx, obj, opts...); err != nil {
			return err
		}

		return errors.New("simulated connection reset after create")
	}

	return c.Client.Create(ctx, obj, opts...)
}

func TestReconcileCRDRecoversAmbiguousCreate(t *testing.T) {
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
			Namespace: "test",
			Name:      "collect-diags-ambiguous",
			UID:       types.UID("uid-ambiguous"),
		},
		Spec: actionsv1alpha1.ActionRequestSpec{
			Scope: actionsv1alpha1.ActionScope(
				actionscheduler.ScopeCluster,
			),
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

	wrappedClient := &createThenErrorClient{
		Client: baseClient,
	}

	r := &ActionRequestReconciler{
		Client:    wrappedClient,
		APIReader: baseClient,
		Scheduler: &actionscheduler.Store{
			Client:    baseClient,
			APIReader: baseClient,
		},
	}

	persistCRDTestFinalizer(t, ctx, baseClient, ar)

	// The API server creates the CRD, but the client sees an error.
	_, err := r.reconcileCRD(ctx, ar)

	if err == nil || !strings.Contains(err.Error(), "connection reset") {
		t.Fatalf("expected simulated create error, got %v", err)
	}

	request := actionscheduler.Admission{
		Namespace: ar.Namespace,
		Name:      ar.Name,
		UID:       string(ar.UID),
		Scope:     actionscheduler.ScopeCluster,
	}

	found, err := r.Scheduler.HasAdmission(ctx, request)
	if err != nil || !found {
		t.Fatalf(
			"admission must remain held after ambiguous create: %t %v",
			found, err,
		)
	}

	// Retry must recover the existing CRD rather than create another.
	fresh := &actionsv1alpha1.ActionRequest{}
	if err := baseClient.Get(
		ctx,
		types.NamespacedName{
			Namespace: ar.Namespace,
			Name:      ar.Name,
		},
		fresh,
	); err != nil {
		t.Fatal(err)
	}

	if _, err := r.reconcileCRD(ctx, fresh); err != nil {
		t.Fatalf("recovery failed: %v", err)
	}

	if fresh.Status.Execution == nil {
		t.Fatal("execution reference was not recovered")
	}

	list := &unstructured.UnstructuredList{}
	list.SetAPIVersion("portworx.io/v1")
	list.SetKind("PortworxDiagList")

	if err := baseClient.List(ctx, list); err != nil {
		t.Fatal(err)
	}

	if len(list.Items) != 1 {
		t.Fatalf(
			"expected one PortworxDiag after recovery, got %d",
			len(list.Items),
		)
	}
}
