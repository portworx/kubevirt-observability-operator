package actionscheduler

import (
	"context"
	"sync"
	"testing"
)

func TestCreationRecoveryRejectionRace(t *testing.T) {
	ctx := context.Background()

	for i := 0; i < 20; i++ {
		store := newTestStore(t)

		request := Admission{
			Namespace: "test",
			Name:      "collect-diags-race",
			UID:       "uid-race",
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

		var wg sync.WaitGroup
		wg.Add(2)

		var recoveryErr error
		var rejectionErr error

		go func() {
			defer wg.Done()
			recoveryErr = store.TransitionCreation(
				ctx,
				request,
				CreationCreating,
				CreationRunning,
			)
		}()

		go func() {
			defer wg.Done()
			rejectionErr = store.RejectCreation(
				ctx,
				request,
				"attempt-owner",
			)
		}()

		wg.Wait()

		// Exactly one competing transition may succeed.
		if (recoveryErr == nil) == (rejectionErr == nil) {
			t.Fatalf(
				"expected exactly one successful transition: recovery=%v rejection=%v",
				recoveryErr, rejectionErr,
			)
		}

		state, err := store.GetState(ctx)
		if err != nil {
			t.Fatal(err)
		}

		key := CreationKey(request)
		phase := state.Creation[key]

		if phase != CreationRunning &&
			phase != CreationRejected {
			t.Fatalf("unexpected terminal creation phase: %q", phase)
		}

		if state.CreationClaims[key] != "attempt-owner" {
			t.Fatal("claim ownership changed during race")
		}

		if len(state.Active) != 1 ||
			state.Active[0] != request {
			t.Fatal("admission released during creation race")
		}
	}
}
