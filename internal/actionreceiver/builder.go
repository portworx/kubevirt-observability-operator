package actionreceiver

import (
	"encoding/json"
	"fmt"
	"strings"

	actionsv1alpha1 "github.com/portworx/kubevirt-observability-operator/api/v1alpha1"
	"github.com/portworx/kubevirt-observability-operator/internal/actions"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/validation"
)

// BuildActionRequest constructs a durable snapshot without persisting it.
func BuildActionRequest(
	action actions.Action,
	alert actions.Alert,
) (*actionsv1alpha1.ActionRequest, error) {
	if err := actions.ValidateAction(action); err != nil {
		return nil, fmt.Errorf("invalid action: %w", err)
	}

	if !actions.MatchesAlert(action, alert) {
		return nil, fmt.Errorf("action does not match firing alert")
	}

	if strings.TrimSpace(alert.Fingerprint) == "" {
		return nil, fmt.Errorf("alert fingerprint is required")
	}

	if alert.StartsAt.IsZero() {
		return nil, fmt.Errorf("alert startsAt is required")
	}

	namespace := strings.TrimSpace(alert.Labels["namespace"])
	if problems := validation.IsDNS1123Label(namespace); len(problems) > 0 {
		return nil, fmt.Errorf(
			"invalid alert namespace %q: %s",
			namespace,
			strings.Join(problems, ", "),
		)
	}

	vmName := strings.TrimSpace(alert.Labels["vm_name"])

	timeoutSeconds := int64(action.Timeout.Seconds())
	if timeoutSeconds <= 0 {
		return nil, fmt.Errorf("action timeout must be at least one second")
	}

	request := &actionsv1alpha1.ActionRequest{
		ObjectMeta: metav1.ObjectMeta{
			Name: actions.ActionRequestName(
				action.Name,
				alert.Fingerprint,
				alert.StartsAt,
			),
			Namespace: namespace,
		},
		Spec: actionsv1alpha1.ActionRequestSpec{
			ActionName:     action.Name,
			Scope:          actionsv1alpha1.ActionScope(action.Scope),
			TimeoutSeconds: timeoutSeconds,
			Occurrence: actionsv1alpha1.AlertOccurrence{
				AlertName:   alert.Name,
				Fingerprint: alert.Fingerprint,
				StartsAt:    metav1.NewTime(alert.StartsAt),
				Namespace:   namespace,
				VMName:      vmName,
			},
			Execution: actionsv1alpha1.ActionExecutionSpec{
				Type: actionsv1alpha1.ActionType(action.Type),
			},
		},
	}

	switch action.Type {
	case actions.TypeJob:
		env := make(map[string]string, len(action.Job.Env))
		for key, value := range action.Job.Env {
			env[key] = value
		}

		request.Spec.Execution.Job = &actionsv1alpha1.JobExecutionSpec{
			Image:              action.Job.Image,
			Command:            append([]string(nil), action.Job.Command...),
			Args:               append([]string(nil), action.Job.Args...),
			ServiceAccountName: action.Job.ServiceAccountName,
			Env:                env,
		}

	case actions.TypeCRD:
		template, err := json.Marshal(action.CRD.Template)
		if err != nil {
			return nil, fmt.Errorf("marshal CRD template: %w", err)
		}

		request.Spec.Execution.CRD = &actionsv1alpha1.CRDExecutionSpec{
			APIVersion: action.CRD.APIVersion,
			Kind:       action.CRD.Kind,
			Namespace:  action.CRD.Namespace,
			Template: runtime.RawExtension{
				Raw: template,
			},
			Completion: actionsv1alpha1.CRDCompletionSpec{
				Field: action.CRD.Completion.Field,
				SuccessValues: append(
					[]string(nil),
					action.CRD.Completion.SuccessValues...,
				),
				FailureValues: append(
					[]string(nil),
					action.CRD.Completion.FailureValues...,
				),
			},
		}

	default:
		return nil, fmt.Errorf("unsupported action type %q", action.Type)
	}

	return request, nil
}
