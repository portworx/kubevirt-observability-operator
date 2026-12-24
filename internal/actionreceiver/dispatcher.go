package actionreceiver

import (
	"context"
	"fmt"

	actionsv1alpha1 "github.com/portworx/kubevirt-observability-operator/api/v1alpha1"
	"github.com/portworx/kubevirt-observability-operator/internal/actions"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// KubernetesDispatcher persists matching alerts as ActionRequests.
// It never executes actions directly.
type KubernetesDispatcher struct {
	Client client.Client

	// APIReader should be an uncached Kubernetes API reader.
	APIReader client.Reader
}

// Dispatch processes firing alerts using the configured actions.
// A failure is returned so Alertmanager can retry the notification.
func (d *KubernetesDispatcher) Dispatch(
	ctx context.Context,
	alerts []actions.Alert,
) error {
	if d == nil || d.Client == nil || d.APIReader == nil {
		return fmt.Errorf("action dispatcher clients are not configured")
	}

	configStore := &actions.Store{}
	configured, err := configStore.GetWithReader(ctx, d.APIReader)
	if err != nil {
		return fmt.Errorf("read action configuration: %w", err)
	}

	for _, alert := range alerts {
		if alert.Status != "firing" {
			continue
		}

		for _, action := range configured.Actions {
			if !actions.MatchesAlert(action, alert) {
				continue
			}

			request, err := BuildActionRequest(action, alert)
			if err != nil {
				return fmt.Errorf(
					"build ActionRequest for action %q: %w",
					action.Name,
					err,
				)
			}

			if err := d.persist(ctx, request); err != nil {
				return fmt.Errorf(
					"persist ActionRequest %s/%s: %w",
					request.Namespace,
					request.Name,
					err,
				)
			}
		}
	}

	return nil
}

func (d *KubernetesDispatcher) persist(
	ctx context.Context,
	request *actionsv1alpha1.ActionRequest,
) error {
	err := d.Client.Create(ctx, request)
	if err == nil {
		return nil
	}

	if !apierrors.IsAlreadyExists(err) {
		return err
	}

	// An existing name does not prove an identical occurrence.
	// Read the authoritative object before acknowledging replay.
	existing := &actionsv1alpha1.ActionRequest{}

	key := types.NamespacedName{
		Namespace: request.Namespace,
		Name:      request.Name,
	}

	if err := d.APIReader.Get(ctx, key, existing); err != nil {
		return fmt.Errorf("verify existing ActionRequest: %w", err)
	}

	if !sameOccurrence(existing, request) {
		return fmt.Errorf(
			"existing ActionRequest %s/%s has conflicting identity",
			request.Namespace,
			request.Name,
		)
	}

	// The execution snapshot may legitimately differ from the
	// current configuration. Never overwrite the existing request.
	return nil
}

func sameOccurrence(
	existing *actionsv1alpha1.ActionRequest,
	expected *actionsv1alpha1.ActionRequest,
) bool {
	if existing == nil || expected == nil {
		return false
	}

	a := existing.Spec
	b := expected.Spec

	return existing.Namespace == expected.Namespace &&
		existing.Name == expected.Name &&
		a.ActionName == b.ActionName &&
		a.Occurrence.AlertName == b.Occurrence.AlertName &&
		a.Occurrence.Fingerprint == b.Occurrence.Fingerprint &&
		a.Occurrence.StartsAt.Equal(&b.Occurrence.StartsAt) &&
		a.Occurrence.Namespace == b.Occurrence.Namespace &&
		a.Occurrence.VMName == b.Occurrence.VMName
}
