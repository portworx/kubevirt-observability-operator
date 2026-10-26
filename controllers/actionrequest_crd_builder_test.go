package controllers

import (
	"testing"

	actionsv1alpha1 "github.com/portworx/kubevirt-observability-operator/api/v1alpha1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
)

func TestBuildActionCRD(t *testing.T) {
	ar := &actionsv1alpha1.ActionRequest{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: "test-vm",
			Name:      "collect-portworx-diags",
			UID:       types.UID("uid-123"),
		},
		Spec: actionsv1alpha1.ActionRequestSpec{
			Execution: actionsv1alpha1.ActionExecutionSpec{
				Type: actionsv1alpha1.ActionTypeCRD,
				CRD: &actionsv1alpha1.CRDExecutionSpec{
					APIVersion: "portworx.io/v1",
					Kind:       "PortworxDiag",
					Namespace:  "portworx",
					Template: runtime.RawExtension{
						Raw: []byte(`{
"spec": {
"portworx": {
"podDiags": true,
"nodes": {"all": true}
}
}
}`),
					},
				},
			},
		},
	}

	obj, err := buildActionCRD(ar)
	if err != nil {
		t.Fatal(err)
	}

	if obj.GetNamespace() != "portworx" {
		t.Fatalf("unexpected namespace: %s", obj.GetNamespace())
	}

	if obj.GetName() == "" {
		t.Fatal("expected deterministic resource name")
	}

	if obj.GetAnnotations()[crdActionUIDAnnotation] != "uid-123" {
		t.Fatal("missing ActionRequest UID annotation")
	}

	if obj.GetAPIVersion() != "portworx.io/v1" {
		t.Fatal("unexpected apiVersion")
	}

	if obj.GetKind() != "PortworxDiag" {
		t.Fatal("unexpected kind")
	}
}

func TestBuildActionCRDRejectsUnsafeTemplate(t *testing.T) {
	tests := []struct {
		name     string
		template string
	}{
		{
			name:     "prepopulated status",
			template: `{"spec":{},"status":{"phase":"Completed"}}`,
		},
		{
			name:     "user metadata",
			template: `{"metadata":{"name":"other"},"spec":{}}`,
		},
		{
			name:     "missing spec",
			template: `{}`,
		},
		{
			name:     "null template",
			template: `null`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ar := &actionsv1alpha1.ActionRequest{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "collect-diags",
					Namespace: "test",
					UID:       types.UID("uid-123"),
				},
				Spec: actionsv1alpha1.ActionRequestSpec{
					Execution: actionsv1alpha1.ActionExecutionSpec{
						Type: actionsv1alpha1.ActionTypeCRD,
						CRD: &actionsv1alpha1.CRDExecutionSpec{
							APIVersion: "portworx.io/v1",
							Kind:       "PortworxDiag",
							Namespace:  "portworx",
							Template: runtime.RawExtension{
								Raw: []byte(tt.template),
							},
						},
					},
				},
			}

			if _, err := buildActionCRD(ar); err == nil {
				t.Fatal("expected unsafe template rejection")
			}
		})
	}
}
