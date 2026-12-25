package actionscheduler

import (
	"context"
	"errors"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type updateThenErrorClient struct {
	client.Client
	injected bool
}

func (c *updateThenErrorClient) Update(
	ctx context.Context,
	obj client.Object,
	opts ...client.UpdateOption,
) error {
	if _, ok := obj.(*corev1.ConfigMap); ok && !c.injected {
		c.injected = true

		if err := c.Client.Update(ctx, obj, opts...); err != nil {
			return err
		}

		return errors.New("simulated connection reset after update")
	}

	return c.Client.Update(ctx, obj, opts...)
}

func TestClaimCreationAmbiguousUpdateFailsClosed(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	request := Admission{
		Namespace: "test",
		Name:      "collect-diags-ambiguous",
		UID:       "uid-ambiguous",
		Scope:     ScopeCluster,
	}

	if err := store.AcquireCreation(ctx, request); err != nil {
		t.Fatal(err)
	}

	baseClient := store.Client
	store.Client = &updateThenErrorClient{
		Client: baseClient,
	}

	claimed, err := store.ClaimCreationWithToken(
		ctx,
		request,
		"attempt-ambiguous",
	)

	if err == nil {
		t.Fatal("expected ambiguous update error")
	}

	if claimed {
		t.Fatal("ambiguous update granted creation permission")
	}

	// Read through the original client to inspect persisted state.
	store.Client = baseClient

	state, err := store.GetState(ctx)
	if err != nil {
		t.Fatal(err)
	}

	key := CreationKey(request)

	if state.Creation[key] != CreationCreating {
		t.Fatalf(
			"expected persisted Creating, got %q",
			state.Creation[key],
		)
	}

	if state.CreationClaims[key] != "attempt-ambiguous" {
		t.Fatal("persisted claim token mismatch")
	}

	if len(state.Active) != 1 {
		t.Fatal("ambiguous claim released admission")
	}
}
