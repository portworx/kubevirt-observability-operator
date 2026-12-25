package controllers

import (
	"encoding/json"
	"fmt"

	actionsv1alpha1 "github.com/portworx/kubevirt-observability-operator/api/v1alpha1"
	"github.com/portworx/kubevirt-observability-operator/internal/actions"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

const (
	crdActionNamespaceAnnotation = "kubevirt-observability.io/action-request-namespace"
	crdActionNameAnnotation      = "kubevirt-observability.io/action-request-name"
	crdActionUIDAnnotation       = "kubevirt-observability.io/action-request-uid"
)

// buildActionCRD constructs a CRD resource without creating it.
// KVO controls the resource identity, not the user-provided template.
func buildActionCRD(
	ar *actionsv1alpha1.ActionRequest,
) (*unstructured.Unstructured, error) {
	if ar == nil || ar.Spec.Execution.CRD == nil {
		return nil, fmt.Errorf("CRD execution configuration is missing")
	}

	spec := ar.Spec.Execution.CRD

	if spec.APIVersion == "" || spec.Kind == "" || spec.Namespace == "" {
		return nil, fmt.Errorf("CRD apiVersion, kind and namespace are required")
	}

	if ar.Namespace == "" || ar.Name == "" || ar.UID == "" {
		return nil, fmt.Errorf("ActionRequest identity is incomplete")
	}

	if len(spec.Template.Raw) == 0 {
		return nil, fmt.Errorf("CRD template is empty")
	}

	var template map[string]interface{}

	if err := json.Unmarshal(spec.Template.Raw, &template); err != nil {
		return nil, fmt.Errorf("decode CRD template: %w", err)
	}

	if template == nil {
		return nil, fmt.Errorf("CRD template must be an object")
	}

	// Templates may contain spec and non-identity metadata only.
	// KVO must never create a resource with a prepopulated status.
	if _, exists := template["status"]; exists {
		return nil, fmt.Errorf("CRD template must not contain status")
	}

	if _, exists := template["apiVersion"]; exists {
		return nil, fmt.Errorf("CRD template must not contain apiVersion")
	}

	if _, exists := template["kind"]; exists {
		return nil, fmt.Errorf("CRD template must not contain kind")
	}

	if _, exists := template["metadata"]; exists {
		return nil, fmt.Errorf("CRD template must not contain metadata")
	}

	if _, exists := template["spec"]; !exists {
		return nil, fmt.Errorf("CRD template must contain spec")
	}

	obj := &unstructured.Unstructured{
		Object: template,
	}

	obj.SetAPIVersion(spec.APIVersion)
	obj.SetKind(spec.Kind)
	obj.SetNamespace(spec.Namespace)
	obj.SetName(actions.CRDName(
		ar.Namespace,
		ar.Name,
		string(ar.UID),
	))

	obj.SetAnnotations(map[string]string{
		crdActionNamespaceAnnotation: ar.Namespace,
		crdActionNameAnnotation:      ar.Name,
		crdActionUIDAnnotation:       string(ar.UID),
	})

	obj.SetLabels(map[string]string{
		"app.kubernetes.io/managed-by": "kubevirt-observability-operator",
	})

	return obj, nil
}
