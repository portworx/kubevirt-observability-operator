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

func TestReconcileCRDRejectsUnsafeRecovery(t *testing.T) {
	tests := []struct {
		name             string
		reserveAdmission bool
		wrongIdentity    bool
		wantError        string
	}{
		{
			name:      "missing admission reservation",
			wantError: "without durable admission",
		},
		{
			name:             "wrong CRD identity",
			reserveAdmission: true,
			wrongIdentity:    true,
			wantError:        "identity",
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

			ar := &actionsv1alpha1.ActionRequest{
				ObjectMeta: metav1.ObjectMeta{
					Namespace: "test",
					Name:      "collect-diags-recovery",
					UID:       types.UID("uid-recovery"),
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
						},
					},
				},
			}

			diag, err := buildActionCRD(ar)
			if err != nil {
				t.Fatal(err)
			}

			if tt.wrongIdentity {
				annotations := diag.GetAnnotations()
				annotations[crdActionUIDAnnotation] = "wrong-uid"
				diag.SetAnnotations(annotations)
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
				WithObjects(cm, ar, diag).
				WithStatusSubresource(ar).
				Build()

			scheduler := &actionscheduler.Store{
				Client: k8sClient,
			}

			request := actionscheduler.Admission{
				Namespace: ar.Namespace,
				Name:      ar.Name,
				UID:       string(ar.UID),
				Scope:     actionscheduler.ScopeCluster,
			}

			if tt.reserveAdmission {
				if err := scheduler.Acquire(ctx, request); err != nil {
					t.Fatal(err)
				}
			}

			r := &ActionRequestReconciler{
				Client:    k8sClient,
				APIReader: k8sClient,
				Scheduler: scheduler,
			}

			persistCRDTestFinalizer(t, ctx, k8sClient, ar)

			_, err = r.reconcileCRD(ctx, ar)

			if err == nil ||
				!strings.Contains(err.Error(), tt.wantError) {
				t.Fatalf(
					"expected error containing %q, got %v",
					tt.wantError,
					err,
				)
			}

			// Verify the existing diagnostic was not modified.
			after := &unstructured.Unstructured{}
			after.SetGroupVersionKind(gvk)

			if err := k8sClient.Get(
				ctx,
				types.NamespacedName{
					Namespace: diag.GetNamespace(),
					Name:      diag.GetName(),
				},
				after,
			); err != nil {
				t.Fatal(err)
			}

			if after.GetAnnotations()[crdActionUIDAnnotation] !=
				diag.GetAnnotations()[crdActionUIDAnnotation] {
				t.Fatal("diagnostic identity was unexpectedly modified")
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
					"expected one diagnostic, got %d",
					len(list.Items),
				)
			}
		})
	}
}
