package actionscheduler

import (
	"context"
	"strings"
	"testing"

	actionsv1alpha1 "github.com/portworx/kubevirt-observability-operator/api/v1alpha1"
	"github.com/portworx/kubevirt-observability-operator/internal/actions"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestRecoverCreationLifecycle(t *testing.T) {
	tests := []struct {
		name          string
		phase         CreationPhase
		diagExists    bool
		wrongIdentity bool
		wantDecision  CreationRecoveryDecision
		wantPhase     CreationPhase
		wantError     string
	}{
		{
			name:         "creating recovers existing diagnostic",
			phase:        CreationCreating,
			diagExists:   true,
			wantDecision: RecoveryObserve,
			wantPhase:    CreationRunning,
		},
		{
			name:         "creating missing diagnostic remains blocked",
			phase:        CreationCreating,
			wantDecision: RecoveryWait,
			wantPhase:    CreationCreating,
		},
		{
			name:          "creating rejects wrong diagnostic identity",
			phase:         CreationCreating,
			diagExists:    true,
			wrongIdentity: true,
			wantDecision:  RecoveryBlocked,
			wantPhase:     CreationCreating,
			wantError:     "identity",
		},
		{
			name:         "running recovers existing diagnostic",
			phase:        CreationRunning,
			diagExists:   true,
			wantDecision: RecoveryObserve,
			wantPhase:    CreationRunning,
		},
		{
			name:         "running missing diagnostic is unsafe",
			phase:        CreationRunning,
			wantDecision: RecoveryBlocked,
			wantPhase:    CreationRunning,
			wantError:    "missing",
		},
		{
			name:         "rejected execution cannot restart",
			phase:        CreationRejected,
			wantDecision: RecoveryBlocked,
			wantPhase:    CreationRejected,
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
				Group: "portworx.io", Version: "v1",
				Kind: "PortworxDiag",
			}
			scheme.AddKnownTypeWithName(gvk, &unstructured.Unstructured{})

			ar := &actionsv1alpha1.ActionRequest{
				ObjectMeta: metav1.ObjectMeta{
					Namespace: "test",
					Name:      "collect-diags-recovery",
					UID:       types.UID("uid-recovery"),
				},
				Spec: actionsv1alpha1.ActionRequestSpec{
					Scope: actionsv1alpha1.ActionScopeCluster,
					Execution: actionsv1alpha1.ActionExecutionSpec{
						Type: actionsv1alpha1.ActionTypeCRD,
						CRD: &actionsv1alpha1.CRDExecutionSpec{
							APIVersion: "portworx.io/v1",
							Kind:       "PortworxDiag",
							Namespace:  "portworx",
						},
					},
				},
			}

			request := Admission{
				Namespace: ar.Namespace,
				Name:      ar.Name,
				UID:       string(ar.UID),
				Scope:     ScopeCluster,
			}

			name := actions.CRDName(
				ar.Namespace, ar.Name, string(ar.UID),
			)

			objects := []client.Object{ar}

			if tt.diagExists {
				annotations := map[string]interface{}{
					"kubevirt-observability.io/action-request-namespace": ar.Namespace,
					"kubevirt-observability.io/action-request-name":      ar.Name,
					"kubevirt-observability.io/action-request-uid":       string(ar.UID),
				}
				if tt.wrongIdentity {
					annotations["kubevirt-observability.io/action-request-uid"] = "wrong-uid"
				}

				diag := &unstructured.Unstructured{
					Object: map[string]interface{}{
						"apiVersion": "portworx.io/v1",
						"kind":       "PortworxDiag",
						"metadata": map[string]interface{}{
							"name":        name,
							"namespace":   "portworx",
							"annotations": annotations,
						},
						"spec": map[string]interface{}{
							"portworx": map[string]interface{}{
								"podDiags": true,
							},
						},
					},
				}
				objects = append(objects, diag)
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
			objects = append(objects, cm)

			k8sClient := fake.NewClientBuilder().
				WithScheme(scheme).
				WithObjects(objects...).
				Build()

			store := &Store{
				Client:    k8sClient,
				APIReader: k8sClient,
			}

			if err := store.AcquireCreation(ctx, request); err != nil {
				t.Fatal(err)
			}

			if err := store.TransitionCreation(
				ctx, request, CreationReserved, CreationCreating,
			); err != nil {
				t.Fatal(err)
			}

			if tt.phase != CreationCreating {
				if err := store.TransitionCreation(
					ctx, request, CreationCreating, tt.phase,
				); err != nil {
					t.Fatal(err)
				}
			}

			// Simulate an operator restart with a fresh Store.
			restarted := &Store{
				Client:    k8sClient,
				APIReader: k8sClient,
			}

			got, err := restarted.RecoverCreation(ctx, ar, name)

			if got != tt.wantDecision {
				t.Fatalf(
					"decision: expected %q, got %q",
					tt.wantDecision, got,
				)
			}

			if tt.wantError != "" {
				if err == nil || !strings.Contains(
					err.Error(), tt.wantError,
				) {
					t.Fatalf(
						"expected error containing %q, got %v",
						tt.wantError, err,
					)
				}
			} else if err != nil {
				t.Fatalf("unexpected recovery error: %v", err)
			}

			state, err := restarted.GetState(ctx)
			if err != nil {
				t.Fatal(err)
			}

			if state.Creation[CreationKey(request)] != tt.wantPhase {
				t.Fatalf(
					"expected persisted phase %q, got %q",
					tt.wantPhase,
					state.Creation[CreationKey(request)],
				)
			}

			if len(state.Active) != 1 ||
				state.Active[0] != request {
				t.Fatalf(
					"recovery changed admission: %+v",
					state.Active,
				)
			}
		})
	}
}
