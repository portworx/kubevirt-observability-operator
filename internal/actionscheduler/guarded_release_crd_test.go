package actionscheduler

import (
	"context"
	"errors"
	"testing"

	actionsv1alpha1 "github.com/portworx/kubevirt-observability-operator/api/v1alpha1"
	"github.com/portworx/kubevirt-observability-operator/internal/actionexecution"
	"github.com/portworx/kubevirt-observability-operator/internal/actions"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestReleaseCompletedCRD(t *testing.T) {
	tests := []struct {
		name        string
		phase       string
		arPhase     actionsv1alpha1.ActionRequestPhase
		observed    int64
		wrongUID    bool
		wantRelease bool
	}{
		{
			name:        "completed diagnostic",
			phase:       "Completed",
			arPhase:     actionsv1alpha1.ActionRequestSucceeded,
			observed:    1,
			wantRelease: true,
		},
		{
			name:        "failed diagnostic",
			phase:       "Failed",
			arPhase:     actionsv1alpha1.ActionRequestFailed,
			observed:    1,
			wantRelease: true,
		},
		{
			name:     "ActionRequest succeeded but diagnostic failed",
			phase:    "Failed",
			arPhase:  actionsv1alpha1.ActionRequestSucceeded,
			observed: 1,
		},
		{
			name:     "ActionRequest failed but diagnostic completed",
			phase:    "Completed",
			arPhase:  actionsv1alpha1.ActionRequestFailed,
			observed: 1,
		},
		{
			name:        "timed out ActionRequest with completed diagnostic",
			phase:       "Completed",
			arPhase:     actionsv1alpha1.ActionRequestTimedOut,
			observed:    1,
			wantRelease: true,
		},
		{
			name:     "running diagnostic",
			phase:    "Running",
			arPhase:  actionsv1alpha1.ActionRequestTimedOut,
			observed: 1,
		},
		{
			name:     "stale completion",
			phase:    "Completed",
			arPhase:  actionsv1alpha1.ActionRequestSucceeded,
			observed: 0,
		},
		{
			name:     "wrong diagnostic UID annotation",
			phase:    "Completed",
			arPhase:  actionsv1alpha1.ActionRequestSucceeded,
			observed: 1,
			wrongUID: true,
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

			gvk := metav1.TypeMeta{
				APIVersion: "portworx.io/v1",
				Kind:       "PortworxDiag",
			}

			_ = gvk

			crdGVK := schema.GroupVersionKind{
				Group:   "portworx.io",
				Version: "v1",
				Kind:    "PortworxDiag",
			}
			scheme.AddKnownTypeWithName(
				crdGVK,
				&unstructured.Unstructured{},
			)

			request := Admission{
				Namespace: "test",
				Name:      "collect-diags",
				UID:       "uid-123",
				Scope:     ScopeCluster,
			}

			crdName := actions.CRDName(
				request.Namespace,
				request.Name,
				request.UID,
			)

			ar := &actionsv1alpha1.ActionRequest{
				ObjectMeta: metav1.ObjectMeta{
					Namespace: request.Namespace,
					Name:      request.Name,
					UID:       types.UID(request.UID),
				},
				Spec: actionsv1alpha1.ActionRequestSpec{
					Execution: actionsv1alpha1.ActionExecutionSpec{
						Type: actionsv1alpha1.ActionTypeCRD,
						CRD: &actionsv1alpha1.CRDExecutionSpec{
							APIVersion: "portworx.io/v1",
							Kind:       "PortworxDiag",
							Namespace:  "portworx",
							Completion: actionsv1alpha1.CRDCompletionSpec{
								Field:         "status.phase",
								SuccessValues: []string{"Completed"},
								FailureValues: []string{"Failed"},
							},
						},
					},
				},
				Status: actionsv1alpha1.ActionRequestStatus{
					Phase: tt.arPhase,
					Execution: &actionsv1alpha1.ActionExecutionReference{
						APIVersion: "portworx.io/v1",
						Kind:       "PortworxDiag",
						Namespace:  "portworx",
						Name:       crdName,
					},
				},
			}

			uid := request.UID
			if tt.wrongUID {
				uid = "wrong-uid"
			}

			diag := &unstructured.Unstructured{
				Object: map[string]interface{}{
					"apiVersion": "portworx.io/v1",
					"kind":       "PortworxDiag",
					"metadata": map[string]interface{}{
						"name":       crdName,
						"namespace":  "portworx",
						"generation": int64(1),
						"annotations": map[string]interface{}{
							actionexecution.ActionNamespaceAnnotation: request.Namespace,
							actionexecution.ActionNameAnnotation:      request.Name,
							actionexecution.ActionUIDAnnotation:       uid,
						},
					},
					"status": map[string]interface{}{
						"phase":              tt.phase,
						"observedGeneration": tt.observed,
					},
				},
			}

			cm := &corev1.ConfigMap{
				ObjectMeta: metav1.ObjectMeta{
					Namespace: DefaultNamespace,
					Name:      DefaultConfigMap,
				},
				Data: map[string]string{
					stateKey: `{"Active":[]}`,
				},
			}

			k8sClient := fake.NewClientBuilder().
				WithScheme(scheme).
				WithObjects(cm, ar, diag).
				WithStatusSubresource(ar, diag).
				Build()

			store := &Store{Client: k8sClient, APIReader: k8sClient}

			if err := store.Initialize(ctx); err != nil {
				t.Fatal(err)
			}

			if err := store.Acquire(ctx, request); err != nil {
				t.Fatal(err)
			}

			err := store.ReleaseCompleted(ctx, request)

			if tt.wantRelease && err != nil {
				t.Fatalf("expected release, got %v", err)
			}

			if !tt.wantRelease && !errors.Is(err, ErrReleaseNotSafe) {
				t.Fatalf("expected unsafe release rejection, got %v", err)
			}

			state, err := store.GetState(ctx)
			if err != nil {
				t.Fatal(err)
			}

			expected := 1
			if tt.wantRelease {
				expected = 0
			}

			if len(state.Active) != expected {
				t.Fatalf("expected %d active admissions, got %+v",
					expected, state.Active)
			}
		})
	}
}
