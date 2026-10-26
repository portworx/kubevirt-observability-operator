package controllers

import (
	actionsv1alpha1 "github.com/portworx/kubevirt-observability-operator/api/v1alpha1"
	"github.com/portworx/kubevirt-observability-operator/internal/actionexecution"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

type crdExecutionState = actionexecution.State

const (
	crdPending   = actionexecution.Pending
	crdSucceeded = actionexecution.Succeeded
	crdFailed    = actionexecution.Failed
)

// evaluateCRDExecution delegates to the shared evaluator.
// Controllers and admission release must use identical completion rules.
func evaluateCRDExecution(
	obj *unstructured.Unstructured,
	spec *actionsv1alpha1.CRDExecutionSpec,
) (crdExecutionState, error) {
	return actionexecution.EvaluateCRD(obj, spec)
}
