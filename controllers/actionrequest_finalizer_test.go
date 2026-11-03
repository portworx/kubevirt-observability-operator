package controllers

import (
	"testing"

	actionsv1alpha1 "github.com/portworx/kubevirt-observability-operator/api/v1alpha1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

func TestEnsureActionRequestFinalizer(t *testing.T) {
	ar := &actionsv1alpha1.ActionRequest{}

	added, err := ensureActionRequestFinalizer(ar)
	if err != nil || !added {
		t.Fatalf("expected finalizer addition: added=%t err=%v", added, err)
	}

	if !controllerutil.ContainsFinalizer(ar, actionRequestFinalizer) {
		t.Fatal("finalizer was not added")
	}

	added, err = ensureActionRequestFinalizer(ar)
	if err != nil || added {
		t.Fatalf("expected idempotent finalizer: added=%t err=%v", added, err)
	}
}

func TestEnsureActionRequestFinalizerRejectsDeletion(t *testing.T) {
	now := metav1.Now()

	ar := &actionsv1alpha1.ActionRequest{
		ObjectMeta: metav1.ObjectMeta{
			DeletionTimestamp: &now,
		},
	}

	added, err := ensureActionRequestFinalizer(ar)
	if err == nil || added {
		t.Fatalf(
			"expected deletion rejection: added=%t err=%v",
			added, err,
		)
	}
}
