package actionexecution

import (
	"fmt"
	"strings"

	actionsv1alpha1 "github.com/portworx/kubevirt-observability-operator/api/v1alpha1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

type State string

const (
	Pending   State = "Pending"
	Succeeded State = "Succeeded"
	Failed    State = "Failed"
)

// EvaluateCRD checks whether the execution resource has reached
// a configured terminal state.
func EvaluateCRD(
	obj *unstructured.Unstructured,
	spec *actionsv1alpha1.CRDExecutionSpec,
) (State, error) {
	if obj == nil || spec == nil {
		return Pending, fmt.Errorf("CRD object or execution spec is missing")
	}

	if obj.GetDeletionTimestamp() != nil {
		return Pending, fmt.Errorf("CRD execution resource is being deleted")
	}

	observed, found, err := unstructured.NestedInt64(
		obj.Object,
		"status",
		"observedGeneration",
	)
	if err != nil {
		return Pending, fmt.Errorf("read observedGeneration: %w", err)
	}

	// PortworxDiag requires current observedGeneration.
	if obj.GetAPIVersion() == "portworx.io/v1" &&
		obj.GetKind() == "PortworxDiag" {
		if !found ||
			obj.GetGeneration() <= 0 ||
			observed < obj.GetGeneration() {
			return Pending, nil
		}
	} else if found && observed < obj.GetGeneration() {
		return Pending, nil
	}

	if spec.Completion.Field == "" {
		return Pending, fmt.Errorf("CRD completion field is empty")
	}

	value, found, err := unstructured.NestedString(
		obj.Object,
		strings.Split(spec.Completion.Field, ".")...,
	)
	if err != nil {
		return Pending, fmt.Errorf("read CRD completion field: %w", err)
	}

	if !found {
		return Pending, nil
	}

	for _, success := range spec.Completion.SuccessValues {
		if value == success {
			return Succeeded, nil
		}
	}

	for _, failure := range spec.Completion.FailureValues {
		if value == failure {
			return Failed, nil
		}
	}

	return Pending, nil
}
