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
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

func TestActionRequestCRDDeletionLifecycle(t *testing.T) {
	tests := []struct {
		name        string
		createDiag  bool
		diagPhase   string
		wantBlocked bool
	}{
		{
			name: "delete before execution",
		},
		{
			name:        "delete running diagnostic",
			createDiag:  true,
			diagPhase:   "Running",
			wantBlocked: true,
		},
		{
			name:       "delete completed diagnostic",
			createDiag: true,
			diagPhase:  "Completed",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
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
			scheme.AddKnownTypeWithName(
				gvk,
				&unstructured.Unstructured{},
			)

			now := metav1.Now()

			ar := &actionsv1alpha1.ActionRequest{
				ObjectMeta: metav1.ObjectMeta{
					Namespace:         "test",
					Name:              "delete-diags",
					UID:               types.UID("uid-delete"),
					Finalizers:        []string{actionRequestFinalizer},
					DeletionTimestamp: &now,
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
								Raw: []byte(
									`{"spec":{"portworx":{"podDiags":true}}}`,
								),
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

			objects := []client.Object{cm, ar}

			if tt.createDiag {
				diag, err := buildActionCRD(ar)
				if err != nil {
					t.Fatal(err)
				}

				diag.SetGeneration(1)

				if err := unstructured.SetNestedField(
					diag.Object,
					tt.diagPhase,
					"status", "phase",
				); err != nil {
					t.Fatal(err)
				}

				if err := unstructured.SetNestedField(
					diag.Object,
					int64(1),
					"status", "observedGeneration",
				); err != nil {
					t.Fatal(err)
				}

				objects = append(objects, diag)
			}

			k8sClient := fake.NewClientBuilder().
				WithScheme(scheme).
				WithObjects(objects...).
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

			admission := actionscheduler.Admission{
				Namespace: ar.Namespace,
				Name:      ar.Name,
				UID:       string(ar.UID),
				Scope:     actionscheduler.ScopeCluster,
			}

			if tt.createDiag {
				if err := scheduler.Acquire(ctx, admission); err != nil {
					t.Fatal(err)
				}
			}

			key := types.NamespacedName{
				Namespace: ar.Namespace,
				Name:      ar.Name,
			}

			reconcile := func() ctrl.Result {
				t.Helper()
				result, err := r.Reconcile(
					ctx,
					ctrl.Request{NamespacedName: key},
				)
				if err != nil {
					t.Fatal(err)
				}
				return result
			}

			result := reconcile()

			if tt.wantBlocked {
				if result.RequeueAfter <= 0 {
					t.Fatal("expected requeue while diagnostic is running")
				}

				current := &actionsv1alpha1.ActionRequest{}
				if err := k8sClient.Get(ctx, key, current); err != nil {
					t.Fatal(err)
				}

				if !controllerutil.ContainsFinalizer(
					current, actionRequestFinalizer,
				) {
					t.Fatal("finalizer removed while diagnostic is running")
				}

				found, err := scheduler.HasAdmission(ctx, admission)
				if err != nil || !found {
					t.Fatalf(
						"admission lost during execution: %t %v",
						found, err,
					)
				}
				return
			}

			// Terminal diagnostic may require another reconciliation
			// to persist its execution reference and status.
			if tt.createDiag {
				reconcile()
				reconcile()
			}

			current := &actionsv1alpha1.ActionRequest{}
			err := k8sClient.Get(ctx, key, current)

			if err != nil && !apierrors.IsNotFound(err) {
				t.Fatalf("read ActionRequest after deletion: %v", err)
			}

			if err == nil && controllerutil.ContainsFinalizer(
				current, actionRequestFinalizer,
			) {
				t.Fatal("finalizer still present after safe deletion")
			}

			found, err := scheduler.HasAdmission(ctx, admission)
			if err != nil {
				t.Fatal(err)
			}
			if found {
				t.Fatal("admission still held after safe deletion")
			}
		})
	}
}
