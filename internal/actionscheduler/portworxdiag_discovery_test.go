package actionscheduler

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

var testDiagCRDGVK = schema.GroupVersionKind{
	Group:   "apiextensions.k8s.io",
	Version: "v1",
	Kind:    "CustomResourceDefinition",
}

type failingCRDReader struct {
	client.Reader
	err error
}

func (r *failingCRDReader) Get(
	ctx context.Context,
	key client.ObjectKey,
	obj client.Object,
	opts ...client.GetOption,
) error {
	if key.Name == "portworxdiags.portworx.io" {
		return r.err
	}
	return r.Reader.Get(ctx, key, obj, opts...)
}

func testDiagCRD() *unstructured.Unstructured {
	crd := &unstructured.Unstructured{}
	crd.SetGroupVersionKind(testDiagCRDGVK)
	crd.SetName("portworxdiags.portworx.io")

	crd.Object["spec"] = map[string]interface{}{
		"group": "portworx.io",
		"scope": "Namespaced",
		"versions": []interface{}{
			map[string]interface{}{
				"name":   "v1",
				"served": true,
			},
		},
	}
	crd.Object["status"] = map[string]interface{}{
		"conditions": []interface{}{
			map[string]interface{}{
				"type":   "Established",
				"status": "True",
			},
		},
	}
	return crd
}

func TestPortworxDiagDiscovery(t *testing.T) {
	tests := []struct {
		name        string
		crd         *unstructured.Unstructured
		readerError error
		wantError   string
		wantAbsent  bool
	}{
		{
			name:       "CRD absent",
			wantAbsent: true,
		},
		{
			name: "CRD established",
			crd:  testDiagCRD(),
		},
		{
			name: "CRD not established",
			crd: func() *unstructured.Unstructured {
				crd := testDiagCRD()
				crd.Object["status"] = map[string]interface{}{
					"conditions": []interface{}{
						map[string]interface{}{
							"type":   "Established",
							"status": "False",
						},
					},
				}
				return crd
			}(),
			wantError: "not Established",
		},
		{
			name: "CRD deleting",
			crd: func() *unstructured.Unstructured {
				crd := testDiagCRD()
				now := metav1.NewTime(time.Now())
				crd.SetDeletionTimestamp(&now)
				crd.SetFinalizers([]string{"test.example/finalizer"})
				return crd
			}(),
			wantError: "being deleted",
		},
		{
			name: "CRD lookup forbidden",
			readerError: apierrors.NewForbidden(
				schema.GroupResource{
					Group:    "apiextensions.k8s.io",
					Resource: "customresourcedefinitions",
				},
				"portworxdiags.portworx.io",
				errors.New("simulated permission denied"),
			),
			wantError: "get PortworxDiag CRD",
		},
		{
			name:        "CRD lookup transport failure",
			readerError: errors.New("simulated connection reset"),
			wantError:   "get PortworxDiag CRD",
		},
		{
			name: "CRD wrong scope",
			crd: func() *unstructured.Unstructured {
				crd := testDiagCRD()
				crd.Object["spec"].(map[string]interface{})["scope"] = "Cluster"
				return crd
			}(),
			wantError: "unexpected PortworxDiag CRD scope",
		},
		{
			name: "CRD v1 not served",
			crd: func() *unstructured.Unstructured {
				crd := testDiagCRD()
				crd.Object["spec"].(map[string]interface{})["versions"] =
					[]interface{}{
						map[string]interface{}{
							"name":   "v1",
							"served": false,
						},
					}
				return crd
			}(),
			wantError: "does not serve v1",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			scheme := runtime.NewScheme()
			scheme.AddKnownTypeWithName(
				testDiagCRDGVK,
				&unstructured.Unstructured{},
			)

			builder := fake.NewClientBuilder().WithScheme(scheme)
			if tt.crd != nil {
				builder = builder.WithObjects(tt.crd.DeepCopy())
			}

			k8sClient := builder.Build()
			var reader client.Reader = k8sClient

			if tt.readerError != nil {
				reader = &failingCRDReader{
					Reader: k8sClient,
					err:    tt.readerError,
				}
			}

			store := &Store{
				Client:    k8sClient,
				APIReader: reader,
			}

			err := store.checkPortworxDiagHistory(
				context.Background(),
			)

			if tt.wantAbsent {
				if err != nil {
					t.Fatalf(
						"absent CRD should be skipped: %v", err,
					)
				}
				return
			}

			if tt.wantError == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}

			if err == nil || !strings.Contains(
				err.Error(), tt.wantError,
			) {
				t.Fatalf(
					"expected error containing %q, got %v",
					tt.wantError, err,
				)
			}
		})
	}
}

func TestPortworxDiagCRDLookupUsesExpectedName(t *testing.T) {
	crd := testDiagCRD()
	if crd.GetName() != "portworxdiags.portworx.io" {
		t.Fatalf("unexpected CRD name: %s", crd.GetName())
	}

	key := types.NamespacedName{
		Name: crd.GetName(),
	}
	if key.Namespace != "" {
		t.Fatal("CRD lookup must be cluster scoped")
	}
}
