package actionscheduler

import (
	"errors"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
)

var ErrExecutionNotTerminal = errors.New(
	"action execution is not terminal",
)

// CanReleaseExecution checks whether a Job has reached a terminal state.
// A missing Job must never be treated as proof of completion.
func CanReleaseExecution(job *batchv1.Job) bool {
	if job == nil {
		return false
	}

	for _, condition := range job.Status.Conditions {
		if condition.Status != corev1.ConditionTrue {
			continue
		}

		if condition.Type == batchv1.JobComplete ||
			condition.Type == batchv1.JobFailed {
			return true
		}
	}

	return false
}
