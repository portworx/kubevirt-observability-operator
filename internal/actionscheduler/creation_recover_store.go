package actionscheduler

import (
	"context"
	"fmt"

	actionsv1alpha1 "github.com/portworx/kubevirt-observability-operator/api/v1alpha1"
	"github.com/portworx/kubevirt-observability-operator/internal/actionexecution"
	"github.com/portworx/kubevirt-observability-operator/internal/actions"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
)

// RecoverCreation inspects an external CRD execution and safely
// recovers a persisted Creating reservation.
//
// It never creates an execution resource or releases admission.
func (s *Store) RecoverCreation(
	ctx context.Context,
	ar *actionsv1alpha1.ActionRequest,
	expectedName string,
) (CreationRecoveryDecision, error) {
	if s == nil || s.Client == nil || s.APIReader == nil {
		return RecoveryBlocked, fmt.Errorf(
			"recovery requires scheduler client and uncached APIReader",
		)
	}

	if ar == nil || ar.Spec.Execution.CRD == nil {
		return RecoveryBlocked, fmt.Errorf(
			"ActionRequest CRD execution is missing",
		)
	}

	spec := ar.Spec.Execution.CRD

	if spec.APIVersion == "" || spec.Kind == "" ||
		spec.Namespace == "" || expectedName == "" {
		return RecoveryBlocked, fmt.Errorf(
			"incomplete CRD execution identity",
		)
	}

	request := Admission{
		Namespace: ar.Namespace,
		Name:      ar.Name,
		UID:       string(ar.UID),
		Scope:     Scope(ar.Spec.Scope),
	}

	if request.Namespace == "" || request.Name == "" ||
		request.UID == "" {
		return RecoveryBlocked, fmt.Errorf(
			"incomplete ActionRequest identity",
		)
	}

	// Never trust an arbitrary execution resource name.
	// The name must be derived from the exact ActionRequest identity.
	deterministicName := actions.CRDName(
		ar.Namespace,
		ar.Name,
		string(ar.UID),
	)

	if expectedName != deterministicName {
		return RecoveryBlocked, fmt.Errorf(
			"recovery execution name mismatch: expected %q, got %q",
			deterministicName,
			expectedName,
		)
	}

	state, err := s.GetState(ctx)
	if err != nil {
		return RecoveryBlocked, err
	}

	found := false
	for _, active := range state.Active {
		if active == request {
			found = true
			break
		}
	}

	if !found {
		return RecoveryBlocked, fmt.Errorf(
			"recovery requires exact admission reservation",
		)
	}

	phase, exists := state.Creation[CreationKey(request)]
	if !exists {
		return RecoveryBlocked, fmt.Errorf(
			"creation metadata missing for recovery",
		)
	}

	obj := &unstructured.Unstructured{}
	obj.SetAPIVersion(spec.APIVersion)
	obj.SetKind(spec.Kind)

	err = s.APIReader.Get(
		ctx,
		types.NamespacedName{
			Namespace: spec.Namespace,
			Name:      expectedName,
		},
		obj,
	)

	if apierrors.IsNotFound(err) {
		return DecideCreationRecovery(phase, false, false)
	}

	if err != nil {
		return RecoveryBlocked, fmt.Errorf(
			"read CRD during creation recovery: %w", err,
		)
	}

	if err := actionexecution.VerifyCRDIdentity(ar, obj); err != nil {
		return RecoveryBlocked, fmt.Errorf(
			"verify recovery CRD identity: %w", err,
		)
	}

	decision, err := DecideCreationRecovery(phase, true, true)
	if err != nil {
		return decision, err
	}

	if decision == RecoveryObserve && phase == CreationCreating {
		key := CreationKey(request)
		originalToken := state.CreationClaims[key]

		if err := s.TransitionCreation(
			ctx,
			request,
			CreationCreating,
			CreationRunning,
		); err != nil {
			// Another reconciler may already have completed
			// the same verified transition. Read durable state
			// again before deciding whether the error is safe.
			latest, readErr := s.GetState(ctx)
			if readErr != nil {
				return RecoveryBlocked, fmt.Errorf(
					"read creation state after transition failure: %w",
					readErr,
				)
			}

			found := false
			for _, active := range latest.Active {
				if active == request {
					found = true
					break
				}
			}

			if !found ||
				latest.Creation[key] != CreationRunning ||
				latest.CreationClaims[key] != originalToken {
				return RecoveryBlocked, fmt.Errorf(
					"persist recovered creation state: %w",
					err,
				)
			}

			// The exact admission and claim are unchanged,
			// and the desired Running state is already durable.
		}
	}

	return decision, nil
}
