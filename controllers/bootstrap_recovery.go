package controllers

import (
	"os"
	"strconv"
	"sync"
	"time"

	kubevirtv1 "kubevirt.io/api/core/v1"

	"github.com/portworx/kubevirt-observability-operator/api"
)

// Defaults for Windows bootstrap recovery. Configurable via environment
// variables so a cluster operator can tune them without rebuilding.
const (
	defaultBootstrapTimeout         = 30 * time.Minute
	defaultMaxRecoveryAttempts      = 5
	defaultRecoveryCoolDown         = 15 * time.Minute
	envBootstrapTimeout             = "KVO_BOOTSTRAP_TIMEOUT"
	envBootstrapRecoveryMaxAttempts = "KVO_BOOTSTRAP_RECOVERY_MAX_ATTEMPTS"
	envBootstrapRecoveryCoolDown    = "KVO_BOOTSTRAP_RECOVERY_COOLDOWN"
)

// bootstrapTimeout returns the configured bootstrap timeout. The clock starts
// only after the guest is reachable over SSH; see stampBootstrapStarted.
func bootstrapTimeout() time.Duration {
	if v := os.Getenv(envBootstrapTimeout); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			return d
		}
	}
	return defaultBootstrapTimeout
}

// maxBootstrapRecoveryAttempts returns the configured upper bound on recovery
// retries before a VM is marked bootstrap-recovery-failed.
func maxBootstrapRecoveryAttempts() int {
	if v := os.Getenv(envBootstrapRecoveryMaxAttempts); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return defaultMaxRecoveryAttempts
}

// bootstrapRecoveryCoolDown returns how long after an exhausted recovery to
// wait before resetting the attempt counter and trying once more.
func bootstrapRecoveryCoolDown() time.Duration {
	if v := os.Getenv(envBootstrapRecoveryCoolDown); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			return d
		}
	}
	return defaultRecoveryCoolDown
}

// bootstrapStartedAt returns the recorded bootstrap start time, or the zero
// value if none has been persisted yet.
func bootstrapStartedAt(vm *kubevirtv1.VirtualMachine) time.Time {
	ann := vm.GetAnnotations()
	if ann == nil {
		return time.Time{}
	}
	s := ann[api.AnnBootstrapStartedAt]
	if s == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// bootstrapHasTimedOut reports whether the configured timeout has elapsed
// since the bootstrap clock was started. Returns false when the clock has not
// been started yet (storage delay / guest unreachable).
func bootstrapHasTimedOut(vm *kubevirtv1.VirtualMachine, timeout time.Duration) bool {
	started := bootstrapStartedAt(vm)
	if started.IsZero() {
		return false
	}
	return time.Since(started) > timeout
}

// vmiRestartedDuringBootstrap reports whether the VMI UID now attached to the
// VM differs from the one that was present when the bootstrap clock was
// started. An empty recorded UID is treated as "no previous UID" (not a
// restart).
func vmiRestartedDuringBootstrap(vm *kubevirtv1.VirtualMachine, currentVMIUID string) bool {
	ann := vm.GetAnnotations()
	if ann == nil {
		return false
	}
	recorded := ann[api.AnnBootstrapVMIUID]
	if recorded == "" || currentVMIUID == "" {
		return false
	}
	return recorded != currentVMIUID
}

// recoveryAttempts returns the number of recovery attempts that have been
// recorded on the VM so far.
func recoveryAttempts(vm *kubevirtv1.VirtualMachine) int {
	ann := vm.GetAnnotations()
	if ann == nil {
		return 0
	}
	n, err := strconv.Atoi(ann[api.AnnBootstrapRecoveryAttempts])
	if err != nil {
		return 0
	}
	if n < 0 {
		return 0
	}
	return n
}

// recoveryDecision describes what the reconciler should do about an
// incomplete Windows bootstrap on this reconcile pass.
type recoveryDecision int

const (
	// recoveryContinueWaiting means the bootstrap clock is still within the
	// configured timeout and no VMI restart has occurred.
	recoveryContinueWaiting recoveryDecision = iota
	// recoveryTrigger means remediation should be invoked now.
	recoveryTrigger
	// recoveryExhausted means the maximum attempt count has been reached and
	// no more attempts are allowed until the cool-down period elapses.
	recoveryExhausted
)

// decideBootstrapRecovery returns the action the reconciler should take given
// the current VM state. Pure function to make the control-flow testable
// without a cluster.
func decideBootstrapRecovery(
	vm *kubevirtv1.VirtualMachine,
	currentVMIUID string,
	timeout time.Duration,
	maxAttempts int,
	coolDown time.Duration,
) recoveryDecision {
	restarted := vmiRestartedDuringBootstrap(vm, currentVMIUID)
	timedOut := bootstrapHasTimedOut(vm, timeout)

	if !restarted && !timedOut {
		return recoveryContinueWaiting
	}

	attempts := recoveryAttempts(vm)
	if attempts < maxAttempts {
		return recoveryTrigger
	}

	// Exhausted: allow a fresh attempt after a cool-down so a VM that only
	// later becomes healthy can still be remediated without operator
	// intervention.
	started := bootstrapStartedAt(vm)
	if !started.IsZero() && time.Since(started) > timeout+coolDown {
		return recoveryTrigger
	}

	return recoveryExhausted
}

// remediationLocks serializes the costly SSH remediation path per VM UID.
// controller-runtime already serializes reconciles of the same object key,
// so this is belt-and-suspenders for callers that may invoke the remediation
// helpers from a different code path (events, tests).
var remediationLocks sync.Map

// acquireRemediationLock returns true if the caller obtained the per-VM lock
// and must call releaseRemediationLock when it is done. Returns false if
// another goroutine already holds it.
func acquireRemediationLock(key string) bool {
	if key == "" {
		return true
	}
	_, loaded := remediationLocks.LoadOrStore(key, struct{}{})
	return !loaded
}

func releaseRemediationLock(key string) {
	if key == "" {
		return
	}
	remediationLocks.Delete(key)
}
