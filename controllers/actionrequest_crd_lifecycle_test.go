package controllers

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	actionsv1alpha1 "github.com/portworx/kubevirt-observability-operator/api/v1alpha1"
	"github.com/portworx/kubevirt-observability-operator/internal/actions"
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

func TestReconcileCRDRequiresScheduler(t *testing.T) {
	ctx := context.Background()
	scheme := runtime.NewScheme()

	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := actionsv1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}

	scheme.AddKnownTypeWithName(
		schema.GroupVersionKind{
			Group: "portworx.io", Version: "v1", Kind: "PortworxDiag",
		},
		&unstructured.Unstructured{},
	)

	template, err := json.Marshal(map[string]interface{}{
		"spec": map[string]interface{}{
			"portworx": map[string]interface{}{
				"podDiags": true,
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	ar := &actionsv1alpha1.ActionRequest{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: "test",
			Name:      "collect-diags",
			UID:       types.UID("uid-123"),
		},
		Spec: actionsv1alpha1.ActionRequestSpec{
			Scope: actionsv1alpha1.ActionScope(actionscheduler.ScopeCluster),
			Execution: actionsv1alpha1.ActionExecutionSpec{
				Type: actionsv1alpha1.ActionTypeCRD,
				CRD: &actionsv1alpha1.CRDExecutionSpec{
					APIVersion: "portworx.io/v1",
					Kind:       "PortworxDiag",
					Namespace:  "portworx",
					Template:   runtime.RawExtension{Raw: template},
				},
			},
		},
	}

	k8sClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(ar).
		Build()

	r := &ActionRequestReconciler{
		Client:    k8sClient,
		APIReader: k8sClient,
	}

	_, err = r.reconcileCRD(ctx, ar)
	if err == nil || !strings.Contains(err.Error(), "scheduler") {
		t.Fatalf("expected scheduler error, got %v", err)
	}

	diag := &unstructured.Unstructured{}
	diag.SetAPIVersion("portworx.io/v1")
	diag.SetKind("PortworxDiag")

	err = k8sClient.Get(
		ctx,
		types.NamespacedName{
			Namespace: "portworx",
			Name: actions.CRDName(
				ar.Namespace, ar.Name, string(ar.UID),
			),
		},
		diag,
	)

	if err == nil {
		t.Fatal("PortworxDiag was created without scheduler admission")
	}
}

// TestReconcileCRDCreatesOnce verifies that CRD creation requires
// admission and repeated reconciliation does not duplicate execution.
func TestReconcileCRDCreatesOnce(t *testing.T) {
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

	template := []byte(`{"spec":{"portworx":{"podDiags":true}}}`)

	ar := &actionsv1alpha1.ActionRequest{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: "test",
			Name:      "collect-diags",
			UID:       types.UID("uid-123"),
		},
		Spec: actionsv1alpha1.ActionRequestSpec{
			Scope: actionsv1alpha1.ActionScope(actionscheduler.ScopeCluster),
			Execution: actionsv1alpha1.ActionExecutionSpec{
				Type: actionsv1alpha1.ActionTypeCRD,
				CRD: &actionsv1alpha1.CRDExecutionSpec{
					APIVersion: "portworx.io/v1",
					Kind:       "PortworxDiag",
					Namespace:  "portworx",
					Template:   runtime.RawExtension{Raw: template},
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

	k8sClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(cm, ar).
		WithStatusSubresource(ar).
		Build()

	scheduler := &actionscheduler.Store{Client: k8sClient, APIReader: k8sClient}
	r := &ActionRequestReconciler{
		Client:    k8sClient,
		APIReader: k8sClient,
		Scheduler: scheduler,
	}

	persistCRDTestFinalizer(t, ctx, k8sClient, ar)

	if _, err := r.reconcileCRD(ctx, ar); err != nil {
		t.Fatalf("first reconcile: %v", err)
	}

	name := actions.CRDName(ar.Namespace, ar.Name, string(ar.UID))
	diag := &unstructured.Unstructured{}
	diag.SetGroupVersionKind(gvk)

	key := types.NamespacedName{
		Namespace: "portworx",
		Name:      name,
	}

	if err := k8sClient.Get(ctx, key, diag); err != nil {
		t.Fatalf("expected created PortworxDiag: %v", err)
	}

	firstUID := diag.GetUID()

	admission := actionscheduler.Admission{
		Namespace: ar.Namespace,
		Name:      ar.Name,
		UID:       string(ar.UID),
		Scope:     actionscheduler.ScopeCluster,
	}

	found, err := scheduler.HasAdmission(ctx, admission)
	if err != nil || !found {
		t.Fatalf("expected durable admission: found=%t err=%v", found, err)
	}

	// Simulate another reconciliation after the resource exists.
	persistCRDTestFinalizer(t, ctx, k8sClient, ar)

	if _, err := r.reconcileCRD(ctx, ar); err != nil {
		t.Fatalf("second reconcile: %v", err)
	}

	after := &unstructured.Unstructured{}
	after.SetGroupVersionKind(gvk)

	if err := k8sClient.Get(ctx, key, after); err != nil {
		t.Fatal(err)
	}

	if after.GetUID() != firstUID {
		t.Fatal("PortworxDiag identity changed after reconciliation")
	}

	list := &unstructured.UnstructuredList{}
	list.SetAPIVersion("portworx.io/v1")
	list.SetKind("PortworxDiagList")

	if err := k8sClient.List(
		ctx, list, client.InNamespace("portworx"),
	); err != nil {
		t.Fatal(err)
	}

	if len(list.Items) != 1 {
		t.Fatalf("expected one PortworxDiag, got %d", len(list.Items))
	}
}

// TestReconcileCRDRecoversAfterRestart verifies that an existing
// PortworxDiag can be recovered without creating another diagnostic.
func TestReconcileCRDRecoversAfterRestart(t *testing.T) {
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
			Name:      "collect-diags-restart",
			UID:       types.UID("uid-restart"),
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

	k8sClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(cm, ar).
		WithStatusSubresource(ar).
		Build()

	scheduler := &actionscheduler.Store{Client: k8sClient, APIReader: k8sClient}

	first := &ActionRequestReconciler{
		Client:    k8sClient,
		APIReader: k8sClient,
		Scheduler: scheduler,
	}

	// First reconcile acquires admission and creates PortworxDiag.
	persistCRDTestFinalizer(t, ctx, k8sClient, ar)

	if _, err := first.reconcileCRD(ctx, ar); err != nil {
		t.Fatal(err)
	}

	// Simulate restart: construct a new reconciler.
	restarted := &ActionRequestReconciler{
		Client:    k8sClient,
		APIReader: k8sClient,
		Scheduler: &actionscheduler.Store{Client: k8sClient, APIReader: k8sClient},
	}

	freshAR := &actionsv1alpha1.ActionRequest{}
	if err := k8sClient.Get(
		ctx,
		types.NamespacedName{
			Namespace: ar.Namespace,
			Name:      ar.Name,
		},
		freshAR,
	); err != nil {
		t.Fatal(err)
	}

	if _, err := restarted.reconcileCRD(ctx, freshAR); err != nil {
		t.Fatalf("restart recovery failed: %v", err)
	}

	if freshAR.Status.Execution == nil {
		t.Fatal("execution reference was not recovered")
	}

	list := &unstructured.UnstructuredList{}
	list.SetAPIVersion("portworx.io/v1")
	list.SetKind("PortworxDiagList")

	if err := k8sClient.List(
		ctx,
		list,
		client.InNamespace("portworx"),
	); err != nil {
		t.Fatal(err)
	}

	if len(list.Items) != 1 {
		t.Fatalf(
			"expected exactly one PortworxDiag after restart, got %d",
			len(list.Items),
		)
	}
}
