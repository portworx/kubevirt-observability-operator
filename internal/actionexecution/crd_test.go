package actionexecution

import (
	"testing"

	actionsv1alpha1 "github.com/portworx/kubevirt-observability-operator/api/v1alpha1"
	"github.com/portworx/kubevirt-observability-operator/internal/actions"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
)

func TestVerifyCRDIdentity(t *testing.T) {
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
				},
			},
		},
	}

	obj := &unstructured.Unstructured{}
	obj.SetAPIVersion("portworx.io/v1")
	obj.SetKind("PortworxDiag")
	obj.SetNamespace("portworx")
	obj.SetName(actions.CRDName(ar.Namespace, ar.Name, string(ar.UID)))
	obj.SetAnnotations(map[string]string{
		ActionNamespaceAnnotation: ar.Namespace,
		ActionNameAnnotation:      ar.Name,
		ActionUIDAnnotation:       string(ar.UID),
	})

	if err := VerifyCRDIdentity(ar, obj); err != nil {
		t.Fatalf("expected valid identity: %v", err)
	}

	t.Run("wrong UID", func(t *testing.T) {
		changed := obj.DeepCopy()
		annotations := changed.GetAnnotations()
		annotations[ActionUIDAnnotation] = "wrong-uid"
		changed.SetAnnotations(annotations)

		if err := VerifyCRDIdentity(ar, changed); err == nil {
			t.Fatal("expected UID mismatch rejection")
		}
	})

	t.Run("wrong namespace", func(t *testing.T) {
		changed := obj.DeepCopy()
		changed.SetNamespace("other")

		if err := VerifyCRDIdentity(ar, changed); err == nil {
			t.Fatal("expected namespace mismatch rejection")
		}
	})
}
