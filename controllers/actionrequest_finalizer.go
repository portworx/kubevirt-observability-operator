package controllers

import (
	"fmt"

	actionsv1alpha1 "github.com/portworx/kubevirt-observability-operator/api/v1alpha1"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

const actionRequestFinalizer = "kubevirt-observability.io/action-execution"

// ensureActionRequestFinalizer adds the execution finalizer to an
// ActionRequest before any external execution resource is created.
func ensureActionRequestFinalizer(
	ar *actionsv1alpha1.ActionRequest,
) (bool, error) {
	if ar == nil {
		return false, fmt.Errorf("ActionRequest is nil")
	}

	if ar.DeletionTimestamp != nil {
		return false, fmt.Errorf(
			"cannot add finalizer to deleting ActionRequest",
		)
	}

	if controllerutil.ContainsFinalizer(ar, actionRequestFinalizer) {
		return false, nil
	}

	controllerutil.AddFinalizer(ar, actionRequestFinalizer)
	return true, nil
}
