package actionscheduler

import (
	"context"
	"errors"
	"fmt"

	actionsv1alpha1 "github.com/portworx/kubevirt-observability-operator/api/v1alpha1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

var ErrRecoveryRequired = errors.New(
	"existing action executions require admission recovery",
)

// Initialize creates the admission ConfigMap only on a fresh installation.
// It never resets an existing store or silently discards executions.
//
// Call this before starting the ActionRequest controller.
func (s *Store) Initialize(ctx context.Context) error {
	if s == nil || s.Client == nil {
		return fmt.Errorf("admission store client is not configured")
	}

	if s.APIReader == nil {
		return fmt.Errorf(
			"admission startup requires an uncached APIReader",
		)
	}

	cm := &corev1.ConfigMap{}
	key := s.key()

	err := s.APIReader.Get(ctx, key, cm)
	switch {
	case err == nil:
		_, err := decodeState(cm)
		if err != nil {
			return fmt.Errorf("invalid existing admission store: %w", err)
		}
		return nil

	case !apierrors.IsNotFound(err):
		return fmt.Errorf("read admission store: %w", err)
	}

	if s.APIReader == nil {
		return fmt.Errorf(
			"execution history requires an uncached APIReader",
		)
	}

	// A missing store is safe to initialize only when there is
	// no existing execution history.
	requests := &actionsv1alpha1.ActionRequestList{}
	if err := s.APIReader.List(ctx, requests); err != nil {
		return fmt.Errorf("list ActionRequests: %w", err)
	}

	if len(requests.Items) != 0 {
		return fmt.Errorf(
			"%w: found %d ActionRequests",
			ErrRecoveryRequired,
			len(requests.Items),
		)
	}

	// Check Jobs by owner reference rather than relying exclusively
	// on labels, because older Jobs may not have current labels.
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

		// Detect Jobs created by this implementation even if their
		// owner reference has been lost.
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
		return fmt.Errorf("check CRD execution history: %w", err)
	}

	raw, err := encodeState(State{Active: []Admission{}})
	if err != nil {
		return err
	}

	newCM := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      key.Name,
			Namespace: key.Namespace,
		},
		Data: map[string]string{
			stateKey: raw,
		},
	}

	if err := s.Client.Create(ctx, newCM); err != nil {
		if apierrors.IsAlreadyExists(err) {
			// Another initializer may have created the store.
			// Validate its contents instead of overwriting it.
			return s.Initialize(ctx)
		}

		return fmt.Errorf("create admission store: %w", err)
	}

	return nil
}
