package controllers

import (
	"context"
	"testing"

	actionsv1alpha1 "github.com/portworx/kubevirt-observability-operator/api/v1alpha1"
	"github.com/portworx/kubevirt-observability-operator/internal/actionscheduler"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

type forbiddenDiagClient struct {
	client.Client
}

func (c *forbiddenDiagClient) Create(
	ctx context.Context,
	obj client.Object,
	opts ...client.CreateOption,
) error {
	if obj.GetObjectKind().GroupVersionKind().Kind == "PortworxDiag" {
		return apierrors.NewForbidden(
			schema.GroupResource{
				Group:    "portworx.io",
				Resource: "portworxdiags",
			},
			obj.GetName(),
			nil,
		)
	}
	return c.Client.Create(ctx, obj, opts...)
}

func TestReconcileCRDForbiddenRetainsAdmission(t *testing.T) {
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
		Group: "portworx.io", Version: "v1", Kind: "PortworxDiag",
	}
	scheme.AddKnownTypeWithName(gvk, &unstructured.Unstructured{})

	ar := &actionsv1alpha1.ActionRequest{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: "test",
			Name:      "collect-diags-forbidden",
			UID:       types.UID("uid-forbidden"),
		},
		Spec: actionsv1alpha1.ActionRequestSpec{
			Scope: actionsv1alpha1.ActionScope(actionscheduler.ScopeCluster),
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

	base := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(cm, ar).
		WithStatusSubresource(ar).
		Build()

	r := &ActionRequestReconciler{
		Client:    &forbiddenDiagClient{Client: base},
		APIReader: base,
		Scheduler: &actionscheduler.Store{
			Client:    base,
			APIReader: base,
		},
	}

	persistCRDTestFinalizer(t, ctx, base, ar)

	_, err := r.reconcileCRD(ctx, ar)
	if !apierrors.IsForbidden(err) {
		t.Fatalf("expected Forbidden error, got %v", err)
	}

	admission := actionscheduler.Admission{
		Namespace: ar.Namespace,
		Name:      ar.Name,
		UID:       string(ar.UID),
		Scope:     actionscheduler.ScopeCluster,
	}

	found, err := r.Scheduler.HasAdmission(ctx, admission)
	if err != nil || !found {
		t.Fatalf("admission must remain held: found=%t err=%v", found, err)
	}

	list := &unstructured.UnstructuredList{}
	list.SetAPIVersion("portworx.io/v1")
	list.SetKind("PortworxDiagList")

	if err := base.List(ctx, list); err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 0 {
		t.Fatalf("expected no diagnostics, got %d", len(list.Items))
	}
}
