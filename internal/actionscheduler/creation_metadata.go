package actionscheduler

import (
	"fmt"
	"strings"
)

// CreationKey identifies one exact ActionRequest execution.
func CreationKey(request Admission) string {
	return request.Namespace + "/" + request.Name + "/" + request.UID
}

// ValidateCreationMetadata validates durable creation-state entries.
//
// Missing creation metadata is allowed for legacy reservations.
// Such reservations have unknown creation state and must fail
// closed during future automatic recovery.
func ValidateCreationMetadata(state State) error {
	for key, phase := range state.Creation {
		if key == "" || strings.TrimSpace(key) != key {
			return fmt.Errorf("invalid creation metadata key %q", key)
		}

		switch phase {
		case CreationReserved,
			CreationCreating,
			CreationRunning,
			CreationRejected:
		default:
			return fmt.Errorf(
				"invalid creation phase %q for %q",
				phase, key,
			)
		}

		found := false

		for _, admission := range state.Active {
			if CreationKey(admission) == key {
				found = true
				break
			}
		}

		if !found {
			return fmt.Errorf(
				"creation metadata %q has no matching admission",
				key,
			)
		}
	}

	return nil
}
