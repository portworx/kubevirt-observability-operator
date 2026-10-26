package controllers

import (
	"fmt"
	"strings"

	actionsv1alpha1 "github.com/portworx/kubevirt-observability-operator/api/v1alpha1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

type crdExecutionState string

const (
	crdPending   crdExecutionState = "Pending"
	crdSucceeded crdExecutionState = "Succeeded"
	crdFailed    crdExecutionState = "Failed"
)

func evaluateCRDExecution(
	obj *unstructured.Unstructured,
	spec *actionsv1alpha1.CRDExecutionSpec,
) (crdExecutionState, error) {
	if obj == nil || spec == nil {
		return crdPending, fmt.Errorf("CRD object or execution spec is missing")
	}

	if obj.GetDeletionTimestamp() != nil {
		return crdPending, fmt.Errorf("CRD execution resource is being deleted")
	}

	// Ignore stale completion information after spec updates.
	observed, found, err := unstructured.NestedInt64(
		obj.Object,
		"status",
		"observedGeneration",
	)
	if err != nil {
		return crdPending, fmt.Errorf("read observedGeneration: %w", err)
	}

	// PortworxDiag reports observedGeneration. Never accept terminal
	// status until the controller has observed the current generation.
	if obj.GetAPIVersion() == "portworx.io/v1" &&
		obj.GetKind() == "PortworxDiag" {
		if !found || observed < obj.GetGeneration() ||
			obj.GetGeneration() <= 0 {
			return crdPending, nil
		}
	} else if found && observed < obj.GetGeneration() {
		return crdPending, nil
	}

	field := spec.Completion.Field
	if field == "" {
		return crdPending, fmt.Errorf("CRD completion field is empty")
	}

	value, found, err := unstructured.NestedString(
		obj.Object,
		splitCRDField(field)...,
	)
	if err != nil {
		return crdPending, fmt.Errorf("read CRD completion field: %w", err)
	}
	if !found {
		return crdPending, nil
	}

	for _, success := range spec.Completion.SuccessValues {
		if value == success {
			return crdSucceeded, nil
		}
	}

	for _, failure := range spec.Completion.FailureValues {
		if value == failure {
			return crdFailed, nil
		}
	}

	return crdPending, nil
}

func splitCRDField(field string) []string {
	return strings.Split(field, ".")
}
