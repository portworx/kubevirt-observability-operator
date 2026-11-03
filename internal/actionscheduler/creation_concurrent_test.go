package actionscheduler

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
)

func TestConcurrentAcquireCreationClusterExclusive(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	const contenders = 20

	var wg sync.WaitGroup
	results := make(chan error, contenders)

	for i := 0; i < contenders; i++ {
		wg.Add(1)

		go func(i int) {
			defer wg.Done()

			request := Admission{
				Namespace: "test",
				Name:      fmt.Sprintf("cluster-action-%d", i),
				UID:       fmt.Sprintf("uid-%d", i),
				Scope:     ScopeCluster,
			}

			results <- store.AcquireCreation(ctx, request)
		}(i)
	}

	wg.Wait()
	close(results)

	successes := 0

	for err := range results {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, ErrConflict):
		// Expected for competing cluster actions.
		default:
			t.Fatalf("unexpected acquisition error: %v", err)
		}
	}

	if successes != 1 {
		t.Fatalf(
			"expected exactly one successful cluster admission, got %d",
			successes,
		)
	}

	state, err := store.GetState(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if len(state.Active) != 1 {
		t.Fatalf("expected one active admission, got %d", len(state.Active))
	}

	if len(state.Creation) != 1 {
		t.Fatalf("expected one creation record, got %d", len(state.Creation))
	}

	if state.Creation[CreationKey(state.Active[0])] != CreationReserved {
		t.Fatal("winning admission is not Reserved")
	}
}

func TestConcurrentAcquireCreationSameIdentity(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	request := Admission{
		Namespace: "test",
		Name:      "same-action",
		UID:       "same-uid",
		Scope:     ScopeCluster,
	}

	const contenders = 20

	var wg sync.WaitGroup
	results := make(chan error, contenders)

	for i := 0; i < contenders; i++ {
		wg.Add(1)

		go func() {
			defer wg.Done()
			results <- store.AcquireCreation(ctx, request)
		}()
	}

	wg.Wait()
	close(results)

	for err := range results {
		if err != nil {
			t.Fatalf("idempotent acquisition failed: %v", err)
		}
	}

	state, err := store.GetState(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if len(state.Active) != 1 {
		t.Fatalf("duplicate admissions: %+v", state.Active)
	}

	if state.Creation[CreationKey(request)] != CreationReserved {
		t.Fatal("unexpected creation phase")
	}
}
