package actionscheduler

import (
	"context"
	"fmt"

	actionsv1alpha1 "github.com/portworx/kubevirt-observability-operator/api/v1alpha1"
	batchv1 "k8s.io/api/batch/v1"
)

func (s *Store) checkExecutionHistory(ctx context.Context) error {
	if s == nil || s.APIReader == nil {
		return fmt.Errorf(
			"execution history requires an uncached APIReader",
		)
	}

	requests := &actionsv1alpha1.ActionRequestList{}

	if err := s.APIReader.List(ctx, requests); err != nil {
		return fmt.Errorf("list ActionRequests: %w", err)
	}

	if len(requests.Items) > 0 {
		return fmt.Errorf(
			"%w: found %d ActionRequests",
			ErrRecoveryRequired,
			len(requests.Items),
		)
	}

	jobs := &batchv1.JobList{}

	if err := s.APIReader.List(ctx, jobs); err != nil {
		return fmt.Errorf("list Jobs: %w", err)
	}

	for i := range jobs.Items {
		job := &jobs.Items[i]

		for _, owner := range job.OwnerReferences {
			if owner.APIVersion == actionsv1alpha1.GroupVersion.String() &&
				owner.Kind == "ActionRequest" {
				return fmt.Errorf(
					"%w: existing Job %s/%s",
					ErrRecoveryRequired,
					job.Namespace,
					job.Name,
				)
			}
		}

		if job.Labels["app.kubernetes.io/managed-by"] ==
			"kubevirt-observability-operator" &&
			job.Labels["kubevirt-observability.io/action-request"] != "" {
			return fmt.Errorf(
				"%w: existing action Job %s/%s",
				ErrRecoveryRequired,
				job.Namespace,
				job.Name,
			)
		}
	}

	if err := s.checkPortworxDiagHistory(ctx); err != nil {
		return err
	}

	return nil
}
