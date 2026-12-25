package actionscheduler

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/client-go/util/retry"
)

// TransitionCreation atomically updates creation metadata for an
// existing, exact admission reservation.
//
// Legacy reservations without metadata are deliberately rejected.
func (s *Store) TransitionCreation(
	ctx context.Context,
	request Admission,
	from CreationPhase,
	to CreationPhase,
) error {
	if s == nil || s.Client == nil {
		return fmt.Errorf("scheduler client is not configured")
	}

	if request.Namespace == "" || request.Name == "" ||
		request.UID == "" ||
		(request.Scope != ScopeCluster && request.Scope != ScopeResource) {
		return fmt.Errorf("invalid admission identity")
	}

	if err := CanTransitionCreation(from, to); err != nil {
		return err
	}

	return retry.RetryOnConflict(admissionBackoff, func() error {
		cm := &corev1.ConfigMap{}

		if err := s.Client.Get(ctx, s.key(), cm); err != nil {
			if apierrors.IsNotFound(err) {
				return fmt.Errorf("%w: admission ConfigMap missing",
					ErrStoreNotInitialized)
			}
			return err
		}

		state, err := decodeState(cm)
		if err != nil {
			return err
		}

		found := false
		for _, active := range state.Active {
			if active.Namespace == request.Namespace &&
				active.Name == request.Name &&
				active.UID == request.UID &&
				active.Scope == request.Scope {
				found = true
				break
			}
		}

		if !found {
			return fmt.Errorf("matching admission reservation not found")
		}

		key := CreationKey(request)
		current, exists := state.Creation[key]
		if !exists {
			return fmt.Errorf(
				"creation metadata missing for admission %q", key,
			)
		}

		if current != from {
			return fmt.Errorf(
				"creation phase mismatch: expected %q, got %q",
				from, current,
			)
		}

		if from == to {
			return nil
		}

		state.Creation[key] = to

		raw, err := encodeState(state)
		if err != nil {
			return err
		}

		cm.Data[stateKey] = raw
		return s.Client.Update(ctx, cm)
	})
}
