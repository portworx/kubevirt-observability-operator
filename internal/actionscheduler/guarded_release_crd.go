package actionscheduler

import (
	"context"
	"fmt"

	actionsv1alpha1 "github.com/portworx/kubevirt-observability-operator/api/v1alpha1"
	"github.com/portworx/kubevirt-observability-operator/internal/actionexecution"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
)

// verifyCompletedCRD verifies that the referenced CRD execution is
// genuinely terminal before the scheduler releases admission.
func (s *Store) verifyCompletedCRD(
	ctx context.Context,
	ar *actionsv1alpha1.ActionRequest,
) error {
	if ar == nil || ar.Spec.Execution.CRD == nil ||
		ar.Status.Execution == nil {
		return fmt.Errorf("%w: missing CRD execution", ErrReleaseNotSafe)
	}

	spec := ar.Spec.Execution.CRD
	ref := ar.Status.Execution

	if ref.APIVersion != spec.APIVersion ||
		ref.Kind != spec.Kind ||
		ref.Namespace != spec.Namespace ||
		ref.Name == "" {
		return fmt.Errorf("%w: invalid CRD execution reference", ErrReleaseNotSafe)
	}

	obj := &unstructured.Unstructured{}
	obj.SetAPIVersion(ref.APIVersion)
	obj.SetKind(ref.Kind)

	reader := s.APIReader

	if reader == nil {

		reader = s.Client

	}

	if err := reader.Get(
		ctx,
		types.NamespacedName{
			Namespace: ref.Namespace,
			Name:      ref.Name,
		},
		obj,
	); err != nil {
		return fmt.Errorf("%w: read CRD execution: %v", ErrReleaseNotSafe, err)
	}

	if err := actionexecution.VerifyCRDIdentity(ar, obj); err != nil {
		return fmt.Errorf("%w: %v", ErrReleaseNotSafe, err)
	}

	state, err := actionexecution.EvaluateCRD(obj, spec)
	if err != nil {
		return fmt.Errorf("%w: evaluate CRD: %v", ErrReleaseNotSafe, err)
	}

	if state != actionexecution.Succeeded &&
		state != actionexecution.Failed {
		return fmt.Errorf("%w: CRD execution is not terminal", ErrReleaseNotSafe)
	}

	// Verify that the ActionRequest outcome agrees with the
	// underlying CRD execution outcome.
	switch ar.Status.Phase {
	case actionsv1alpha1.ActionRequestSucceeded:
		if state != actionexecution.Succeeded {
			return fmt.Errorf(
				"%w: ActionRequest succeeded but CRD did not",
				ErrReleaseNotSafe,
			)
		}

	case actionsv1alpha1.ActionRequestFailed:
		if state != actionexecution.Failed {
			return fmt.Errorf(
				"%w: ActionRequest failed but CRD did not",
				ErrReleaseNotSafe,
			)
		}

	case actionsv1alpha1.ActionRequestTimedOut:
	// Release is safe only because the CRD has independently
	// reached a verified terminal state.

	default:
		return fmt.Errorf(
			"%w: unsupported ActionRequest terminal phase",
			ErrReleaseNotSafe,
		)
	}

	// The ActionRequest must also be terminal. The caller checks this.

	return nil
}
