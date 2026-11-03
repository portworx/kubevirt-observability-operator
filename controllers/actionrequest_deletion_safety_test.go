package controllers

import (
	"context"
	"strings"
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

func TestActionRequestCRDDeletionSafety(t *testing.T) {
	tests := []struct {
		name           string
		diagExists     bool
		diagPhase      string
		admitted       bool
		actionPhase    actionsv1alpha1.ActionRequestPhase
		wrongReference bool
		wantError      string
		wantRelease    bool
		wantFinalizer  bool
		wantPhase      actionsv1alpha1.ActionRequestPhase
	}{
		{
			name:           "mismatched execution reference",
			diagExists:     true,
			diagPhase:      "Completed",
			admitted:       true,
			wrongReference: true,
			wantError:      "execution reference mismatch",
			wantFinalizer:  true,
		},
		{
			name:        "timeout preserved after completion",
			diagExists:  true,
			diagPhase:   "Completed",
			admitted:    true,
			actionPhase: actionsv1alpha1.ActionRequestTimedOut,
			wantRelease: true,
			wantPhase:   actionsv1alpha1.ActionRequestTimedOut,
		},
		{
			name:          "diagnostic without admission",
			diagExists:    true,
			diagPhase:     "Completed",
			wantError:     "without admission",
			wantFinalizer: true,
		},
		{
			name:          "succeeded request with failed diagnostic",
			diagExists:    true,
			diagPhase:     "Failed",
			admitted:      true,
			actionPhase:   actionsv1alpha1.ActionRequestSucceeded,
			wantError:     "succeeded but CRD execution did not",
			wantFinalizer: true,
		},
		{
			name:          "failed request with completed diagnostic",
			diagExists:    true,
			diagPhase:     "Completed",
			admitted:      true,
			actionPhase:   actionsv1alpha1.ActionRequestFailed,
			wantError:     "failed but CRD execution did not",
			wantFinalizer: true,
		},
		{
			name:          "missing diagnostic with admission",
			admitted:      true,
			wantError:     "execution resource missing",
			wantFinalizer: true,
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
			scheme.AddKnownTypeWithName(
				gvk,
				&unstructured.Unstructured{},
			)

			now := metav1.Now()

			ar := &actionsv1alpha1.ActionRequest{
				ObjectMeta: metav1.ObjectMeta{
					Namespace:         "test",
					Name:              "delete-safety",
					UID:               types.UID("uid-delete-safety"),
					Finalizers:        []string{actionRequestFinalizer},
					DeletionTimestamp: &now,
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
							Completion: actionsv1alpha1.CRDCompletionSpec{
								Field:         "status.phase",
								SuccessValues: []string{"Completed"},
								FailureValues: []string{"Failed"},
							},
						},
					},
				},
				Status: actionsv1alpha1.ActionRequestStatus{
					Phase: tt.actionPhase,
				},
			}

			expected, err := buildActionCRD(ar)
			if err != nil {
				t.Fatal(err)
			}

			if tt.diagExists {
				refName := expected.GetName()
				if tt.wrongReference {
					refName = "another-diagnostic"
				}

				ar.Status.Execution = &actionsv1alpha1.ActionExecutionReference{
					APIVersion: "portworx.io/v1",
					Kind:       "PortworxDiag",
					Namespace:  "portworx",
					Name:       refName,
				}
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

			if tt.diagExists {
				diag := expected.DeepCopy()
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

			if tt.admitted {
				if err := scheduler.Acquire(ctx, admission); err != nil {
					t.Fatal(err)
				}
			}

			key := types.NamespacedName{
				Namespace: ar.Namespace,
				Name:      ar.Name,
			}

			// Allow multiple reconciliations for status persistence,
			// guarded release, and finalizer removal.
			for i := 0; i < 4; i++ {
				_, err := r.Reconcile(
					ctx,
					ctrl.Request{NamespacedName: key},
				)

				if tt.wantError != "" {
					if err == nil || !strings.Contains(
						err.Error(), tt.wantError,
					) {
						t.Fatalf(
							"expected error containing %q, got %v",
							tt.wantError, err,
						)
					}
					break
				}

				if err != nil {
					t.Fatalf("reconcile %d: %v", i, err)
				}
			}

			current := &actionsv1alpha1.ActionRequest{}
			err = k8sClient.Get(ctx, key, current)

			if err != nil && !apierrors.IsNotFound(err) {
				t.Fatalf("read ActionRequest: %v", err)
			}

			if tt.wantFinalizer {
				if err != nil {
					t.Fatal("ActionRequest deleted despite unsafe execution")
				}
				if !controllerutil.ContainsFinalizer(
					current, actionRequestFinalizer,
				) {
					t.Fatal("finalizer removed despite unsafe execution")
				}
			} else if tt.wantRelease {
				if err == nil && controllerutil.ContainsFinalizer(
					current, actionRequestFinalizer,
				) {
					t.Fatal("finalizer retained after safe release")
				}
			}

			if tt.wantPhase != "" && err == nil {
				if current.Status.Phase != tt.wantPhase {
					t.Fatalf(
						"expected phase %s, got %s",
						tt.wantPhase, current.Status.Phase,
					)
				}
			}

			found, err := scheduler.HasAdmission(ctx, admission)
			if err != nil {
				t.Fatal(err)
			}

			if tt.wantRelease && found {
				t.Fatal("admission was not released")
			}

			if tt.admitted && !tt.wantRelease && !found {
				t.Fatal("admission released during unsafe deletion")
			}
		})
	}
}
