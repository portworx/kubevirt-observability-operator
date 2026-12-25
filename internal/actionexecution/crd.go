package actionexecution

import (
	"fmt"

	actionsv1alpha1 "github.com/portworx/kubevirt-observability-operator/api/v1alpha1"
	"github.com/portworx/kubevirt-observability-operator/internal/actions"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

const (
	ActionNamespaceAnnotation = "kubevirt-observability.io/action-request-namespace"
	ActionNameAnnotation      = "kubevirt-observability.io/action-request-name"
	ActionUIDAnnotation       = "kubevirt-observability.io/action-request-uid"
)

// VerifyCRDIdentity ensures that a CRD execution resource belongs
// to the exact ActionRequest that created it.
func VerifyCRDIdentity(
	ar *actionsv1alpha1.ActionRequest,
	obj *unstructured.Unstructured,
) error {
	if ar == nil || obj == nil || ar.Spec.Execution.CRD == nil {
		return fmt.Errorf("ActionRequest or CRD execution is missing")
	}

	spec := ar.Spec.Execution.CRD

	expectedName := actions.CRDName(
		ar.Namespace,
		ar.Name,
		string(ar.UID),
	)

	if obj.GetAPIVersion() != spec.APIVersion ||
		obj.GetKind() != spec.Kind ||
		obj.GetNamespace() != spec.Namespace ||
		obj.GetName() != expectedName {
		return fmt.Errorf("CRD execution resource identity mismatch")
	}

	annotations := obj.GetAnnotations()

	if annotations[ActionNamespaceAnnotation] != ar.Namespace ||
		annotations[ActionNameAnnotation] != ar.Name ||
		annotations[ActionUIDAnnotation] != string(ar.UID) {
		return fmt.Errorf("CRD execution ActionRequest identity mismatch")
	}

	return nil
}
