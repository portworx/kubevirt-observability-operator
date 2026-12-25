package controllers

import (
	"context"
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

func TestReconcileCRDMissingExecution(t *testing.T) {
	tests := []struct {
		name       string
		phase      actionscheduler.CreationPhase
		wantError  string
		wantCreate bool
		wantWait   bool
	}{
		{
			name:     "creating missing diagnostic",
			phase:    actionscheduler.CreationCreating,
			wantWait: true,
		},
		{
			name:      "running missing diagnostic",
			phase:     actionscheduler.CreationRunning,
			wantError: "missing",
		},
		{
			name:      "rejected missing diagnostic",
			phase:     actionscheduler.CreationRejected,
			wantError: "blocked",
		},
		{
			name:       "reserved missing diagnostic",
			phase:      actionscheduler.CreationReserved,
			wantCreate: true,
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
				gvk, &unstructured.Unstructured{},
			)

			ar := &actionsv1alpha1.ActionRequest{
				ObjectMeta: metav1.ObjectMeta{
					Namespace:  "test",
					Name:       "collect-diags-missing",
					UID:        types.UID("uid-missing"),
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
								Raw: []byte(
									`{"spec":{"portworx":{"podDiags":true}}}`,
								),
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

			request := actionscheduler.Admission{
				Namespace: ar.Namespace,
				Name:      ar.Name,
				UID:       string(ar.UID),
				Scope:     actionscheduler.ScopeCluster,
			}

			if err := scheduler.AcquireCreation(ctx, request); err != nil {
				t.Fatal(err)
			}

			if tt.phase != actionscheduler.CreationReserved {
				claimed, err := scheduler.ClaimCreationWithToken(
					ctx, request, "attempt-existing",
				)
				if err != nil || !claimed {
					t.Fatalf("setup claim failed: %t %v", claimed, err)
				}
			}

			if tt.phase == actionscheduler.CreationRunning {
				if err := scheduler.TransitionCreation(
					ctx, request,
					actionscheduler.CreationCreating,
					actionscheduler.CreationRunning,
				); err != nil {
					t.Fatal(err)
				}
			}

			if tt.phase == actionscheduler.CreationRejected {
				if err := scheduler.RejectCreation(
					ctx, request, "attempt-existing",
				); err != nil {
					t.Fatal(err)
				}
			}

			r := &ActionRequestReconciler{
				Client:    k8sClient,
				APIReader: k8sClient,
				Scheduler: scheduler,
			}

			result, err := r.reconcileCRD(ctx, ar)

			if tt.wantError != "" {
				if err == nil ||
					!strings.Contains(err.Error(), tt.wantError) {
					t.Fatalf(
						"expected error containing %q, got %v",
						tt.wantError, err,
					)
				}
			} else if err != nil {
				t.Fatalf("unexpected reconcile error: %v", err)
			}

			if tt.wantWait && result.RequeueAfter <= 0 {
				t.Fatal("expected requeue while creation is uncertain")
			}

			list := &unstructured.UnstructuredList{}
			list.SetAPIVersion("portworx.io/v1")
			list.SetKind("PortworxDiagList")

			if err := k8sClient.List(
				ctx, list, client.InNamespace("portworx"),
			); err != nil {
				t.Fatal(err)
			}

			wantCount := 0
			if tt.wantCreate {
				wantCount = 1
			}

			if len(list.Items) != wantCount {
				t.Fatalf(
					"expected %d diagnostics, got %d",
					wantCount, len(list.Items),
				)
			}

			state, err := scheduler.GetState(ctx)
			if err != nil {
				t.Fatal(err)
			}

			if len(state.Active) != 1 ||
				state.Active[0] != request {
				t.Fatal("admission reservation changed")
			}

			wantPhase := tt.phase
			if tt.wantCreate {
				wantPhase = actionscheduler.CreationCreating
			}

			if state.Creation[actionscheduler.CreationKey(request)] != wantPhase {
				t.Fatalf(
					"unexpected persisted creation phase: %q",
					state.Creation[actionscheduler.CreationKey(request)],
				)
			}
		})
	}
}
