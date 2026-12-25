package actionscheduler

import (
	"context"
	"sync"
	"testing"
)

func TestClaimCreationExclusive(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	request := Admission{
		Namespace: "test",
		Name:      "collect-diags",
		UID:       "uid-claim",
		Scope:     ScopeCluster,
	}

	if err := store.AcquireCreation(ctx, request); err != nil {
		t.Fatal(err)
	}

	const contenders = 20

	var wg sync.WaitGroup
	results := make(chan bool, contenders)
	errs := make(chan error, contenders)

	for i := 0; i < contenders; i++ {
		wg.Add(1)

		go func() {
			defer wg.Done()

			claimed, err := store.ClaimCreation(ctx, request)
			results <- claimed
			errs <- err
		}()
	}

	wg.Wait()
	close(results)
	close(errs)

	winners := 0

	for claimed := range results {
		if claimed {
			winners++
		}
	}

	if winners != 1 {
		t.Fatalf("expected exactly one creation claimant, got %d", winners)
	}

	state, err := store.GetState(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if state.Creation[CreationKey(request)] != CreationCreating {
		t.Fatal("creation state was not persisted")
	}
}

func TestClaimCreationDoesNotRetryCreating(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	request := Admission{
		Namespace: "test",
		Name:      "collect-diags",
		UID:       "uid-no-retry",
		Scope:     ScopeCluster,
	}

	if err := store.AcquireCreation(ctx, request); err != nil {
		t.Fatal(err)
	}

	claimed, err := store.ClaimCreation(ctx, request)
	if err != nil || !claimed {
		t.Fatalf("first claim failed: claimed=%t err=%v", claimed, err)
	}

	claimed, err = store.ClaimCreation(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if claimed {
		t.Fatal("Creating state granted duplicate creation permission")
	}
}

func TestClaimCreationRejectsLegacyReservation(t *testing.T) {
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

	claimed, err := store.ClaimCreation(ctx, request)
	if err == nil || claimed {
		t.Fatalf(
			"legacy reservation unexpectedly claimed: %t %v",
			claimed, err,
		)
	}
}
