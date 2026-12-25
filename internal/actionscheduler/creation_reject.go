package actionscheduler

import (
	"context"
	"fmt"
	"strings"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/client-go/util/retry"
)

// RejectCreation records a definite creation rejection only
// when the supplied token matches the durable creation claim.
//
// It does not release admission or authorize a retry.
func (s *Store) RejectCreation(
	ctx context.Context,
	request Admission,
	token string,
) error {
	if s == nil || s.Client == nil {
		return fmt.Errorf("scheduler client is not configured")
	}

	if strings.TrimSpace(token) == "" {
		return fmt.Errorf("creation rejection token is empty")
	}

	if request.Namespace == "" || request.Name == "" ||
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

		found := false
		for _, active := range state.Active {
			if active == request {
				found = true
				break
			}
		}

		if !found {
			return fmt.Errorf(
				"matching admission reservation not found",
			)
		}

		key := CreationKey(request)

		if state.CreationClaims[key] != token {
			return fmt.Errorf(
				"creation claim token mismatch",
			)
		}

		if state.Creation[key] != CreationCreating {
			return fmt.Errorf(
				"creation phase is not Creating",
			)
		}

		if err := CanTransitionCreation(
			CreationCreating,
			CreationRejected,
		); err != nil {
			return err
		}

		state.Creation[key] = CreationRejected

		raw, err := encodeState(state)
		if err != nil {
			return err
		}

		cm.Data[stateKey] = raw

		return s.Client.Update(ctx, cm)
	})
}
