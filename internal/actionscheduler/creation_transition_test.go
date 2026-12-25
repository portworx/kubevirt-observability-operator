package actionscheduler

import (
	"context"
	"strings"
	"testing"
)

func TestTransitionCreation(t *testing.T) {
	ctx := context.Background()

	request := Admission{
		Namespace: "test",
		Name:      "collect-diags",
		UID:       "uid-123",
		Scope:     ScopeCluster,
	}

	store := newTestStore(t)

	// Establish an exact admission reservation.
	if err := store.Acquire(ctx, request); err != nil {
		t.Fatal(err)
	}

	// Existing reservations have no creation metadata.
	err := store.TransitionCreation(
		ctx, request, CreationReserved, CreationCreating,
	)
	if err == nil || !strings.Contains(err.Error(), "metadata missing") {
		t.Fatalf("expected missing metadata error, got %v", err)
	}

	// This test deliberately does not fabricate metadata by
	// bypassing the scheduler. Metadata initialization will be
	// implemented as a separate atomic operation.
}

func TestTransitionCreationRejectsInvalidIdentity(t *testing.T) {
	store := newTestStore(t)

	err := store.TransitionCreation(
		context.Background(),
		Admission{},
		CreationReserved,
		CreationCreating,
	)

	if err == nil {
		t.Fatal("expected invalid identity rejection")
	}
}

func TestTransitionCreationRejectsInvalidTransition(t *testing.T) {
	store := newTestStore(t)

	err := store.TransitionCreation(
		context.Background(),
		Admission{
			Namespace: "test",
			Name:      "collect-diags",
			UID:       "uid-123",
			Scope:     ScopeCluster,
		},
		CreationRejected,
		CreationCreating,
	)

	if err == nil {
		t.Fatal("expected invalid transition rejection")
	}
}
