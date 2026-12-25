package actionscheduler

import (
	"context"
	"errors"
	"testing"

	actionsv1alpha1 "github.com/portworx/kubevirt-observability-operator/api/v1alpha1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestReleaseCompleted(t *testing.T) {
	tests := []struct {
		name         string
		phase        actionsv1alpha1.ActionRequestPhase
		jobCondition batchv1.JobConditionType
		jobStatus    corev1.ConditionStatus
		missingJob   bool
		missingAR    bool
		wrongOwner   bool
		wrongUID     bool
		wantRelease  bool
	}{
		{
			name:         "completed Job and succeeded ActionRequest",
			phase:        actionsv1alpha1.ActionRequestSucceeded,
			jobCondition: batchv1.JobComplete,
			jobStatus:    corev1.ConditionTrue,
			wantRelease:  true,
		},
		{
			name:         "failed Job and failed ActionRequest",
			phase:        actionsv1alpha1.ActionRequestFailed,
			jobCondition: batchv1.JobFailed,
			jobStatus:    corev1.ConditionTrue,
			wantRelease:  true,
		},
		{
			name:         "running ActionRequest",
			phase:        actionsv1alpha1.ActionRequestRunning,
			jobCondition: batchv1.JobComplete,
			jobStatus:    corev1.ConditionTrue,
		},
		{
			name:         "running Job",
			phase:        actionsv1alpha1.ActionRequestSucceeded,
			jobCondition: batchv1.JobComplete,
			jobStatus:    corev1.ConditionFalse,
		},
		{
			name:       "missing Job",
			phase:      actionsv1alpha1.ActionRequestSucceeded,
			missingJob: true,
		},
		{
			name:      "missing ActionRequest",
			missingAR: true,
		},
		{
			name:         "wrong Job owner",
			phase:        actionsv1alpha1.ActionRequestSucceeded,
			jobCondition: batchv1.JobComplete,
			jobStatus:    corev1.ConditionTrue,
			wrongOwner:   true,
		},
		{
			name:         "wrong ActionRequest UID",
			phase:        actionsv1alpha1.ActionRequestSucceeded,
			jobCondition: batchv1.JobComplete,
			jobStatus:    corev1.ConditionTrue,
			wrongUID:     true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()

			scheme := runtime.NewScheme()
			if err := corev1.AddToScheme(scheme); err != nil {
				t.Fatal(err)
			}
			if err := batchv1.AddToScheme(scheme); err != nil {
				t.Fatal(err)
			}
			if err := actionsv1alpha1.AddToScheme(scheme); err != nil {
				t.Fatal(err)
			}

			request := Admission{
				Namespace: "test",
				Name:      "action-a",
				UID:       "uid-a",
				Scope:     ScopeCluster,
			}

			ar := &actionsv1alpha1.ActionRequest{
				ObjectMeta: metav1.ObjectMeta{
					Namespace: request.Namespace,
					Name:      request.Name,
					UID:       types.UID(request.UID),
				},
				Status: actionsv1alpha1.ActionRequestStatus{
					Phase: tt.phase,
					Execution: &actionsv1alpha1.ActionExecutionReference{
						APIVersion: batchv1.SchemeGroupVersion.String(),
						Kind:       "Job",
						Namespace:  request.Namespace,
						Name:       "action-job",
					},
				},
			}

			if tt.wrongUID {
				ar.UID = types.UID("different-uid")
			}

			job := &batchv1.Job{
				ObjectMeta: metav1.ObjectMeta{
					Namespace: request.Namespace,
					Name:      "action-job",
				},
			}

			ownerUID := ar.UID
			if tt.wrongOwner {
				ownerUID = types.UID("wrong-owner")
			}

			controller := true
			job.OwnerReferences = []metav1.OwnerReference{
				{
					APIVersion: actionsv1alpha1.GroupVersion.String(),
					Kind:       "ActionRequest",
					Name:       ar.Name,
					UID:        ownerUID,
					Controller: &controller,
				},
			}

			if tt.jobCondition != "" {
				job.Status.Conditions = []batchv1.JobCondition{
					{
						Type:   tt.jobCondition,
						Status: tt.jobStatus,
					},
				}
			}

			objects := []client.Object{}

			if !tt.missingAR {
				objects = append(objects, ar)
			}
			if !tt.missingJob {
				objects = append(objects, job)
			}

			// The scheduler requires an explicitly initialized admission store.
			objects = append(objects, &corev1.ConfigMap{
				ObjectMeta: metav1.ObjectMeta{
					Name:      DefaultConfigMap,
					Namespace: DefaultNamespace,
				},
				Data: map[string]string{
					stateKey: `{"Active":[]}`,
				},
			})

			k8sClient := fake.NewClientBuilder().
				WithScheme(scheme).
				WithObjects(objects...).
				Build()

			store := &Store{
				Client:    k8sClient,
				Namespace: DefaultNamespace,
			}

			if err := store.Acquire(ctx, request); err != nil {
				t.Fatal(err)
			}

			err := store.ReleaseCompleted(ctx, request)

			if tt.wantRelease {
				if err != nil {
					t.Fatalf("expected release success: %v", err)
				}
			} else if !errors.Is(err, ErrReleaseNotSafe) {
				t.Fatalf("expected ErrReleaseNotSafe, got %v", err)
			}

			// Releasing an already completed action twice must be safe.
			if tt.wantRelease {
				if err := store.ReleaseCompleted(ctx, request); err != nil {
					t.Fatalf("second release failed: %v", err)
				}
			}

			state, err := store.GetState(ctx)
			if err != nil {
				t.Fatal(err)
			}

			wantCount := 1
			if tt.wantRelease {
				wantCount = 0
			}

			if len(state.Active) != wantCount {
				t.Fatalf(
					"expected %d admissions, got %d",
					wantCount,
					len(state.Active),
				)
			}
		})
	}
}
