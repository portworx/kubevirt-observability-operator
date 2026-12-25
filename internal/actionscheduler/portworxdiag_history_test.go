package actionscheduler

import (
	"context"
	"errors"
	"testing"

	"github.com/portworx/kubevirt-observability-operator/internal/actionexecution"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

type forbiddenDiagReader struct {
	client.Reader
}

func (r *forbiddenDiagReader) List(
	ctx context.Context,
	list client.ObjectList,
	opts ...client.ListOption,
) error {
	if list.GetObjectKind().GroupVersionKind().Kind == "PortworxDiagList" {
		return apierrors.NewForbidden(
			schema.GroupResource{
				Group:    "portworx.io",
				Resource: "portworxdiags",
			},
			"",
			errors.New("simulated permission denied"),
		)
	}
	return r.Reader.List(ctx, list, opts...)
}

func TestPortworxDiagHistory(t *testing.T) {
	tests := []struct {
		name         string
		labels       map[string]string
		annotations  map[string]string
		forbidden    bool
		wantRecovery bool
	}{
		{
			name: "KVO managed diagnostic",
			labels: map[string]string{
				"app.kubernetes.io/managed-by": "kubevirt-observability-operator",
			},
			annotations: map[string]string{
				actionexecution.ActionNamespaceAnnotation: "test",
				actionexecution.ActionNameAnnotation:      "collect-diags",
				actionexecution.ActionUIDAnnotation:       "uid-123",
			},
			wantRecovery: true,
		},
		{
			name: "KVO label missing UID",
			labels: map[string]string{
				"app.kubernetes.io/managed-by": "kubevirt-observability-operator",
			},
			annotations: map[string]string{
				actionexecution.ActionNamespaceAnnotation: "test",
				actionexecution.ActionNameAnnotation:      "collect-diags",
			},
			wantRecovery: true,
		},
		{
			name: "KVO label only",
			labels: map[string]string{
				"app.kubernetes.io/managed-by": "kubevirt-observability-operator",
			},
			wantRecovery: true,
		},
		{
			name: "KVO annotation only",
			annotations: map[string]string{
				actionexecution.ActionUIDAnnotation: "uid-123",
			},
			wantRecovery: true,
		},
		{
			name: "unrelated diagnostic",
		},
		{
			name:      "forbidden diagnostic listing",
			forbidden: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			scheme := runtime.NewScheme()

			if err := corev1.AddToScheme(scheme); err != nil {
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

			diag := &unstructured.Unstructured{}
			diag.SetGroupVersionKind(gvk)
			diag.SetNamespace("portworx")
			diag.SetName("test-diagnostic")

			if tt.labels != nil {
				diag.SetLabels(tt.labels)
			}
			if tt.annotations != nil {
				diag.SetAnnotations(tt.annotations)
			}

			// Register and create an Established PortworxDiag CRD.
			crdGVK := schema.GroupVersionKind{
				Group:   "apiextensions.k8s.io",
				Version: "v1",
				Kind:    "CustomResourceDefinition",
			}

			scheme.AddKnownTypeWithName(
				crdGVK,
				&unstructured.Unstructured{},
			)

			crd := &unstructured.Unstructured{
				Object: map[string]interface{}{
					"apiVersion": "apiextensions.k8s.io/v1",
					"kind":       "CustomResourceDefinition",
					"metadata": map[string]interface{}{
						"name": "portworxdiags.portworx.io",
					},
					"spec": map[string]interface{}{
						"group": "portworx.io",
						"scope": "Namespaced",
						"versions": []interface{}{
							map[string]interface{}{
								"name":   "v1",
								"served": true,
							},
						},
					},
					"status": map[string]interface{}{
						"conditions": []interface{}{
							map[string]interface{}{
								"type":   "Established",
								"status": "True",
							},
						},
					},
				},
			}

			k8sClient := fake.NewClientBuilder().
				WithScheme(scheme).
				WithObjects(diag, crd).
				Build()

			var reader client.Reader = k8sClient
			if tt.forbidden {
				reader = &forbiddenDiagReader{
					Reader: k8sClient,
				}
			}

			store := &Store{
				Client:    k8sClient,
				APIReader: reader,
			}

			err := store.checkPortworxDiagHistory(ctx)

			if tt.wantRecovery {
				if !errors.Is(err, ErrRecoveryRequired) {
					t.Fatalf(
						"expected ErrRecoveryRequired, got %v",
						err,
					)
				}
				return
			}

			if tt.forbidden {
				if !apierrors.IsForbidden(err) {
					t.Fatalf(
						"expected Forbidden, got %v",
						err,
					)
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}
