package controllers

import (
	"fmt"

	actionsv1alpha1 "github.com/portworx/kubevirt-observability-operator/api/v1alpha1"
	"github.com/portworx/kubevirt-observability-operator/internal/actions"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func verifyActionCRDIdentity(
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

	if annotations[crdActionNamespaceAnnotation] != ar.Namespace ||
		annotations[crdActionNameAnnotation] != ar.Name ||
		annotations[crdActionUIDAnnotation] != string(ar.UID) {
		return fmt.Errorf("CRD execution ActionRequest identity mismatch")
	}

	return nil
}
