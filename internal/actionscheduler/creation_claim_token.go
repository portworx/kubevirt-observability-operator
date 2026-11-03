package actionscheduler

import (
	"context"
	"fmt"
	"strings"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/client-go/util/retry"
)

// ClaimCreationWithToken atomically claims creation ownership.
//
// A successful return of claimed=true grants this caller the
// right to initiate exactly one external Create attempt.
//
// Existing Creating/Running/Rejected executions cannot be
// claimed again, even with the same token.
func (s *Store) ClaimCreationWithToken(
	ctx context.Context,
	request Admission,
	token string,
) (bool, error) {
	if s == nil || s.Client == nil {
		return false, fmt.Errorf("scheduler client is not configured")
	}

	if strings.TrimSpace(token) == "" {
		return false, fmt.Errorf("creation claim token is empty")
	}

	if request.Namespace == "" ||
		request.Name == "" ||
		request.UID == "" ||
		(request.Scope != ScopeCluster &&
			request.Scope != ScopeResource) {
		return false, fmt.Errorf("invalid admission identity")
	}

	claimed := false

	err := retry.RetryOnConflict(admissionBackoff, func() error {
		claimed = false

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

		found := false
		for _, active := range state.Active {
			if active == request {
				found = true
				break
			}
		}

		if !found {
			return falseClaimError()
		}

		key := CreationKey(request)
		phase, exists := state.Creation[key]
		if !exists {
			return fmt.Errorf(
				"creation metadata missing for %q", key,
			)
		}

		if phase != CreationReserved {
			return nil
		}

		if _, exists := state.CreationClaims[key]; exists {
			return fmt.Errorf(
				"reserved execution unexpectedly has a claim",
			)
		}

		if state.CreationClaims == nil {
			state.CreationClaims = make(map[string]string)
		}

		state.Creation[key] = CreationCreating
		state.CreationClaims[key] = token

		raw, err := encodeState(state)
		if err != nil {
			return err
		}

		cm.Data[stateKey] = raw

		if err := s.Client.Update(ctx, cm); err != nil {
			return err
		}

		claimed = true
		return nil
	})

	if err != nil {
		return false, err
	}

	return claimed, nil
}

func falseClaimError() error {
	return fmt.Errorf("matching admission reservation not found")
}
