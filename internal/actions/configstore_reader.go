package actions

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// GetWithReader retrieves action configuration using the supplied
// Kubernetes reader. Callers requiring authoritative reads must
// supply an uncached API reader.
func (s *Store) GetWithReader(
	ctx context.Context,
	reader client.Reader,
) (Config, error) {
	if s == nil || reader == nil {
		return Config{}, fmt.Errorf(
			"action configuration reader is not configured",
		)
	}

	cm := &corev1.ConfigMap{}

	if err := reader.Get(ctx, s.key(), cm); err != nil {
		if apierrors.IsNotFound(err) {
			return Config{Actions: []Action{}}, nil
		}

		return Config{}, fmt.Errorf(
			"read action configuration: %w",
			err,
		)
	}

	data, ok := cm.Data[configDataKey]
	if !ok || data == "" {
		return Config{}, fmt.Errorf(
			"action ConfigMap %s/%s is missing %s",
			cm.Namespace,
			cm.Name,
			configDataKey,
		)
	}

	return ParseConfig([]byte(data))
}
