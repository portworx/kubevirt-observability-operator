package actionscheduler

import (
	"context"
	"strings"
	"testing"
)

func TestRejectCreationWithMatchingToken(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	request := Admission{
		Namespace: "test",
		Name:      "collect-diags",
		UID:       "uid-reject",
		Scope:     ScopeCluster,
	}

	if err := store.AcquireCreation(ctx, request); err != nil {
		t.Fatal(err)
	}

	claimed, err := store.ClaimCreationWithToken(
		ctx, request, "attempt-owner",
	)
	if err != nil || !claimed {
		t.Fatalf("claim failed: %t %v", claimed, err)
	}

	if err := store.RejectCreation(
		ctx, request, "attempt-owner",
	); err != nil {
		t.Fatal(err)
	}

	state, err := store.GetState(ctx)
	if err != nil {
		t.Fatal(err)
	}

	key := CreationKey(request)

	if state.Creation[key] != CreationRejected {
		t.Fatal("rejection phase was not persisted")
	}

	if state.CreationClaims[key] != "attempt-owner" {
		t.Fatal("rejection lost claim ownership")
	}

	if len(state.Active) != 1 {
		t.Fatal("rejection released admission")
	}
}

func TestRejectCreationWrongToken(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	request := Admission{
		Namespace: "test",
		Name:      "collect-diags",
		UID:       "uid-wrong-token",
		Scope:     ScopeCluster,
	}

	if err := store.AcquireCreation(ctx, request); err != nil {
		t.Fatal(err)
	}

	claimed, err := store.ClaimCreationWithToken(
		ctx, request, "attempt-owner",
	)
	if err != nil || !claimed {
		t.Fatal("claim failed", err)
	}

	err = store.RejectCreation(
		ctx, request, "attempt-other",
	)

	if err == nil || !strings.Contains(err.Error(), "token mismatch") {
		t.Fatalf("expected token mismatch, got %v", err)
	}

	state, err := store.GetState(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if state.Creation[CreationKey(request)] != CreationCreating {
		t.Fatal("wrong token changed creation phase")
	}
}

func TestRejectCreationCannotOverwriteRunning(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	request := Admission{
		Namespace: "test",
		Name:      "collect-diags",
		UID:       "uid-running",
		Scope:     ScopeCluster,
	}

	if err := store.AcquireCreation(ctx, request); err != nil {
		t.Fatal(err)
	}

	claimed, err := store.ClaimCreationWithToken(
		ctx, request, "attempt-owner",
	)
	if err != nil || !claimed {
		t.Fatal("claim failed", err)
	}

	if err := store.TransitionCreation(
		ctx, request,
		CreationCreating,
		CreationRunning,
	); err != nil {
		t.Fatal(err)
	}

	if err := store.RejectCreation(
		ctx, request, "attempt-owner",
	); err == nil {
		t.Fatal("Running execution was incorrectly rejected")
	}

	state, err := store.GetState(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if state.Creation[CreationKey(request)] != CreationRunning {
		t.Fatal("Running phase was overwritten")
	}
}
