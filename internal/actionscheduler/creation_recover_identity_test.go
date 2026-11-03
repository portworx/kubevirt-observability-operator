package actionscheduler

import (
	"context"
	"strings"
	"testing"

	actionsv1alpha1 "github.com/portworx/kubevirt-observability-operator/api/v1alpha1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

func TestRecoverCreationRejectsWrongExecutionName(t *testing.T) {
	store := newTestStore(t)
	store.APIReader = store.Client

	ar := &actionsv1alpha1.ActionRequest{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: "test",
			Name:      "collect-diags",
			UID:       types.UID("uid-recovery"),
		},
		Spec: actionsv1alpha1.ActionRequestSpec{
			Scope: actionsv1alpha1.ActionScopeCluster,
			Execution: actionsv1alpha1.ActionExecutionSpec{
				Type: actionsv1alpha1.ActionTypeCRD,
				CRD: &actionsv1alpha1.CRDExecutionSpec{
					APIVersion: "portworx.io/v1",
					Kind:       "PortworxDiag",
					Namespace:  "portworx",
				},
			},
		},
	}

	request := Admission{
		Namespace: ar.Namespace,
		Name:      ar.Name,
		UID:       string(ar.UID),
		Scope:     ScopeCluster,
	}

	if err := store.AcquireCreation(
		context.Background(), request,
	); err != nil {
		t.Fatal(err)
	}

	if err := store.TransitionCreation(
		context.Background(),
		request,
		CreationReserved,
		CreationCreating,
	); err != nil {
		t.Fatal(err)
	}

	decision, err := store.RecoverCreation(
		context.Background(),
		ar,
		"incorrect-diagnostic-name",
	)

	if decision != RecoveryBlocked {
		t.Fatalf("expected blocked recovery, got %q", decision)
	}

	if err == nil || !strings.Contains(err.Error(), "name mismatch") {
		t.Fatalf("expected execution name mismatch, got %v", err)
	}

	state, err := store.GetState(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	if state.Creation[CreationKey(request)] != CreationCreating {
		t.Fatal("unsafe recovery modified durable creation state")
	}
}
