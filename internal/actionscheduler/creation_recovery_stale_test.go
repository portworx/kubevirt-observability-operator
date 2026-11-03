package actionscheduler

import (
	"context"
	"strings"
	"testing"
)

func TestRecoveryRejectsStaleCreationTransition(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	request := Admission{
		Namespace: "test",
		Name:      "collect-diags-stale",
		UID:       "uid-stale",
		Scope:     ScopeCluster,
	}

	if err := store.AcquireCreation(ctx, request); err != nil {
		t.Fatal(err)
	}

	if err := store.TransitionCreation(
		ctx, request,
		CreationReserved,
		CreationCreating,
	); err != nil {
		t.Fatal(err)
	}

	// Another reconciler has already advanced the execution.
	if err := store.TransitionCreation(
		ctx, request,
		CreationCreating,
		CreationRunning,
	); err != nil {
		t.Fatal(err)
	}

	// A stale recovery attempt must not overwrite Running.
	err := store.TransitionCreation(
		ctx, request,
		CreationCreating,
		CreationRejected,
	)

	if err == nil || !strings.Contains(err.Error(), "phase mismatch") {
		t.Fatalf("expected stale transition rejection, got %v", err)
	}

	state, err := store.GetState(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if state.Creation[CreationKey(request)] != CreationRunning {
		t.Fatal("stale transition overwrote durable Running state")
	}

	if len(state.Active) != 1 || state.Active[0] != request {
		t.Fatal("stale transition modified admission reservation")
	}
}
