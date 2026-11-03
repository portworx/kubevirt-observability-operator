package controllers

import (
	"context"
	"testing"

	actionsv1alpha1 "github.com/portworx/kubevirt-observability-operator/api/v1alpha1"
	"github.com/portworx/kubevirt-observability-operator/internal/actionscheduler"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestReconcileCRDTerminalRelease(t *testing.T) {
	tests := []struct {
		name      string
		diagPhase string
		wantPhase actionsv1alpha1.ActionRequestPhase
	}{
		{
			name:      "completed diagnostic",
			diagPhase: "Completed",
			wantPhase: actionsv1alpha1.ActionRequestSucceeded,
		},
		{
			name:      "failed diagnostic",
			diagPhase: "Failed",
			wantPhase: actionsv1alpha1.ActionRequestFailed,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			scheme := runtime.NewScheme()

			if err := corev1.AddToScheme(scheme); err != nil {
				t.Fatal(err)
			}
			if err := actionsv1alpha1.AddToScheme(scheme); err != nil {
				t.Fatal(err)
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
					Name:      "collect-diags-terminal",
					UID:       types.UID("uid-terminal"),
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
							Completion: actionsv1alpha1.CRDCompletionSpec{
								Field:         "status.phase",
								SuccessValues: []string{"Completed"},
								FailureValues: []string{"Failed"},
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

			scheduler := &actionscheduler.Store{
				Client:    k8sClient,
				APIReader: k8sClient,
			}
			r := &ActionRequestReconciler{
				Client:    k8sClient,
				APIReader: k8sClient,
				Scheduler: scheduler,
			}

			key := types.NamespacedName{
				Namespace: ar.Namespace,
				Name:      ar.Name,
			}

			persistCRDTestFinalizer(t, ctx, k8sClient, ar)

			// Create the diagnostic.
			if _, err := r.Reconcile(ctx, ctrl.Request{
				NamespacedName: key,
			}); err != nil {
				t.Fatal(err)
			}

			// Recover and persist the execution reference.
			if _, err := r.Reconcile(ctx, ctrl.Request{
				NamespacedName: key,
			}); err != nil {
				t.Fatal(err)
			}

			current := &actionsv1alpha1.ActionRequest{}
			if err := k8sClient.Get(ctx, key, current); err != nil {
				t.Fatal(err)
			}
			if current.Status.Execution == nil {
				t.Fatal("execution reference missing")
			}

			ref := current.Status.Execution
			diag := &unstructured.Unstructured{}
			diag.SetGroupVersionKind(gvk)

			diagKey := types.NamespacedName{
				Namespace: ref.Namespace,
				Name:      ref.Name,
			}
			if err := k8sClient.Get(ctx, diagKey, diag); err != nil {
				t.Fatal(err)
			}

			// Simulate the Portworx Operator completing the diagnostic.
			diag.SetGeneration(1)
			if err := unstructured.SetNestedField(
				diag.Object, tt.diagPhase, "status", "phase",
			); err != nil {
				t.Fatal(err)
			}
			if err := unstructured.SetNestedField(
				diag.Object, int64(1), "status", "observedGeneration",
			); err != nil {
				t.Fatal(err)
			}
			if err := k8sClient.Update(ctx, diag); err != nil {
				t.Fatal(err)
			}

			// Reconcile terminal state.
			if _, err := r.Reconcile(ctx, ctrl.Request{
				NamespacedName: key,
			}); err != nil {
				t.Fatal(err)
			}

			// Reconcile again to release admission.
			if _, err := r.Reconcile(ctx, ctrl.Request{
				NamespacedName: key,
			}); err != nil {
				t.Fatal(err)
			}

			current = &actionsv1alpha1.ActionRequest{}
			if err := k8sClient.Get(ctx, key, current); err != nil {
				t.Fatal(err)
			}
			if current.Status.Phase != tt.wantPhase {
				t.Fatalf(
					"expected %s, got %s",
					tt.wantPhase,
					current.Status.Phase,
				)
			}

			admission := actionscheduler.Admission{
				Namespace: ar.Namespace,
				Name:      ar.Name,
				UID:       string(ar.UID),
				Scope:     actionscheduler.ScopeCluster,
			}

			found, err := scheduler.HasAdmission(ctx, admission)
			if err != nil {
				t.Fatal(err)
			}
			if found {
				t.Fatal("admission was not released")
			}
		})
	}
}
