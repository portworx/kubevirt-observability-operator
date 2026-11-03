package controllers

import (
	"context"
	"testing"

	actionsv1alpha1 "github.com/portworx/kubevirt-observability-operator/api/v1alpha1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// persistCRDTestFinalizer simulates the initial reconciliation that
// persists deletion protection before CRD execution begins.
func persistCRDTestFinalizer(
	t *testing.T,
	ctx context.Context,
	k8sClient client.Client,
	ar *actionsv1alpha1.ActionRequest,
) {
	t.Helper()

	key := types.NamespacedName{
		Namespace: ar.Namespace,
		Name:      ar.Name,
	}

	current := &actionsv1alpha1.ActionRequest{}
	if err := k8sClient.Get(ctx, key, current); err != nil {
		t.Fatal(err)
	}

	if !containsCRDTestFinalizer(current.Finalizers) {
		base := current.DeepCopy()

		current.Finalizers = append(
			current.Finalizers,
			actionRequestFinalizer,
		)

		if err := k8sClient.Patch(
			ctx,
			current,
			client.MergeFrom(base),
		); err != nil {
			t.Fatal(err)
		}
	}

	// Refresh the caller's object so subsequent reconciliations use
	// the latest persisted resource version.
	if err := k8sClient.Get(ctx, key, ar); err != nil {
		t.Fatal(err)
	}
}

func containsCRDTestFinalizer(finalizers []string) bool {
	for _, finalizer := range finalizers {
		if finalizer == actionRequestFinalizer {
			return true
		}
	}
	return false
}
