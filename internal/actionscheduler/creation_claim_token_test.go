package actionscheduler

import (
	"context"
	"fmt"
	"sync"
	"testing"
)

func TestClaimCreationWithTokenExclusive(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	request := Admission{
		Namespace: "test",
		Name:      "collect-diags-token",
		UID:       "uid-token",
		Scope:     ScopeCluster,
	}

	if err := store.AcquireCreation(ctx, request); err != nil {
		t.Fatal(err)
	}

	const contenders = 20

	type result struct {
		token   string
		claimed bool
		err     error
	}

	results := make(chan result, contenders)
	var wg sync.WaitGroup

	for i := 0; i < contenders; i++ {
		wg.Add(1)

		go func(i int) {
			defer wg.Done()

			token := fmt.Sprintf("attempt-%d", i)

			claimed, err := store.ClaimCreationWithToken(
				ctx, request, token,
			)

			results <- result{
				token:   token,
				claimed: claimed,
				err:     err,
			}
		}(i)
	}

	wg.Wait()
	close(results)

	winners := 0
	winnerToken := ""

	for result := range results {
		if result.err != nil {
			t.Fatal(result.err)
		}

		if result.claimed {
			winners++
			winnerToken = result.token
		}
	}

	if winners != 1 {
		t.Fatalf("expected one claimant, got %d", winners)
	}

	state, err := store.GetState(ctx)
	if err != nil {
		t.Fatal(err)
	}

	key := CreationKey(request)

	if state.Creation[key] != CreationCreating {
		t.Fatal("creation phase was not persisted")
	}

	if state.CreationClaims[key] != winnerToken {
		t.Fatal("persisted claim token does not match winner")
	}
}

func TestClaimCreationWithTokenNoDuplicateClaim(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	request := Admission{
		Namespace: "test",
		Name:      "collect-diags-once",
		UID:       "uid-once",
		Scope:     ScopeCluster,
	}

	if err := store.AcquireCreation(ctx, request); err != nil {
		t.Fatal(err)
	}

	claimed, err := store.ClaimCreationWithToken(
		ctx, request, "attempt-first",
	)
	if err != nil || !claimed {
		t.Fatalf("initial claim failed: %t %v", claimed, err)
	}

	for _, token := range []string{
		"attempt-first",
		"attempt-second",
	} {
		claimed, err := store.ClaimCreationWithToken(
			ctx, request, token,
		)
		if err != nil {
			t.Fatal(err)
		}
		if claimed {
			t.Fatal("duplicate creation claim granted")
		}
	}

	state, err := store.GetState(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if state.CreationClaims[CreationKey(request)] != "attempt-first" {
		t.Fatal("original claim ownership was overwritten")
	}
}

func TestClaimCreationWithTokenRejectsInvalidToken(t *testing.T) {
	store := newTestStore(t)

	request := Admission{
		Namespace: "test",
		Name:      "collect-diags",
		UID:       "uid-invalid",
		Scope:     ScopeCluster,
	}

	claimed, err := store.ClaimCreationWithToken(
		context.Background(),
		request,
		"",
	)

	if err == nil || claimed {
		t.Fatal("empty claim token was accepted")
	}
}
