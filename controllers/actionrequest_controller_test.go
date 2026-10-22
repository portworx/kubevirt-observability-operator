package controllers

import (
	"context"
	"testing"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	actionsv1alpha1 "github.com/portworx/kubevirt-observability-operator/api/v1alpha1"
	"github.com/portworx/kubevirt-observability-operator/internal/actions"
	"github.com/portworx/kubevirt-observability-operator/internal/actionscheduler"
)

const (
	testActionNamespace = "kubevirt-observability-system"
	testActionName      = "restart-test"
)

func newActionTestScheme(t *testing.T) *runtime.Scheme {
	t.Helper()

	scheme := runtime.NewScheme()

	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatalf("add core scheme: %v", err)
	}

	if err := batchv1.AddToScheme(scheme); err != nil {
		t.Fatalf("add batch scheme: %v", err)
	}

	if err := actionsv1alpha1.AddToScheme(scheme); err != nil {
		t.Fatalf("add ActionRequest scheme: %v", err)
	}

	return scheme
}

func newTestActionRequest() *actionsv1alpha1.ActionRequest {
	return &actionsv1alpha1.ActionRequest{
		TypeMeta: metav1.TypeMeta{
			APIVersion: actionsv1alpha1.GroupVersion.String(),
			Kind:       "ActionRequest",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      testActionName,
			Namespace: testActionNamespace,
			UID:       types.UID("action-request-uid"),
		},
		Spec: actionsv1alpha1.ActionRequestSpec{
			ActionName:     "restart-survival-test",
			Scope:          actionsv1alpha1.ActionScopeResource,
			TimeoutSeconds: 600,
			Occurrence: actionsv1alpha1.AlertOccurrence{
				AlertName:   "TestAlert",
				Fingerprint: "restart-test-001",
				StartsAt: metav1.NewTime(
					time.Date(
						2026,
						10,
						7,
						21,
						25,
						0,
						0,
						time.UTC,
					),
				),
			},
			Execution: actionsv1alpha1.ActionExecutionSpec{
				Type: actionsv1alpha1.ActionTypeJob,
				Job: &actionsv1alpha1.JobExecutionSpec{
					Image: "registry.example.test/action:latest",
					Command: []string{
						"/bin/sh",
						"-c",
					},
					Args: []string{
						"sleep 300",
					},
				},
			},
		},
	}
}

func newActionReconciler(
	t *testing.T,
	objects ...client.Object,
) *ActionRequestReconciler {
	t.Helper()

	scheme := newActionTestScheme(t)

	fakeClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithStatusSubresource(
			&actionsv1alpha1.ActionRequest{},
			&batchv1.Job{},
		).
		WithObjects(objects...).
		Build()

	return &ActionRequestReconciler{
		Client: fakeClient,
	}
}

func reconcileAction(
	t *testing.T,
	r *ActionRequestReconciler,
) ctrl.Result {
	t.Helper()

	result, err := r.Reconcile(
		context.Background(),
		ctrl.Request{
			NamespacedName: types.NamespacedName{
				Namespace: testActionNamespace,
				Name:      testActionName,
			},
		},
	)

	if err != nil {
		t.Fatalf("reconcile ActionRequest: %v", err)
	}

	return result
}

func getTestActionRequest(
	t *testing.T,
	r *ActionRequestReconciler,
) *actionsv1alpha1.ActionRequest {
	t.Helper()

	actionRequest := &actionsv1alpha1.ActionRequest{}

	if err := r.Get(
		context.Background(),
		types.NamespacedName{
			Namespace: testActionNamespace,
			Name:      testActionName,
		},
		actionRequest,
	); err != nil {
		t.Fatalf("get ActionRequest: %v", err)
	}

	return actionRequest
}

func getTestJob(
	t *testing.T,
	r *ActionRequestReconciler,
) *batchv1.Job {
	t.Helper()

	job := &batchv1.Job{}

	if err := r.Get(
		context.Background(),
		types.NamespacedName{
			Namespace: testActionNamespace,
			Name:      actions.JobName(testActionName),
		},
		job,
	); err != nil {
		t.Fatalf("get action Job: %v", err)
	}

	return job
}

func TestActionRequestCreatesDeterministicJob(t *testing.T) {
	actionRequest := newTestActionRequest()
	r := newActionReconciler(t, actionRequest)

	reconcileAction(t, r)

	job := getTestJob(t, r)

	expectedName := actions.JobName(actionRequest.Name)

	if job.Name != expectedName {
		t.Fatalf(
			"expected Job %q, got %q",
			expectedName,
			job.Name,
		)
	}

	if job.Spec.ActiveDeadlineSeconds == nil {
		t.Fatal("expected activeDeadlineSeconds")
	}

	if *job.Spec.ActiveDeadlineSeconds !=
		actionRequest.Spec.TimeoutSeconds {
		t.Fatalf(
			"expected timeout %d, got %d",
			actionRequest.Spec.TimeoutSeconds,
			*job.Spec.ActiveDeadlineSeconds,
		)
	}

	if job.Spec.BackoffLimit == nil ||
		*job.Spec.BackoffLimit != 0 {
		t.Fatalf(
			"expected backoffLimit=0, got %v",
			job.Spec.BackoffLimit,
		)
	}

	if len(job.OwnerReferences) != 1 {
		t.Fatalf(
			"expected one owner reference, got %d",
			len(job.OwnerReferences),
		)
	}

	if job.OwnerReferences[0].UID != actionRequest.UID {
		t.Fatalf(
			"expected owner UID %q, got %q",
			actionRequest.UID,
			job.OwnerReferences[0].UID,
		)
	}
}

func TestActionRequestAdoptsExistingJobWithoutExecutionStatus(
	t *testing.T,
) {
	actionRequest := newTestActionRequest()

	jobName := actions.JobName(actionRequest.Name)

	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:      jobName,
			Namespace: testActionNamespace,
		},
		Status: batchv1.JobStatus{
			Active: 1,
		},
	}

	setTestJobOwner(job, actionRequest)

	r := newActionReconciler(
		t,
		actionRequest,
		job,
	)

	reconcileAction(t, r)

	updated := getTestActionRequest(t, r)

	if updated.Status.Execution == nil {
		t.Fatal(
			"expected existing Job to be adopted into status.execution",
		)
	}

	if updated.Status.Execution.Name != jobName {
		t.Fatalf(
			"expected execution Job %q, got %q",
			jobName,
			updated.Status.Execution.Name,
		)
	}

	var jobs batchv1.JobList

	if err := r.List(
		context.Background(),
		&jobs,
		client.InNamespace(testActionNamespace),
	); err != nil {
		t.Fatalf("list Jobs: %v", err)
	}

	if len(jobs.Items) != 1 {
		t.Fatalf(
			"expected exactly one Job after recovery, got %d",
			len(jobs.Items),
		)
	}
}

func TestActionRequestCompletedJobBecomesSucceeded(t *testing.T) {
	actionRequest := newTestActionRequest()

	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:      actions.JobName(actionRequest.Name),
			Namespace: testActionNamespace,
		},
		Status: batchv1.JobStatus{
			Conditions: []batchv1.JobCondition{
				{
					Type:   batchv1.JobComplete,
					Status: corev1.ConditionTrue,
				},
			},
		},
	}

	setTestJobOwner(job, actionRequest)

	r := newActionReconciler(
		t,
		actionRequest,
		job,
	)

	reconcileAction(t, r)

	updated := getTestActionRequest(t, r)

	if updated.Status.Phase !=
		actionsv1alpha1.ActionRequestSucceeded {
		t.Fatalf(
			"expected Succeeded, got %q",
			updated.Status.Phase,
		)
	}

	if updated.Status.CompletedAt == nil {
		t.Fatal("expected completedAt")
	}

	if updated.Status.Reason != "JobCompleted" {
		t.Fatalf(
			"expected JobCompleted reason, got %q",
			updated.Status.Reason,
		)
	}
}

func TestActionRequestFailedJobBecomesFailed(t *testing.T) {
	actionRequest := newTestActionRequest()

	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:      actions.JobName(actionRequest.Name),
			Namespace: testActionNamespace,
		},
		Status: batchv1.JobStatus{
			Conditions: []batchv1.JobCondition{
				{
					Type:   batchv1.JobFailed,
					Status: corev1.ConditionTrue,
				},
			},
		},
	}

	setTestJobOwner(job, actionRequest)

	r := newActionReconciler(
		t,
		actionRequest,
		job,
	)

	reconcileAction(t, r)

	updated := getTestActionRequest(t, r)

	if updated.Status.Phase !=
		actionsv1alpha1.ActionRequestFailed {
		t.Fatalf(
			"expected Failed, got %q",
			updated.Status.Phase,
		)
	}

	if updated.Status.CompletedAt == nil {
		t.Fatal("expected completedAt")
	}

	if updated.Status.Reason != "JobFailed" {
		t.Fatalf(
			"expected JobFailed reason, got %q",
			updated.Status.Reason,
		)
	}
}

func TestTerminalActionRequestDoesNotCreateJob(t *testing.T) {
	actionRequest := newTestActionRequest()
	actionRequest.Status.Phase =
		actionsv1alpha1.ActionRequestSucceeded

	r := newActionReconciler(t, actionRequest)

	reconcileAction(t, r)

	var jobs batchv1.JobList

	if err := r.List(
		context.Background(),
		&jobs,
		client.InNamespace(testActionNamespace),
	); err != nil {
		t.Fatalf("list Jobs: %v", err)
	}

	if len(jobs.Items) != 0 {
		t.Fatalf(
			"expected no Jobs for terminal ActionRequest, got %d",
			len(jobs.Items),
		)
	}
}

func TestActionJobUsesConfiguredServiceAccountAndEnvironment(
	t *testing.T,
) {
	actionRequest := newTestActionRequest()

	actionRequest.Spec.Execution.Job.ServiceAccountName =
		"diagnostics-runner"

	actionRequest.Spec.Execution.Job.Env = map[string]string{
		"VM_NAME":   "test-vm",
		"NAMESPACE": "test",
	}

	r := newActionReconciler(t, actionRequest)

	reconcileAction(t, r)

	job := getTestJob(t, r)

	if job.Spec.Template.Spec.ServiceAccountName !=
		"diagnostics-runner" {
		t.Fatalf(
			"expected service account %q, got %q",
			"diagnostics-runner",
			job.Spec.Template.Spec.ServiceAccountName,
		)
	}

	if len(job.Spec.Template.Spec.Containers) != 1 {
		t.Fatalf(
			"expected one container, got %d",
			len(job.Spec.Template.Spec.Containers),
		)
	}

	container := job.Spec.Template.Spec.Containers[0]

	gotEnv := map[string]string{}

	for _, env := range container.Env {
		gotEnv[env.Name] = env.Value
	}

	for name, expected := range actionRequest.Spec.Execution.Job.Env {
		if gotEnv[name] != expected {
			t.Fatalf(
				"expected env %s=%q, got %q",
				name,
				expected,
				gotEnv[name],
			)
		}
	}
}

func TestActionRequestWaitsUntilEligible(t *testing.T) {
	actionRequest := newTestActionRequest()

	future := metav1.NewTime(
		time.Now().Add(10 * time.Minute),
	)

	actionRequest.Status.EligibleAfter = &future

	r := newActionReconciler(t, actionRequest)

	result := reconcileAction(t, r)

	if result.RequeueAfter <= 0 {
		t.Fatalf(
			"expected positive requeue delay, got %s",
			result.RequeueAfter,
		)
	}

	var jobs batchv1.JobList

	if err := r.List(
		context.Background(),
		&jobs,
		client.InNamespace(testActionNamespace),
	); err != nil {
		t.Fatalf("list Jobs: %v", err)
	}

	if len(jobs.Items) != 0 {
		t.Fatalf(
			"expected no Job before eligibility, got %d",
			len(jobs.Items),
		)
	}
}

func TestActionRequestExecutesAfterEligibility(t *testing.T) {
	actionRequest := newTestActionRequest()

	past := metav1.NewTime(
		time.Now().Add(-time.Minute),
	)

	actionRequest.Status.EligibleAfter = &past

	r := newActionReconciler(t, actionRequest)

	reconcileAction(t, r)

	job := getTestJob(t, r)

	if job.Name != actions.JobName(actionRequest.Name) {
		t.Fatalf(
			"expected deterministic Job %q, got %q",
			actions.JobName(actionRequest.Name),
			job.Name,
		)
	}
}

func TestActionRequestRecoversExistingJobBeforeEligibility(t *testing.T) {
	actionRequest := newTestActionRequest()

	// Simulate an ActionRequest that is not yet eligible.
	future := metav1.NewTime(time.Now().Add(10 * time.Minute))
	actionRequest.Status.EligibleAfter = &future

	// Simulate a crash after Job creation but before status was persisted.
	jobName := actions.JobName(actionRequest.Name)

	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:      jobName,
			Namespace: testActionNamespace,
		},
		Status: batchv1.JobStatus{
			Active: 1,
		},
	}

	setTestJobOwner(job, actionRequest)

	r := newActionReconciler(t, actionRequest, job)

	reconcileAction(t, r)

	updated := getTestActionRequest(t, r)

	if updated.Status.Execution == nil {
		t.Fatal("expected existing Job to be recovered")
	}

	if updated.Status.Execution.Name != jobName {
		t.Fatalf(
			"expected Job %q, got %q",
			jobName,
			updated.Status.Execution.Name,
		)
	}

	if updated.Status.Phase != actionsv1alpha1.ActionRequestRunning {
		t.Fatalf(
			"expected Running, got %q",
			updated.Status.Phase,
		)
	}

	var jobs batchv1.JobList

	if err := r.List(
		context.Background(),
		&jobs,
		client.InNamespace(testActionNamespace),
	); err != nil {
		t.Fatalf("list Jobs: %v", err)
	}

	if len(jobs.Items) != 1 {
		t.Fatalf(
			"expected exactly one Job, got %d",
			len(jobs.Items),
		)
	}
}

func setTestJobOwner(
	job *batchv1.Job,
	actionRequest *actionsv1alpha1.ActionRequest,
) {
	controller := true
	blockDeletion := true

	job.OwnerReferences = []metav1.OwnerReference{
		{
			APIVersion:         actionsv1alpha1.GroupVersion.String(),
			Kind:               "ActionRequest",
			Name:               actionRequest.Name,
			UID:                actionRequest.UID,
			Controller:         &controller,
			BlockOwnerDeletion: &blockDeletion,
		},
	}
}

func TestActionRequestRejectsUnownedJob(t *testing.T) {
	actionRequest := newTestActionRequest()

	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:      actions.JobName(actionRequest.Name),
			Namespace: testActionNamespace,
		},
	}

	r := newActionReconciler(t, actionRequest, job)

	_, err := r.Reconcile(
		context.Background(),
		ctrl.Request{
			NamespacedName: types.NamespacedName{
				Namespace: testActionNamespace,
				Name:      testActionName,
			},
		},
	)

	if err == nil {
		t.Fatal("expected ownership conflict for unowned Job")
	}

	updated := getTestActionRequest(t, r)

	if updated.Status.Execution != nil {
		t.Fatal("must not adopt an unowned Job")
	}
}

// newScheduledActionReconciler creates a reconciler with a shared
// Kubernetes-backed admission store for scheduler integration tests.
func newScheduledActionReconciler(
	t *testing.T,
	objects ...client.Object,
) *ActionRequestReconciler {
	t.Helper()

	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      actionscheduler.DefaultConfigMap,
			Namespace: testActionNamespace,
		},
		Data: map[string]string{
			"state.json": `{"Active":[]}`,
		},
	}

	objects = append(objects, cm)

	r := newActionReconciler(t, objects...)

	r.Scheduler = &actionscheduler.Store{
		Client:    r.Client,
		Namespace: testActionNamespace,
	}

	return r
}

func TestActionRequestSchedulerInitialized(t *testing.T) {
	r := newScheduledActionReconciler(
		t,
		newTestActionRequest(),
	)

	if r.Scheduler == nil {
		t.Fatal("expected scheduler to be initialized")
	}

	if r.Scheduler.Client == nil {
		t.Fatal("expected scheduler Kubernetes client")
	}

	if r.Scheduler.Namespace != testActionNamespace {
		t.Fatalf(
			"unexpected scheduler namespace: %s",
			r.Scheduler.Namespace,
		)
	}
}

func TestActionRequestWaitsForClusterAdmission(t *testing.T) {
	ctx := context.Background()

	ar := newTestActionRequest()
	r := newScheduledActionReconciler(t, ar)

	cluster := actionscheduler.Admission{
		Namespace: testActionNamespace,
		Name:      "other-cluster-action",
		UID:       "cluster-uid",
		Scope:     actionscheduler.ScopeCluster,
	}

	if err := r.Scheduler.Acquire(ctx, cluster); err != nil {
		t.Fatal(err)
	}

	result, err := r.Reconcile(ctx, ctrl.Request{
		NamespacedName: types.NamespacedName{
			Namespace: ar.Namespace,
			Name:      ar.Name,
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	if result.RequeueAfter <= 0 {
		t.Fatal("expected requeue while cluster admission is held")
	}

	job := &batchv1.Job{}
	err = r.Get(ctx, types.NamespacedName{
		Namespace: ar.Namespace,
		Name:      actions.JobName(ar.Name),
	}, job)

	if !apierrors.IsNotFound(err) {
		t.Fatalf("expected no Job while admission blocked, got %v", err)
	}
}

func TestClusterActionWaitsForResourceAdmission(t *testing.T) {
	ctx := context.Background()

	ar := newTestActionRequest()
	ar.Spec.Scope = actionsv1alpha1.ActionScopeCluster

	r := newScheduledActionReconciler(t, ar)

	resource := actionscheduler.Admission{
		Namespace: testActionNamespace,
		Name:      "other-resource-action",
		UID:       "resource-uid",
		Scope:     actionscheduler.ScopeResource,
	}

	if err := r.Scheduler.Acquire(ctx, resource); err != nil {
		t.Fatal(err)
	}

	result, err := r.Reconcile(ctx, ctrl.Request{
		NamespacedName: types.NamespacedName{
			Namespace: ar.Namespace,
			Name:      ar.Name,
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	if result.RequeueAfter <= 0 {
		t.Fatal("expected cluster action to wait for resource admission")
	}

	job := &batchv1.Job{}
	err = r.Get(ctx, types.NamespacedName{
		Namespace: ar.Namespace,
		Name:      actions.JobName(ar.Name),
	}, job)

	if !apierrors.IsNotFound(err) {
		t.Fatalf("expected no Job while resource action is active, got %v", err)
	}

	state, err := r.Scheduler.GetState(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if len(state.Active) != 1 || state.Active[0] != resource {
		t.Fatalf("unexpected admission state: %+v", state.Active)
	}
}

func TestActionRequestRecoversReservedAdmission(t *testing.T) {
	ctx := context.Background()

	ar := newTestActionRequest()
	r := newScheduledActionReconciler(t, ar)

	request := actionscheduler.Admission{
		Namespace: ar.Namespace,
		Name:      ar.Name,
		UID:       string(ar.UID),
		Scope:     actionscheduler.Scope(ar.Spec.Scope),
	}

	if err := r.Scheduler.Acquire(ctx, request); err != nil {
		t.Fatal(err)
	}

	// Simulate a new controller instance after operator restart.
	restarted := &ActionRequestReconciler{
		Client: r.Client,
		Scheduler: &actionscheduler.Store{
			Client:    r.Client,
			Namespace: testActionNamespace,
		},
	}

	req := ctrl.Request{
		NamespacedName: types.NamespacedName{
			Namespace: ar.Namespace,
			Name:      ar.Name,
		},
	}

	if _, err := restarted.Reconcile(ctx, req); err != nil {
		t.Fatal(err)
	}

	jobName := actions.JobName(ar.Name)
	job := &batchv1.Job{}

	if err := restarted.Get(ctx, types.NamespacedName{
		Namespace: ar.Namespace,
		Name:      jobName,
	}, job); err != nil {
		t.Fatalf("expected Job after recovery: %v", err)
	}

	if !metav1.IsControlledBy(job, ar) {
		t.Fatal("recovered Job has incorrect owner")
	}

	// Reconciliation must not create a second Job.
	if _, err := restarted.Reconcile(ctx, req); err != nil {
		t.Fatal(err)
	}

	jobs := &batchv1.JobList{}
	if err := restarted.List(ctx, jobs,
		client.InNamespace(ar.Namespace)); err != nil {
		t.Fatal(err)
	}

	if len(jobs.Items) != 1 {
		t.Fatalf("expected exactly one Job, got %d", len(jobs.Items))
	}

	state, err := restarted.Scheduler.GetState(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if len(state.Active) != 1 || state.Active[0] != request {
		t.Fatalf("reservation was not preserved: %+v", state.Active)
	}
}

// A terminal ActionRequest without a reservation should reconcile normally.
func TestTerminalActionWithoutAdmission(t *testing.T) {
	ar := newTestActionRequest()
	ar.Status.Phase = actionsv1alpha1.ActionRequestFailed

	r := newScheduledActionReconciler(t, ar)

	reconcileAction(t, r)

	state, err := r.Scheduler.GetState(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	if len(state.Active) != 0 {
		t.Fatalf("expected no admissions, got %d", len(state.Active))
	}
}

// A completed Job must release its admission after terminal status is saved.
func TestTerminalActionReleasesAdmission(t *testing.T) {
	ctx := context.Background()

	ar := newTestActionRequest()
	r := newScheduledActionReconciler(t, ar)

	request := actionscheduler.Admission{
		Namespace: ar.Namespace,
		Name:      ar.Name,
		UID:       string(ar.UID),
		Scope:     actionscheduler.Scope(ar.Spec.Scope),
	}

	// First reconcile acquires admission and creates the Job.
	reconcileAction(t, r)

	state, err := r.Scheduler.GetState(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if len(state.Active) != 1 {
		t.Fatalf("expected one admission, got %d", len(state.Active))
	}

	if state.Active[0] != request {
		t.Fatalf("unexpected admission: %+v", state.Active[0])
	}

	job := getTestJob(t, r)

	job.Status.Conditions = []batchv1.JobCondition{
		{
			Type:   batchv1.JobComplete,
			Status: corev1.ConditionTrue,
		},
	}

	if err := r.Status().Update(ctx, job); err != nil {
		t.Fatal(err)
	}

	// Reconcile Job completion.
	reconcileAction(t, r)

	updated := getTestActionRequest(t, r)

	if updated.Status.Phase != actionsv1alpha1.ActionRequestSucceeded {
		t.Fatalf("expected Succeeded, got %s", updated.Status.Phase)
	}

	// Reconcile terminal ActionRequest to release admission.
	reconcileAction(t, r)

	state, err = r.Scheduler.GetState(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if len(state.Active) != 0 {
		t.Fatalf("expected admission released, got %+v", state.Active)
	}
}

// A running Job must retain its admission even if the ActionRequest
// has an inconsistent terminal status.
func TestTerminalActionPreservesRunningJobAdmission(t *testing.T) {
	ctx := context.Background()

	ar := newTestActionRequest()
	r := newScheduledActionReconciler(t, ar)

	reconcileAction(t, r)

	updated := getTestActionRequest(t, r)
	updated.Status.Phase = actionsv1alpha1.ActionRequestSucceeded

	if err := r.Status().Update(ctx, updated); err != nil {
		t.Fatal(err)
	}

	// Job remains nonterminal.
	_, err := r.Reconcile(ctx, ctrl.Request{
		NamespacedName: types.NamespacedName{
			Namespace: ar.Namespace,
			Name:      ar.Name,
		},
	})

	if err == nil {
		t.Fatal("expected unsafe release to be rejected")
	}

	state, err := r.Scheduler.GetState(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if len(state.Active) != 1 {
		t.Fatalf("expected admission preserved, got %d", len(state.Active))
	}
}

func TestActionRequestAutomaticallySchedulesAdmissionCleanup(t *testing.T) {
	ctx := context.Background()

	ar := newTestActionRequest()
	r := newScheduledActionReconciler(t, ar)

	// Create the Job and acquire admission.
	reconcileAction(t, r)

	job := getTestJob(t, r)
	job.Status.Conditions = []batchv1.JobCondition{
		{
			Type:   batchv1.JobComplete,
			Status: corev1.ConditionTrue,
		},
	}

	if err := r.Status().Update(ctx, job); err != nil {
		t.Fatal(err)
	}

	// First reconciliation persists terminal status.
	result := reconcileAction(t, r)

	if result.RequeueAfter <= 0 {
		t.Fatal("expected requeue for terminal admission cleanup")
	}

	updated := getTestActionRequest(t, r)

	if updated.Status.Phase != actionsv1alpha1.ActionRequestSucceeded {
		t.Fatalf("expected Succeeded, got %s", updated.Status.Phase)
	}

	// Next reconciliation releases admission.
	reconcileAction(t, r)

	state, err := r.Scheduler.GetState(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if len(state.Active) != 0 {
		t.Fatalf("expected admission released, got %+v", state.Active)
	}

	// Repeated reconciliation must remain safe.
	reconcileAction(t, r)

	state, err = r.Scheduler.GetState(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if len(state.Active) != 0 {
		t.Fatalf("admission unexpectedly recreated: %+v", state.Active)
	}
}
