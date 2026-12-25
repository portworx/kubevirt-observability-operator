package actionscheduler

import (
	"context"
	"errors"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
)

func TestAcquireCreationPersistsReservation(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	request := Admission{
		Namespace: "test",
		Name:      "collect-diags",
		UID:       "uid-123",
		Scope:     ScopeCluster,
	}

	if err := store.AcquireCreation(ctx, request); err != nil {
		t.Fatal(err)
	}

	state, err := store.GetState(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if len(state.Active) != 1 || state.Active[0] != request {
		t.Fatalf("unexpected admission state: %+v", state.Active)
	}

	if state.Creation[CreationKey(request)] != CreationReserved {
		t.Fatalf("creation phase not persisted: %+v", state.Creation)
	}
}

func TestAcquireCreationIdempotent(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	request := Admission{
		Namespace: "test",
		Name:      "collect-diags",
		UID:       "uid-123",
		Scope:     ScopeCluster,
	}

	if err := store.AcquireCreation(ctx, request); err != nil {
		t.Fatal(err)
	}

	if err := store.AcquireCreation(ctx, request); err != nil {
		t.Fatal(err)
	}

	state, err := store.GetState(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if len(state.Active) != 1 {
		t.Fatalf("duplicate admission created: %+v", state.Active)
	}

	if state.Creation[CreationKey(request)] != CreationReserved {
		t.Fatal("idempotent acquisition changed creation phase")
	}
}

func TestAcquireCreationRejectsConflictingClusterAction(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	first := Admission{
		Namespace: "test",
		Name:      "cluster-a",
		UID:       "uid-a",
		Scope:     ScopeCluster,
	}

	second := Admission{
		Namespace: "test",
		Name:      "cluster-b",
		UID:       "uid-b",
		Scope:     ScopeCluster,
	}

	if err := store.AcquireCreation(ctx, first); err != nil {
		t.Fatal(err)
	}

	if err := store.AcquireCreation(ctx, second); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected admission conflict, got %v", err)
	}

	state, err := store.GetState(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if len(state.Active) != 1 || state.Active[0] != first {
		t.Fatalf("unexpected admissions after conflict: %+v", state.Active)
	}

	if _, exists := state.Creation[CreationKey(second)]; exists {
		t.Fatal("conflicting action received creation metadata")
	}
}

func TestAcquireCreationRejectsLegacyReservation(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	request := Admission{
		Namespace: "test",
		Name:      "legacy-action",
		UID:       "uid-legacy",
		Scope:     ScopeCluster,
	}

	if err := store.Acquire(ctx, request); err != nil {
		t.Fatal(err)
	}

	err := store.AcquireCreation(ctx, request)
	if err == nil || !strings.Contains(err.Error(), "no creation metadata") {
		t.Fatalf("expected legacy reservation rejection, got %v", err)
	}

	state, err := store.GetState(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if len(state.Active) != 1 {
		t.Fatal("legacy admission was unexpectedly modified")
	}

	if len(state.Creation) != 0 {
		t.Fatal("legacy reservation was silently upgraded")
	}
}

func TestAcquireCreationPreservesPhaseAcrossRestart(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	request := Admission{
		Namespace: "test",
		Name:      "collect-diags",
		UID:       "uid-restart",
		Scope:     ScopeCluster,
	}

	if err := store.AcquireCreation(ctx, request); err != nil {
		t.Fatal(err)
	}

	if err := store.TransitionCreation(
		ctx,
		request,
		CreationReserved,
		CreationCreating,
	); err != nil {
		t.Fatal(err)
	}

	restarted := &Store{
		Client:    store.Client,
		Namespace: store.Namespace,
		Name:      store.Name,
	}

	if err := restarted.AcquireCreation(ctx, request); err != nil {
		t.Fatal(err)
	}

	state, err := restarted.GetState(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if state.Creation[CreationKey(request)] != CreationCreating {
		t.Fatal("restart reset persisted creation phase")
	}
}

func TestAcquireCreationRejectsInvalidIdentity(t *testing.T) {
	store := newTestStore(t)

	if err := store.AcquireCreation(
		context.Background(),
		Admission{},
	); err == nil {
		t.Fatal("expected invalid identity rejection")
	}
}

func TestAcquireCreationFailsClosedWithoutStore(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	request := Admission{
		Namespace: "test",
		Name:      "collect-diags",
		UID:       "uid-missing",
		Scope:     ScopeCluster,
	}

	// Remove the admission ConfigMap to simulate lost state.
	cm := &corev1.ConfigMap{}
	if err := store.Client.Get(ctx, store.key(), cm); err != nil {
		t.Fatal(err)
	}
	if err := store.Client.Delete(ctx, cm); err != nil {
		t.Fatal(err)
	}

	err := store.AcquireCreation(ctx, request)
	if !errors.Is(err, ErrStoreNotInitialized) {
		t.Fatalf("expected ErrStoreNotInitialized, got %v", err)
	}
}
