package actionscheduler

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/client-go/util/retry"
)

// AcquireCreation atomically acquires admission and initializes
// durable creation metadata for a CRD execution.
//
// Existing reservations without creation metadata are not upgraded
// automatically because their execution history is unknown.
func (s *Store) AcquireCreation(
	ctx context.Context,
	request Admission,
) error {
	if s == nil || s.Client == nil {
		return fmt.Errorf("scheduler client is not configured")
	}

	if request.Namespace == "" ||
		request.Name == "" ||
		request.UID == "" ||
		(request.Scope != ScopeCluster &&
			request.Scope != ScopeResource) {
		return fmt.Errorf("invalid admission identity")
	}

	return retry.RetryOnConflict(admissionBackoff, func() error {
		cm := &corev1.ConfigMap{}

		if err := s.Client.Get(ctx, s.key(), cm); err != nil {
			if apierrors.IsNotFound(err) {
				return fmt.Errorf(
					"%w: admission ConfigMap missing",
					ErrStoreNotInitialized,
				)
			}
			return err
		}

		state, err := decodeState(cm)
		if err != nil {
			return err
		}

		key := CreationKey(request)

		// Existing admission: preserve its durable creation state.
		for _, active := range state.Active {
			if active.Namespace != request.Namespace ||
				active.Name != request.Name {
				continue
			}

			if active.UID != request.UID ||
				active.Scope != request.Scope {
				return ErrConflict
			}

			if _, exists := state.Creation[key]; !exists {
				return fmt.Errorf(
					"existing admission %q has no creation metadata",
					key,
				)
			}

			// Same admission identity. Do not reset its phase.
			return nil
		}

		// Admit validates cluster/resource scheduling conflicts.
		if err := state.Admit(request); err != nil {
			return err
		}

		if state.Creation == nil {
			state.Creation = make(map[string]CreationPhase)
		}

		state.Creation[key] = CreationReserved

		raw, err := encodeState(state)
		if err != nil {
			return err
		}

		if cm.Data == nil {
			cm.Data = make(map[string]string)
		}
		cm.Data[stateKey] = raw

		return s.Client.Update(ctx, cm)
	})
}
