package actionscheduler

import (
	"fmt"
	"strings"
)

// ValidateCreationClaims ensures every claim belongs to an
// admitted execution in Creating or Running state.
//
// Missing claims remain permitted for backward compatibility,
// but must never authorize automatic creation or release.
func ValidateCreationClaims(state State) error {
	for key, token := range state.CreationClaims {
		if strings.TrimSpace(token) == "" {
			return fmt.Errorf("empty creation claim token for %q", key)
		}

		phase, exists := state.Creation[key]
		if !exists {
			return fmt.Errorf(
				"creation claim %q has no creation phase",
				key,
			)
		}

		if phase != CreationCreating &&
			phase != CreationRunning &&
			phase != CreationRejected {
			return fmt.Errorf(
				"creation claim %q has invalid phase %q",
				key, phase,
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
				"creation claim %q has no matching admission",
				key,
			)
		}
	}

	return nil
}
