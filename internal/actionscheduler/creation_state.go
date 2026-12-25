package actionscheduler

import "fmt"

// CreationPhase represents the durable lifecycle of an
// external action execution resource.
type CreationPhase string

const (
	CreationReserved CreationPhase = "Reserved"
	CreationCreating CreationPhase = "Creating"
	CreationRunning  CreationPhase = "Running"
	CreationRejected CreationPhase = "CreateRejected"
)

// CanTransitionCreation validates allowed creation-state transitions.
//
// A rejected execution must never transition back to Creating.
// A new attempt requires a new ActionRequest identity.
func CanTransitionCreation(
	from CreationPhase,
	to CreationPhase,
) error {
	if from == to {
		return nil
	}

	switch from {
	case CreationReserved:
		if to == CreationCreating {
			return nil
		}

	case CreationCreating:
		if to == CreationRunning ||
			to == CreationRejected {
			return nil
		}

	case CreationRunning, CreationRejected:
		// No backward transitions.
	}

	return fmt.Errorf(
		"invalid creation transition %q -> %q",
		from,
		to,
	)
}
