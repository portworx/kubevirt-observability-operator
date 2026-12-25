package controllers

import (
	"context"
	"errors"
	"fmt"
	"time"

	actionsv1alpha1 "github.com/portworx/kubevirt-observability-operator/api/v1alpha1"
	"github.com/portworx/kubevirt-observability-operator/internal/actionexecution"
	"github.com/portworx/kubevirt-observability-operator/internal/actionscheduler"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func (r *ActionRequestReconciler) reconcileCRD(
	ctx context.Context,
	ar *actionsv1alpha1.ActionRequest,
) (ctrl.Result, error) {
	if r.Scheduler == nil || r.APIReader == nil {
		return ctrl.Result{}, fmt.Errorf(
			"CRD execution requires scheduler and uncached APIReader",
		)
	}

	// Persist deletion protection before acquiring admission
	// or creating an external diagnostic resource.
	if ar.DeletionTimestamp != nil {
		return ctrl.Result{}, fmt.Errorf(
			"CRD ActionRequest is being deleted",
		)
	}

	base := ar.DeepCopy()
	added, err := ensureActionRequestFinalizer(ar)
	if err != nil {
		return ctrl.Result{}, err
	}

	if added {
		if err := r.Patch(ctx, ar, client.MergeFrom(base)); err != nil {
			return ctrl.Result{}, fmt.Errorf(
				"persist ActionRequest finalizer: %w",
				err,
			)
		}

		// Reconcile again using the persisted resource version.
		return ctrl.Result{RequeueAfter: time.Second}, nil
	}

	obj, err := buildActionCRD(ar)
	if err != nil {
		return ctrl.Result{}, fmt.Errorf("build CRD execution: %w", err)
	}

	request := actionscheduler.Admission{
		Namespace: ar.Namespace,
		Name:      ar.Name,
		UID:       string(ar.UID),
		Scope:     actionscheduler.Scope(ar.Spec.Scope),
	}

	key := types.NamespacedName{
		Namespace: obj.GetNamespace(),
		Name:      obj.GetName(),
	}

	existing := &unstructured.Unstructured{}
	existing.SetAPIVersion(obj.GetAPIVersion())
	existing.SetKind(obj.GetKind())

	err = r.APIReader.Get(ctx, key, existing)

	switch {
	case apierrors.IsNotFound(err):
		if ar.Status.Execution != nil {
			return ctrl.Result{}, fmt.Errorf(
				"CRD execution %s/%s is missing despite persisted reference",
				key.Namespace, key.Name,
			)
		}

		if result, waiting := waitForEligibility(ar, time.Now()); waiting {
			return result, nil
		}

		if err := r.Scheduler.AcquireCreation(ctx, request); err != nil {
			if errors.Is(err, actionscheduler.ErrConflict) {
				return ctrl.Result{RequeueAfter: 10 * time.Second}, nil
			}
			return ctrl.Result{}, fmt.Errorf(
				"acquire CRD admission: %w", err,
			)
		}

		// A persisted creation claim prevents another reconciler
		// from issuing a duplicate external Create request.
		token, err := newCreationAttemptToken()
		if err != nil {
			return ctrl.Result{}, err
		}

		claimed, err := r.Scheduler.ClaimCreationWithToken(
			ctx, request, token,
		)
		if err != nil {
			return ctrl.Result{}, fmt.Errorf(
				"claim CRD creation: %w", err,
			)
		}

		if !claimed {
			// Another reconciler has already claimed creation.
			// Never issue a second Create request.
			decision, recoverErr := r.Scheduler.RecoverCreation(
				ctx,
				ar,
				obj.GetName(),
			)
			if recoverErr != nil {
				return ctrl.Result{}, fmt.Errorf(
					"recover claimed CRD execution: %w",
					recoverErr,
				)
			}

			switch decision {
			case actionscheduler.RecoveryWait:
				return ctrl.Result{
					RequeueAfter: 10 * time.Second,
				}, nil

			case actionscheduler.RecoveryObserve:
				return ctrl.Result{
					RequeueAfter: time.Second,
				}, nil

			default:
				return ctrl.Result{}, fmt.Errorf(
					"CRD creation recovery blocked: %s",
					decision,
				)
			}
		}

		if err := r.Create(ctx, obj); err != nil {
			switch actionscheduler.ClassifyCreationError(err) {
			case actionscheduler.CreationErrorRejected:
				if rejectErr := r.Scheduler.RejectCreation(
					ctx, request, token,
				); rejectErr != nil {
					return ctrl.Result{}, fmt.Errorf(
						"record CRD creation rejection: %w",
						rejectErr,
					)
				}

				return ctrl.Result{}, fmt.Errorf(
					"CRD creation rejected: %w", err,
				)

			default:
				// Ambiguous Create responses cannot authorize
				// another attempt or admission release.
				return ctrl.Result{}, fmt.Errorf(
					"CRD creation outcome uncertain: %w", err,
				)
			}
		}

		return ctrl.Result{RequeueAfter: time.Second}, nil

	case err != nil:
		return ctrl.Result{}, fmt.Errorf("read CRD execution: %w", err)
	}

	if err := actionexecution.VerifyCRDIdentity(ar, existing); err != nil {
		return ctrl.Result{}, fmt.Errorf("verify CRD execution: %w", err)
	}

	admitted, err := r.Scheduler.HasAdmission(ctx, request)
	if err != nil {
		return ctrl.Result{}, fmt.Errorf("verify CRD admission: %w", err)
	}
	if !admitted {
		return ctrl.Result{}, fmt.Errorf(
			"CRD execution exists without durable admission reservation",
		)
	}

	// Recover the durable creation phase after verifying that
	// the external execution resource belongs to this request.
	decision, err := r.Scheduler.RecoverCreation(
		ctx,
		ar,
		existing.GetName(),
	)
	if err != nil {
		return ctrl.Result{}, fmt.Errorf(
			"recover CRD creation state: %w", err,
		)
	}

	if decision != actionscheduler.RecoveryObserve {
		return ctrl.Result{}, fmt.Errorf(
			"existing CRD execution cannot be safely observed: %s",
			decision,
		)
	}

	expected := &actionsv1alpha1.ActionExecutionReference{
		APIVersion: existing.GetAPIVersion(),
		Kind:       existing.GetKind(),
		Namespace:  existing.GetNamespace(),
		Name:       existing.GetName(),
	}

	if ar.Status.Execution == nil {
		base := ar.DeepCopy()
		ar.Status.Execution = expected
		if err := r.Status().Patch(ctx, ar, client.MergeFrom(base)); err != nil {
			return ctrl.Result{}, fmt.Errorf("persist CRD execution reference: %w", err)
		}
		return ctrl.Result{RequeueAfter: time.Second}, nil
	}

	ref := ar.Status.Execution
	if ref.APIVersion != expected.APIVersion ||
		ref.Kind != expected.Kind ||
		ref.Namespace != expected.Namespace ||
		ref.Name != expected.Name {
		return ctrl.Result{}, fmt.Errorf("persisted CRD execution reference mismatch")
	}

	state, err := actionexecution.EvaluateCRD(existing, ar.Spec.Execution.CRD)
	if err != nil {
		return ctrl.Result{}, fmt.Errorf("evaluate CRD execution: %w", err)
	}

	switch state {
	case actionexecution.Succeeded:
		return r.complete(
			ctx, ar,
			actionsv1alpha1.ActionRequestSucceeded,
			"CRDCompleted",
			"CRD execution completed successfully",
		)

	case actionexecution.Failed:
		return r.complete(
			ctx, ar,
			actionsv1alpha1.ActionRequestFailed,
			"CRDFailed",
			"CRD execution failed",
		)
	}

	if ar.Status.Phase != actionsv1alpha1.ActionRequestRunning {
		now := metav1.Now()
		base := ar.DeepCopy()
		ar.Status.Phase = actionsv1alpha1.ActionRequestRunning
		if ar.Status.QueuedAt == nil {
			ar.Status.QueuedAt = &now
		}
		if ar.Status.StartedAt == nil {
			ar.Status.StartedAt = &now
		}
		ar.Status.Reason = "CRDRunning"
		ar.Status.Message = "CRD execution is running"

		if err := r.Status().Patch(ctx, ar, client.MergeFrom(base)); err != nil {
			return ctrl.Result{}, fmt.Errorf("mark CRD running: %w", err)
		}
	}

	return ctrl.Result{RequeueAfter: 10 * time.Second}, nil
}
