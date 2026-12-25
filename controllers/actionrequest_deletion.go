package controllers

import (
	"context"
	"fmt"
	"time"

	actionsv1alpha1 "github.com/portworx/kubevirt-observability-operator/api/v1alpha1"
	"github.com/portworx/kubevirt-observability-operator/internal/actionexecution"
	"github.com/portworx/kubevirt-observability-operator/internal/actionscheduler"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

func (r *ActionRequestReconciler) reconcileActionRequestDeletion(
	ctx context.Context,
	ar *actionsv1alpha1.ActionRequest,
) (ctrl.Result, error) {
	if !controllerutil.ContainsFinalizer(ar, actionRequestFinalizer) {
		return ctrl.Result{}, nil
	}

	if ar.Spec.Execution.Type != actionsv1alpha1.ActionTypeCRD {
		return ctrl.Result{}, fmt.Errorf(
			"deletion of non-CRD ActionRequest with execution finalizer is unsupported",
		)
	}

	if r.Scheduler == nil || r.APIReader == nil {
		return ctrl.Result{}, fmt.Errorf(
			"deletion requires scheduler and uncached APIReader",
		)
	}

	if ar.Spec.Execution.CRD == nil {
		return ctrl.Result{}, fmt.Errorf(
			"deleting CRD ActionRequest has no CRD specification",
		)
	}

	expected, err := buildActionCRD(ar)
	if err != nil {
		return ctrl.Result{}, fmt.Errorf("build expected CRD: %w", err)
	}

	request := actionscheduler.Admission{
		Namespace: ar.Namespace,
		Name:      ar.Name,
		UID:       string(ar.UID),
		Scope:     actionscheduler.Scope(ar.Spec.Scope),
	}

	admitted, err := r.Scheduler.HasAdmission(ctx, request)
	if err != nil {
		return ctrl.Result{}, fmt.Errorf("check deletion admission: %w", err)
	}

	obj := &unstructured.Unstructured{}
	obj.SetAPIVersion(expected.GetAPIVersion())
	obj.SetKind(expected.GetKind())

	key := types.NamespacedName{
		Namespace: expected.GetNamespace(),
		Name:      expected.GetName(),
	}

	err = r.APIReader.Get(ctx, key, obj)

	if apierrors.IsNotFound(err) {
		if admitted || ar.Status.Execution != nil {
			return ctrl.Result{}, fmt.Errorf(
				"cannot delete ActionRequest: execution resource missing with admission or execution history",
			)
		}

		return r.removeActionRequestFinalizer(ctx, ar)
	}

	if err != nil {
		return ctrl.Result{}, fmt.Errorf("read execution during deletion: %w", err)
	}

	if err := actionexecution.VerifyCRDIdentity(ar, obj); err != nil {
		return ctrl.Result{}, fmt.Errorf("verify deletion CRD identity: %w", err)
	}

	if !admitted {
		return ctrl.Result{}, fmt.Errorf(
			"cannot delete ActionRequest: CRD exists without admission",
		)
	}

	state, err := actionexecution.EvaluateCRD(obj, ar.Spec.Execution.CRD)
	if err != nil {
		return ctrl.Result{}, fmt.Errorf("evaluate deletion CRD: %w", err)
	}

	if state != actionexecution.Succeeded &&
		state != actionexecution.Failed {
		return ctrl.Result{RequeueAfter: 10 * time.Second}, nil
	}

	// Verify that any persisted execution reference matches the
	// exact diagnostic being evaluated.
	expectedRef := &actionsv1alpha1.ActionExecutionReference{
		APIVersion: obj.GetAPIVersion(),
		Kind:       obj.GetKind(),
		Namespace:  obj.GetNamespace(),
		Name:       obj.GetName(),
	}

	if ref := ar.Status.Execution; ref != nil {
		if ref.APIVersion != expectedRef.APIVersion ||
			ref.Kind != expectedRef.Kind ||
			ref.Namespace != expectedRef.Namespace ||
			ref.Name != expectedRef.Name {
			return ctrl.Result{}, fmt.Errorf(
				"deletion execution reference mismatch",
			)
		}
	}

	// Never rewrite an already recorded terminal outcome.
	// A mismatch between ActionRequest and CRD status is unsafe.
	switch ar.Status.Phase {
	case actionsv1alpha1.ActionRequestSucceeded:
		if state != actionexecution.Succeeded {
			return ctrl.Result{}, fmt.Errorf(
				"ActionRequest succeeded but CRD execution did not",
			)
		}

	case actionsv1alpha1.ActionRequestFailed:
		if state != actionexecution.Failed {
			return ctrl.Result{}, fmt.Errorf(
				"ActionRequest failed but CRD execution did not",
			)
		}
	}

	// Preserve a previously recorded timeout.
	wantPhase := ar.Status.Phase
	if wantPhase != actionsv1alpha1.ActionRequestTimedOut {
		wantPhase = actionsv1alpha1.ActionRequestSucceeded
		if state == actionexecution.Failed {
			wantPhase = actionsv1alpha1.ActionRequestFailed
		}
	}

	if ar.Status.Execution == nil || ar.Status.Phase != wantPhase {
		base := ar.DeepCopy()
		ar.Status.Execution = expectedRef
		ar.Status.Phase = wantPhase

		if err := r.Status().Patch(ctx, ar, client.MergeFrom(base)); err != nil {
			return ctrl.Result{}, fmt.Errorf(
				"persist terminal deletion status: %w", err,
			)
		}

		return ctrl.Result{RequeueAfter: time.Second}, nil
	}

	if err := r.releaseActionAdmission(ctx, ar); err != nil {
		return ctrl.Result{}, err
	}

	return r.removeActionRequestFinalizer(ctx, ar)
}

func (r *ActionRequestReconciler) removeActionRequestFinalizer(
	ctx context.Context,
	ar *actionsv1alpha1.ActionRequest,
) (ctrl.Result, error) {
	base := ar.DeepCopy()
	controllerutil.RemoveFinalizer(ar, actionRequestFinalizer)

	if err := r.Patch(ctx, ar, client.MergeFrom(base)); err != nil {
		return ctrl.Result{}, fmt.Errorf(
			"remove ActionRequest finalizer: %w", err,
		)
	}

	return ctrl.Result{}, nil
}
