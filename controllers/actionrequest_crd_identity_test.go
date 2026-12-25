package controllers

import (
	"testing"

	actionsv1alpha1 "github.com/portworx/kubevirt-observability-operator/api/v1alpha1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
)

func TestVerifyActionCRDIdentity(t *testing.T) {
	ar := newTestActionRequest()
	ar.Spec.Execution.Type = actionsv1alpha1.ActionTypeCRD
	ar.Spec.Execution.Job = nil
	ar.Spec.Execution.CRD = &actionsv1alpha1.CRDExecutionSpec{
		APIVersion: "portworx.io/v1",
		Kind:       "PortworxDiag",
		Namespace:  "portworx",
	}

	obj, err := buildActionCRDForIdentityTest(ar)
	if err != nil {
		t.Fatal(err)
	}

	if err := verifyActionCRDIdentity(ar, obj); err != nil {
		t.Fatalf("expected valid identity: %v", err)
	}

	t.Run("wrong UID", func(t *testing.T) {
		changed := obj.DeepCopy()
		annotations := changed.GetAnnotations()
		annotations[crdActionUIDAnnotation] = "wrong-uid"
		changed.SetAnnotations(annotations)

		if err := verifyActionCRDIdentity(ar, changed); err == nil {
			t.Fatal("expected UID mismatch rejection")
		}
	})

	t.Run("recreated ActionRequest", func(t *testing.T) {
		recreated := ar.DeepCopy()
		recreated.UID = types.UID("new-action-request-uid")

		if err := verifyActionCRDIdentity(recreated, obj); err == nil {
			t.Fatal("expected recreated ActionRequest rejection")
		}
	})

	t.Run("wrong namespace", func(t *testing.T) {
		changed := obj.DeepCopy()
		changed.SetNamespace("other-namespace")

		if err := verifyActionCRDIdentity(ar, changed); err == nil {
			t.Fatal("expected namespace mismatch rejection")
		}
	})
}

func buildActionCRDForIdentityTest(
	ar *actionsv1alpha1.ActionRequest,
) (*unstructured.Unstructured, error) {
	ar.Spec.Execution.CRD.Template.Raw = []byte(`{
"spec": {
"portworx": {
"podDiags": true
}
}
}`)

	return buildActionCRD(ar)
}
