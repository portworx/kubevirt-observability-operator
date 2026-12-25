package actionscheduler

import (
	"context"
	"errors"
	"testing"
	"time"

	actionsv1alpha1 "github.com/portworx/kubevirt-observability-operator/api/v1alpha1"
	"github.com/portworx/kubevirt-observability-operator/internal/actionexecution"
	"github.com/portworx/kubevirt-observability-operator/internal/actions"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func newPortworxDiagStartupStore(t *testing.T, managed bool) *Store {
	t.Helper()

	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{
		corev1.AddToScheme,
		batchv1.AddToScheme,
		actionsv1alpha1.AddToScheme,
	} {
		if err := add(scheme); err != nil {
			t.Fatal(err)
		}
	}

	diagGVK := schema.GroupVersionKind{
		Group:   "portworx.io",
		Version: "v1",
		Kind:    "PortworxDiag",
	}
	scheme.AddKnownTypeWithName(
		diagGVK,
		&unstructured.Unstructured{},
	)
	scheme.AddKnownTypeWithName(
		testDiagCRDGVK,
		&unstructured.Unstructured{},
	)

	diag := &unstructured.Unstructured{}
	diag.SetGroupVersionKind(diagGVK)
	diag.SetNamespace("portworx")
	diag.SetName("startup-test-diagnostic")

	if managed {
		diag.SetLabels(map[string]string{
			"app.kubernetes.io/managed-by": "kubevirt-observability-operator",
		})
		diag.SetAnnotations(map[string]string{
			actionexecution.ActionNamespaceAnnotation: "test",
			actionexecution.ActionNameAnnotation:      "collect-diags",
			actionexecution.ActionUIDAnnotation:       "uid-123",
		})
	}

	k8sClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(testDiagCRD(), diag).
		Build()

	return &Store{
		Client:    k8sClient,
		APIReader: k8sClient,
		Namespace: DefaultNamespace,
	}
}

func TestPortworxDiagStartupRecovery(t *testing.T) {
	tests := []struct {
		name       string
		managed    bool
		bootstrap  bool
		configured bool
		wantReject bool
	}{
		{
			name:       "Initialize rejects orphan",
			managed:    true,
			wantReject: true,
		},
		{
			name:       "Bootstrap without actions rejects orphan",
			managed:    true,
			bootstrap:  true,
			wantReject: true,
		},
		{
			name:       "Bootstrap with actions rejects orphan",
			managed:    true,
			bootstrap:  true,
			configured: true,
			wantReject: true,
		},
		{
			name: "Initialize ignores unrelated diagnostic",
		},
		{
			name:      "Bootstrap ignores unrelated diagnostic",
			bootstrap: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			store := newPortworxDiagStartupStore(t, tt.managed)

			if tt.configured {
				configStore := &actions.Store{
					Client: store.Client,
				}
				action := actions.Action{
					Name:    "collect-diags",
					Enabled: true,
					Match: actions.Match{
						AlertNames: []string{"TestAlert"},
					},
					Type:    actions.TypeCRD,
					Scope:   actions.ScopeCluster,
					Timeout: 20 * time.Minute,
					CRD: &actions.CRDAction{
						APIVersion: "portworx.io/v1",
						Kind:       "PortworxDiag",
						Namespace:  "portworx",
						Template: map[string]interface{}{
							"spec": map[string]interface{}{
								"portworx": map[string]interface{}{
									"podDiags": true,
								},
							},
						},
						Completion: actions.CRDCompletion{
							Field:         "status.phase",
							SuccessValues: []string{"Completed"},
						},
					},
				}
				if err := configStore.Apply(ctx, action); err != nil {
					t.Fatal(err)
				}
			}

			var err error
			if tt.bootstrap {
				err = store.Bootstrap(ctx)
			} else {
				err = store.Initialize(ctx)
			}

			if tt.wantReject {
				if !errors.Is(err, ErrRecoveryRequired) {
					t.Fatalf(
						"expected ErrRecoveryRequired, got %v",
						err,
					)
				}
			} else if err != nil {
				t.Fatalf("unexpected startup error: %v", err)
			}

			cm := &corev1.ConfigMap{}
			getErr := store.Client.Get(ctx, store.key(), cm)

			if tt.wantReject || tt.bootstrap {
				if !apierrors.IsNotFound(getErr) {
					t.Fatalf(
						"unexpected admission ConfigMap after startup: %v",
						getErr,
					)
				}
			} else if getErr != nil {
				t.Fatalf(
					"Initialize should create admission ConfigMap: %v",
					getErr,
				)
			}
		})
	}
}
