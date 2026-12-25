package actionscheduler

import (
	"context"
	"fmt"
)

// HasAdmission checks whether the exact ActionRequest identity
// holds a durable admission reservation.
//
// A missing or corrupt admission store returns an error.
func (s *Store) HasAdmission(
	ctx context.Context,
	request Admission,
) (bool, error) {
	if s == nil || s.Client == nil {
		return false, fmt.Errorf("scheduler client is not configured")
	}

	if request.Namespace == "" ||
		request.Name == "" ||
		request.UID == "" {
		return false, fmt.Errorf("admission identity is incomplete")
	}

	state, err := s.GetState(ctx)
	if err != nil {
		return false, fmt.Errorf("read admission state: %w", err)
	}

	for _, active := range state.Active {
		if active.Namespace == request.Namespace &&
			active.Name == request.Name &&
			active.UID == request.UID &&
			active.Scope == request.Scope {
			return true, nil
		}
	}

	return false, nil
}
