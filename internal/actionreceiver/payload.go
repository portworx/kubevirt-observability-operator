package actionreceiver

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/portworx/kubevirt-observability-operator/internal/actions"
	"k8s.io/apimachinery/pkg/util/validation"
)

// Notification represents the Alertmanager webhook payload.
type Notification struct {
	Version  string `json:"version"`
	Status   string `json:"status"`
	Receiver string `json:"receiver"`
	Alerts   []struct {
		Status      string            `json:"status"`
		Labels      map[string]string `json:"labels"`
		Annotations map[string]string `json:"annotations"`
		StartsAt    time.Time         `json:"startsAt"`
		EndsAt      time.Time         `json:"endsAt"`
		Fingerprint string            `json:"fingerprint"`
	} `json:"alerts"`
}

// ParseNotification validates and normalizes firing alerts.
// Resolved alerts are intentionally excluded from action execution.
func ParseNotification(data []byte) ([]actions.Alert, error) {
	var notification Notification
	if err := json.Unmarshal(data, &notification); err != nil {
		return nil, fmt.Errorf("decode Alertmanager notification: %w", err)
	}

	if notification.Version != "4" {
		return nil, fmt.Errorf(
			"unsupported Alertmanager notification version %q",
			notification.Version,
		)
	}

	if len(notification.Alerts) == 0 {
		return nil, fmt.Errorf("alertmanager notification has no alerts")
	}

	result := make([]actions.Alert, 0, len(notification.Alerts))

	for i, alert := range notification.Alerts {
		switch alert.Status {
		case "resolved":
			continue
		case "firing":
		// Continue validation below.
		default:
			return nil, fmt.Errorf(
				"alerts[%d]: unsupported status %q",
				i, alert.Status,
			)
		}

		name := strings.TrimSpace(alert.Labels["alertname"])
		if name == "" {
			return nil, fmt.Errorf(
				"alerts[%d]: missing alertname",
				i,
			)
		}

		if strings.TrimSpace(alert.Fingerprint) == "" {
			return nil, fmt.Errorf(
				"alerts[%d]: missing fingerprint",
				i,
			)
		}

		if alert.StartsAt.IsZero() {
			return nil, fmt.Errorf(
				"alerts[%d]: missing startsAt",
				i,
			)
		}

		namespace, err := normalizeAlertNamespace(alert.Labels)
		if err != nil {
			return nil, fmt.Errorf("alerts[%d]: %w", i, err)
		}
		alert.Labels["namespace"] = namespace

		result = append(result, actions.Alert{
			Name:        name,
			Status:      alert.Status,
			Labels:      alert.Labels,
			Annotations: alert.Annotations,
			StartsAt:    alert.StartsAt,
			EndsAt:      alert.EndsAt,
			Fingerprint: alert.Fingerprint,
		})
	}

	return result, nil
}

// normalizeAlertNamespace reconciles Kubernetes and Loki namespace labels.
// Conflicting identities are rejected rather than silently choosing one.
func normalizeAlertNamespace(labels map[string]string) (string, error) {
	standard := strings.TrimSpace(labels["namespace"])
	loki := strings.TrimSpace(labels["kubernetes_namespace_name"])

	if standard != "" && loki != "" && standard != loki {
		return "", fmt.Errorf("conflicting alert namespace labels")
	}

	namespace := standard
	if namespace == "" {
		namespace = loki
	}

	// A missing namespace is allowed at the parsing stage.
	// BuildActionRequest validates the namespace before persistence.
	if namespace == "" {
		return "", nil
	}

	if problems := validation.IsDNS1123Label(namespace); len(problems) > 0 {
		return "", fmt.Errorf(
			"invalid alert namespace %q: %s",
			namespace,
			strings.Join(problems, ", "),
		)
	}

	return namespace, nil
}
