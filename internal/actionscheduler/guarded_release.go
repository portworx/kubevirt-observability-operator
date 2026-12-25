package actionscheduler

import (
	"context"
	"errors"
	"fmt"

	actionsv1alpha1 "github.com/portworx/kubevirt-observability-operator/api/v1alpha1"
	batchv1 "k8s.io/api/batch/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

var ErrReleaseNotSafe = errors.New("action admission release is not safe")

func (s *Store) ReleaseCompleted(
	ctx context.Context,
	request Admission,
) error {
	key := types.NamespacedName{
		Namespace: request.Namespace,
		Name:      request.Name,
	}

	ar := &actionsv1alpha1.ActionRequest{}

	if err := s.Client.Get(ctx, key, ar); err != nil {
		return fmt.Errorf("%w: get ActionRequest: %v", ErrReleaseNotSafe, err)
	}

	if string(ar.UID) != request.UID {
		return fmt.Errorf("%w: ActionRequest UID mismatch", ErrReleaseNotSafe)
	}

	switch ar.Status.Phase {
	case actionsv1alpha1.ActionRequestSucceeded,
		actionsv1alpha1.ActionRequestFailed,
		actionsv1alpha1.ActionRequestTimedOut,
		actionsv1alpha1.ActionRequestSkipped:
	default:
		return fmt.Errorf("%w: ActionRequest is not terminal", ErrReleaseNotSafe)
	}

	// CRD executions use independent terminal-state verification.
	// Never release admission while the underlying CRD is running.
	if ar.Spec.Execution.Type == actionsv1alpha1.ActionTypeCRD {
		if err := s.verifyCompletedCRD(ctx, ar); err != nil {
			return err
		}
		return s.Release(ctx, request)
	}

	if ar.Status.Execution == nil ||
		ar.Status.Execution.Kind != "Job" ||
		ar.Status.Execution.APIVersion != batchv1.SchemeGroupVersion.String() {
		return fmt.Errorf("%w: missing or invalid Job execution reference", ErrReleaseNotSafe)
	}

	jobKey := types.NamespacedName{
		Namespace: ar.Status.Execution.Namespace,
		Name:      ar.Status.Execution.Name,
	}

	if jobKey.Namespace != request.Namespace || jobKey.Name == "" {
		return fmt.Errorf("%w: invalid Job reference", ErrReleaseNotSafe)
	}

	job := &batchv1.Job{}

	if err := s.Client.Get(ctx, jobKey, job); err != nil {
		if apierrors.IsNotFound(err) {
			return fmt.Errorf("%w: execution Job is missing", ErrReleaseNotSafe)
		}
		return err
	}

	if !metav1.IsControlledBy(job, ar) {
		return fmt.Errorf("%w: Job owner UID mismatch", ErrReleaseNotSafe)
	}

	if !CanReleaseExecution(job) {
		return fmt.Errorf("%w: Job is not terminal", ErrReleaseNotSafe)
	}

	return s.Release(ctx, request)
}
