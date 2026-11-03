package actionscheduler

import "fmt"

// CreationRecoveryDecision describes the safe action after
// inspecting a persisted creation phase and external resource.
type CreationRecoveryDecision string

const (
	RecoveryObserve CreationRecoveryDecision = "Observe"
	RecoveryWait    CreationRecoveryDecision = "Wait"
	RecoveryBlocked CreationRecoveryDecision = "Blocked"
)

// DecideCreationRecovery determines whether an existing execution
// may be observed or whether recovery must remain blocked.
//
// resourceExists must only be supplied after a successful,
// authoritative Kubernetes API read or an explicit NotFound.
// API read errors must be returned before calling this function.
//
// identityValid must be established by verifying the exact
// ActionRequest and execution resource identity.
func DecideCreationRecovery(
	phase CreationPhase,
	resourceExists bool,
	identityValid bool,
) (CreationRecoveryDecision, error) {
	if resourceExists && !identityValid {
		return RecoveryBlocked, fmt.Errorf(
			"execution resource identity mismatch",
		)
	}

	switch phase {
	case CreationCreating:
		if resourceExists {
			return RecoveryObserve, nil
		}
		return RecoveryWait, nil

	case CreationRunning:
		if resourceExists {
			return RecoveryObserve, nil
		}
		return RecoveryBlocked, fmt.Errorf(
			"running execution resource is missing",
		)

	case CreationReserved:
		if resourceExists {
			return RecoveryBlocked, fmt.Errorf(
				"execution resource exists before creation claim",
			)
		}
		return RecoveryWait, nil

	case CreationRejected:
		if resourceExists {
			return RecoveryBlocked, fmt.Errorf(
				"rejected execution unexpectedly exists",
			)
		}
		return RecoveryBlocked, nil

	default:
		return RecoveryBlocked, fmt.Errorf(
			"unknown creation phase %q",
			phase,
		)
	}
}
