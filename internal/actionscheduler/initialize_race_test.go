package actionscheduler

import (
	"context"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type competingInitializerClient struct {
	client.Client
	competing *corev1.ConfigMap
}

func (c *competingInitializerClient) Create(
	ctx context.Context,
	obj client.Object,
	opts ...client.CreateOption,
) error {
	if cm, ok := obj.(*corev1.ConfigMap); ok &&
		cm.Name == DefaultConfigMap &&
		cm.Namespace == DefaultNamespace {

		// Simulate a competing initializer winning the race.
		if err := c.Client.Create(
			ctx, c.competing.DeepCopy(),
		); err != nil {
			return err
		}
	}

	return c.Client.Create(ctx, obj, opts...)
}

func TestInitializeConcurrentCreation(t *testing.T) {
	tests := []struct {
		name        string
		corrupt     bool
		wantFailure bool
	}{
		{
			name: "preserves competing valid admission state",
		},
		{
			name:        "rejects competing corrupt admission state",
			corrupt:     true,
			wantFailure: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()

			competing := existingAdmissionConfigMap(t)
			if tt.corrupt {
				competing.Data[stateKey] = `{"Active":null}`
			}

			store := newInitializationStore(t)

			// Both the client and APIReader must observe the
			// same backing API state for this race simulation.
			baseClient := store.Client

			wrapped := &competingInitializerClient{
				Client:    baseClient,
				competing: competing,
			}

			store.Client = wrapped
			store.APIReader = baseClient

			err := store.Initialize(ctx)

			if tt.wantFailure {
				if err == nil ||
					!strings.Contains(
						err.Error(), "invalid existing admission store",
					) {
					t.Fatalf(
						"expected corrupt store rejection, got %v",
						err,
					)
				}
			} else if err != nil {
				t.Fatalf("unexpected initialization error: %v", err)
			}

			actual := &corev1.ConfigMap{}
			if err := baseClient.Get(
				ctx, store.key(), actual,
			); err != nil {
				t.Fatal(err)
			}

			if actual.Data[stateKey] != competing.Data[stateKey] {
				t.Fatal("competing admission state was overwritten")
			}

			if !tt.corrupt {
				state, err := decodeState(actual)
				if err != nil {
					t.Fatal(err)
				}
				if len(state.Active) != 1 ||
					state.Active[0].UID != "uid-existing" {
					t.Fatalf(
						"competing reservation was lost: %+v",
						state.Active,
					)
				}
			}
		})
	}
}
