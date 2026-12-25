package actionscheduler

import (
	"context"
	"fmt"
)

// ClaimCreation attempts to claim the exclusive right to initiate
// creation of an external execution resource.
//
// Only a successful Reserved -> Creating transition grants
// permission to issue a Kubernetes Create request.
//
// A caller observing Creating, Running, or CreateRejected must
// not initiate another Create request.
func (s *Store) ClaimCreation(
	ctx context.Context,
	request Admission,
) (bool, error) {
	if s == nil || s.Client == nil {
		return false, fmt.Errorf("scheduler client is not configured")
	}

	state, err := s.GetState(ctx)
	if err != nil {
		return false, err
	}

	key := CreationKey(request)
	current, exists := state.Creation[key]

	if !exists {
		return false, fmt.Errorf(
			"creation metadata missing for admission %q",
			key,
		)
	}

	if current != CreationReserved {
		return false, nil
	}

	err = s.TransitionCreation(
		ctx,
		request,
		CreationReserved,
		CreationCreating,
	)

	if err != nil {
		// Another reconciler may have won the transition.
		// A phase mismatch is not permission to create.
		return false, err
	}

	return true, nil
}
