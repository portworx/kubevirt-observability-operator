package controllers

import (
	"context"
	"fmt"

	actionsv1alpha1 "github.com/portworx/kubevirt-observability-operator/api/v1alpha1"
	"github.com/portworx/kubevirt-observability-operator/internal/actionscheduler"
)

func (r *ActionRequestReconciler) releaseActionAdmission(
	ctx context.Context,
	ar *actionsv1alpha1.ActionRequest,
) error {
	if r.Scheduler == nil {
		return nil
	}

	request := actionscheduler.Admission{
		Namespace: ar.Namespace,
		Name:      ar.Name,
		UID:       string(ar.UID),
		Scope:     actionscheduler.Scope(ar.Spec.Scope),
	}

	state, err := r.Scheduler.GetState(ctx)
	if err != nil {
		return fmt.Errorf("read admission state: %w", err)
	}

	// No reservation means there is nothing to release.
	found := false
	for _, active := range state.Active {
		if active.Namespace == request.Namespace &&
			active.Name == request.Name &&
			active.UID == request.UID {
			found = true
			break
		}
	}

	if !found {
		return nil
	}

	// An existing reservation must only be released after
	// validating terminal ActionRequest and Job state.
	if err := r.Scheduler.ReleaseCompleted(ctx, request); err != nil {
		return fmt.Errorf("release completed action admission: %w", err)
	}

	return nil
}
