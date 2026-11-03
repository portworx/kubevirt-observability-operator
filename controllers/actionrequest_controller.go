package controllers

import (
	"context"
	"errors"
	"fmt"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	actionsv1alpha1 "github.com/portworx/kubevirt-observability-operator/api/v1alpha1"
	"github.com/portworx/kubevirt-observability-operator/internal/actions"
	"github.com/portworx/kubevirt-observability-operator/internal/actionscheduler"
)

const actionJobContainerName = "action"

// ActionRequestReconciler executes durable ActionRequests.
//
// ActionRequest is the persistent queue/state record. Kubernetes Job is the
// persistent execution record for job-backed actions.
type ActionRequestReconciler struct {
	client.Client
	Scheduler *actionscheduler.Store
	APIReader client.Reader
}

func (r *ActionRequestReconciler) Reconcile(
	ctx context.Context,
	req ctrl.Request,
) (ctrl.Result, error) {
	actionRequest := &actionsv1alpha1.ActionRequest{}

	if err := r.Get(ctx, req.NamespacedName, actionRequest); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}

		return ctrl.Result{}, err
	}

	if actionRequest.DeletionTimestamp != nil {
		return r.reconcileActionRequestDeletion(ctx, actionRequest)
	}

	switch actionRequest.Status.Phase {
	case actionsv1alpha1.ActionRequestSucceeded,
		actionsv1alpha1.ActionRequestFailed,
		actionsv1alpha1.ActionRequestTimedOut,
		actionsv1alpha1.ActionRequestSkipped:
		if r.Scheduler != nil {
			if err := r.releaseActionAdmission(ctx, actionRequest); err != nil {
				return ctrl.Result{}, err
			}
		}
		return ctrl.Result{}, nil
	}

	if actionRequest.Spec.Execution.Type == actionsv1alpha1.ActionTypeCRD {
		if actionRequest.Spec.Execution.CRD == nil {
			return ctrl.Result{}, fmt.Errorf(
				"CRD execution configuration is missing",
			)
		}

		return r.reconcileCRD(ctx, actionRequest)
	}

	if actionRequest.Spec.Execution.Type != actionsv1alpha1.ActionTypeJob {
		return ctrl.Result{}, fmt.Errorf(
			"unsupported ActionRequest execution type %q",
			actionRequest.Spec.Execution.Type,
		)
	}

	if actionRequest.Spec.Execution.Job == nil {
		return r.fail(
			ctx,
			actionRequest,
			"InvalidExecution",
			"job execution configuration is missing",
		)
	}

	return r.reconcileJob(ctx, actionRequest)
}

func (r *ActionRequestReconciler) reconcileJob(
	ctx context.Context,
	actionRequest *actionsv1alpha1.ActionRequest,
) (ctrl.Result, error) {
	jobName := actions.JobName(actionRequest.Name)

	job := &batchv1.Job{}

	err := r.Get(
		ctx,
		types.NamespacedName{
			Namespace: actionRequest.Namespace,
			Name:      jobName,
		},
		job,
	)

	switch {
	case apierrors.IsNotFound(err):
		// Existing Jobs are recovered before applying scheduling rules.
		// Only new executions must wait for EligibleAfter.
		if result, waiting := waitForEligibility(
			actionRequest,
			time.Now(),
		); waiting {
			return result, nil
		}

		// Reserve admission before creating a new execution Job.
		if r.Scheduler != nil {
			request := actionscheduler.Admission{
				Namespace: actionRequest.Namespace,
				Name:      actionRequest.Name,
				UID:       string(actionRequest.UID),
				Scope:     actionscheduler.Scope(actionRequest.Spec.Scope),
			}

			if err := r.Scheduler.Acquire(ctx, request); err != nil {
				if errors.Is(err, actionscheduler.ErrConflict) {
					return ctrl.Result{
						RequeueAfter: 10 * time.Second,
					}, nil
				}

				return ctrl.Result{}, fmt.Errorf(
					"acquire action admission: %w",
					err,
				)
			}
		}

		return r.createJob(ctx, actionRequest, jobName)

	case err != nil:
		return ctrl.Result{}, fmt.Errorf(
			"get action Job %s/%s: %w",
			actionRequest.Namespace,
			jobName,
			err,
		)
	}

	// An existing Job must belong to this exact ActionRequest UID.
	// Never adopt unrelated or stale Jobs with the same name.
	if !metav1.IsControlledBy(job, actionRequest) {
		return ctrl.Result{}, fmt.Errorf(
			"action Job %s/%s is not controlled by ActionRequest %s (UID %s)",
			job.Namespace,
			job.Name,
			actionRequest.Name,
			actionRequest.UID,
		)
	}

	if err := r.ensureExecutionReference(
		ctx,
		actionRequest,
		job,
	); err != nil {
		return ctrl.Result{}, err
	}

	if jobComplete(job) {
		return r.complete(
			ctx,
			actionRequest,
			actionsv1alpha1.ActionRequestSucceeded,
			"JobCompleted",
			"action Job completed successfully",
		)
	}

	if jobFailed(job) {
		return r.complete(
			ctx,
			actionRequest,
			actionsv1alpha1.ActionRequestFailed,
			"JobFailed",
			"action Job failed",
		)
	}

	if actionRequest.Status.Phase != actionsv1alpha1.ActionRequestRunning {
		now := metav1.Now()

		base := actionRequest.DeepCopy()

		actionRequest.Status.Phase =
			actionsv1alpha1.ActionRequestRunning

		if actionRequest.Status.QueuedAt == nil {
			actionRequest.Status.QueuedAt = &now
		}

		if actionRequest.Status.StartedAt == nil {
			actionRequest.Status.StartedAt = &now
		}

		actionRequest.Status.Reason = "JobRunning"
		actionRequest.Status.Message = "action Job is running"

		if err := r.Status().Patch(
			ctx,
			actionRequest,
			client.MergeFrom(base),
		); err != nil {
			return ctrl.Result{}, err
		}
	}

	return ctrl.Result{
		RequeueAfter: 10 * time.Second,
	}, nil
}

func (r *ActionRequestReconciler) createJob(
	ctx context.Context,
	actionRequest *actionsv1alpha1.ActionRequest,
	jobName string,
) (ctrl.Result, error) {
	spec := actionRequest.Spec.Execution.Job

	timeout := actionRequest.Spec.TimeoutSeconds
	if timeout <= 0 {
		return r.fail(
			ctx,
			actionRequest,
			"InvalidTimeout",
			"timeoutSeconds must be greater than zero",
		)
	}

	env := make([]corev1.EnvVar, 0, len(spec.Env))

	for name, value := range spec.Env {
		env = append(
			env,
			corev1.EnvVar{
				Name:  name,
				Value: value,
			},
		)
	}

	backoffLimit := int32(0)

	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:      jobName,
			Namespace: actionRequest.Namespace,
			Labels: map[string]string{
				"app.kubernetes.io/managed-by":             "kubevirt-observability-operator",
				"kubevirt-observability.io/action-request": actionRequest.Name,
				"kubevirt-observability.io/action-name":    actionRequest.Spec.ActionName,
			},
		},

		Spec: batchv1.JobSpec{
			BackoffLimit:          &backoffLimit,
			ActiveDeadlineSeconds: &timeout,

			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: map[string]string{
						"kubevirt-observability.io/action-request": actionRequest.Name,
					},
				},

				Spec: corev1.PodSpec{
					RestartPolicy:      corev1.RestartPolicyNever,
					ServiceAccountName: spec.ServiceAccountName,

					Containers: []corev1.Container{
						{
							Name:    actionJobContainerName,
							Image:   spec.Image,
							Command: append([]string(nil), spec.Command...),
							Args:    append([]string(nil), spec.Args...),
							Env:     env,
						},
					},
				},
			},
		},
	}

	if err := ctrl.SetControllerReference(
		actionRequest,
		job,
		r.Scheme(),
	); err != nil {
		return ctrl.Result{}, fmt.Errorf(
			"set ActionRequest owner reference: %w",
			err,
		)
	}

	if err := r.Create(ctx, job); err != nil {
		// Another reconcile may have created the deterministic Job between
		// our GET and CREATE. Treat AlreadyExists as recovery, not failure.
		if !apierrors.IsAlreadyExists(err) {
			return ctrl.Result{}, fmt.Errorf(
				"create action Job %s/%s: %w",
				actionRequest.Namespace,
				jobName,
				err,
			)
		}
	}

	return ctrl.Result{
		RequeueAfter: time.Second,
	}, nil
}

func (r *ActionRequestReconciler) ensureExecutionReference(
	ctx context.Context,
	actionRequest *actionsv1alpha1.ActionRequest,
	job *batchv1.Job,
) error {
	expected := &actionsv1alpha1.ActionExecutionReference{
		APIVersion: batchv1.SchemeGroupVersion.String(),
		Kind:       "Job",
		Namespace:  job.Namespace,
		Name:       job.Name,
	}

	current := actionRequest.Status.Execution

	if current != nil &&
		current.APIVersion == expected.APIVersion &&
		current.Kind == expected.Kind &&
		current.Namespace == expected.Namespace &&
		current.Name == expected.Name {
		return nil
	}

	base := actionRequest.DeepCopy()
	actionRequest.Status.Execution = expected

	return r.Status().Patch(
		ctx,
		actionRequest,
		client.MergeFrom(base),
	)
}

func (r *ActionRequestReconciler) fail(
	ctx context.Context,
	actionRequest *actionsv1alpha1.ActionRequest,
	reason string,
	message string,
) (ctrl.Result, error) {
	return r.complete(
		ctx,
		actionRequest,
		actionsv1alpha1.ActionRequestFailed,
		reason,
		message,
	)
}

func (r *ActionRequestReconciler) complete(
	ctx context.Context,
	actionRequest *actionsv1alpha1.ActionRequest,
	phase actionsv1alpha1.ActionRequestPhase,
	reason string,
	message string,
) (ctrl.Result, error) {
	now := metav1.Now()

	base := actionRequest.DeepCopy()

	actionRequest.Status.Phase = phase
	actionRequest.Status.CompletedAt = &now
	actionRequest.Status.Reason = reason
	actionRequest.Status.Message = message

	if err := r.Status().Patch(
		ctx,
		actionRequest,
		client.MergeFrom(base),
	); err != nil {
		return ctrl.Result{}, err
	}

	// Terminal status is persisted. Schedule another reconciliation
	// so the admission can be safely released.
	if r.Scheduler != nil {
		return ctrl.Result{
			RequeueAfter: time.Second,
		}, nil
	}

	return ctrl.Result{}, nil
}

func jobComplete(job *batchv1.Job) bool {
	for _, condition := range job.Status.Conditions {
		if condition.Type == batchv1.JobComplete &&
			condition.Status == corev1.ConditionTrue {
			return true
		}
	}

	return false
}

func jobFailed(job *batchv1.Job) bool {
	for _, condition := range job.Status.Conditions {
		if condition.Type == batchv1.JobFailed &&
			condition.Status == corev1.ConditionTrue {
			return true
		}
	}

	return false
}

func (r *ActionRequestReconciler) SetupWithManager(
	mgr ctrl.Manager,
) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&actionsv1alpha1.ActionRequest{}).
		Owns(&batchv1.Job{}).
		Complete(r)
}

func waitForEligibility(
	actionRequest *actionsv1alpha1.ActionRequest,
	now time.Time,
) (ctrl.Result, bool) {
	if actionRequest.Status.EligibleAfter == nil {
		return ctrl.Result{}, false
	}

	eligibleAt := actionRequest.Status.EligibleAfter.Time

	if !now.Before(eligibleAt) {
		return ctrl.Result{}, false
	}

	return ctrl.Result{
		RequeueAfter: eligibleAt.Sub(now),
	}, true
}
