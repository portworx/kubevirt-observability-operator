package actionscheduler

import (
	"context"
	"fmt"

	"github.com/portworx/kubevirt-observability-operator/internal/actionexecution"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
)

var portworxDiagGVK = schema.GroupVersionKind{
	Group:   "portworx.io",
	Version: "v1",
	Kind:    "PortworxDiag",
}

func (s *Store) checkPortworxDiagHistory(ctx context.Context) error {
	if s == nil || s.APIReader == nil {
		return fmt.Errorf(
			"PortworxDiag history requires an uncached APIReader",
		)
	}

	// Read the CRD directly. Do not infer API absence from
	// errors returned by listing PortworxDiag resources.
	crd := &unstructured.Unstructured{}
	crd.SetAPIVersion("apiextensions.k8s.io/v1")
	crd.SetKind("CustomResourceDefinition")

	err := s.APIReader.Get(
		ctx,
		types.NamespacedName{
			Name: "portworxdiags.portworx.io",
		},
		crd,
	)
	if apierrors.IsNotFound(err) {
		// Confirmed CRD absence. Other execution-history
		// checks remain responsible for their own resources.
		return nil
	}
	if err != nil {
		return fmt.Errorf("get PortworxDiag CRD: %w", err)
	}

	if crd.GetDeletionTimestamp() != nil {
		return fmt.Errorf("PortworxDiag CRD is being deleted")
	}

	group, _, err := unstructured.NestedString(
		crd.Object, "spec", "group",
	)
	if err != nil || group != "portworx.io" {
		return fmt.Errorf("unexpected PortworxDiag CRD group")
	}

	scope, _, err := unstructured.NestedString(
		crd.Object, "spec", "scope",
	)
	if err != nil || scope != "Namespaced" {
		return fmt.Errorf("unexpected PortworxDiag CRD scope")
	}

	versions, found, err := unstructured.NestedSlice(
		crd.Object, "spec", "versions",
	)
	if err != nil || !found {
		return fmt.Errorf("cannot inspect PortworxDiag CRD versions: %v", err)
	}

	servedV1 := false
	for _, entry := range versions {
		version, ok := entry.(map[string]interface{})
		if !ok {
			return fmt.Errorf("invalid PortworxDiag CRD version")
		}
		if version["name"] == "v1" && version["served"] == true {
			servedV1 = true
		}
	}
	if !servedV1 {
		return fmt.Errorf("PortworxDiag CRD does not serve v1")
	}

	conditions, found, err := unstructured.NestedSlice(
		crd.Object, "status", "conditions",
	)
	if err != nil || !found {
		return fmt.Errorf("PortworxDiag CRD has no status conditions")
	}

	established := false
	for _, entry := range conditions {
		condition, ok := entry.(map[string]interface{})
		if !ok {
			return fmt.Errorf("invalid PortworxDiag CRD condition")
		}
		if condition["type"] == "Established" &&
			condition["status"] == "True" {
			established = true
		}
	}
	if !established {
		return fmt.Errorf("PortworxDiag CRD is not Established")
	}

	list := &unstructured.UnstructuredList{}
	list.SetGroupVersionKind(
		portworxDiagGVK.GroupVersion().
			WithKind("PortworxDiagList"),
	)

	if err := s.APIReader.List(ctx, list); err != nil {
		return fmt.Errorf(
			"list PortworxDiag execution history: %w", err,
		)
	}

	for i := range list.Items {
		obj := &list.Items[i]
		annotations := obj.GetAnnotations()
		labels := obj.GetLabels()

		managedByKVO :=
			labels["app.kubernetes.io/managed-by"] ==
				"kubevirt-observability-operator"

		hasKVOIdentity :=
			annotations[actionexecution.ActionNamespaceAnnotation] != "" ||
				annotations[actionexecution.ActionNameAnnotation] != "" ||
				annotations[actionexecution.ActionUIDAnnotation] != ""

		if !managedByKVO && !hasKVOIdentity {
			continue
		}

		return fmt.Errorf(
			"%w: existing or partially identified KVO PortworxDiag %s/%s",
			ErrRecoveryRequired,
			obj.GetNamespace(),
			obj.GetName(),
		)
	}

	return nil
}
