package actionscheduler

import (
	"context"
	"fmt"

	"github.com/portworx/kubevirt-observability-operator/internal/actions"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
)

// Bootstrap validates existing admission state and initializes the
// store when actions are configured.
//
// A fresh installation with no actions requires no admission ConfigMap.
func (s *Store) Bootstrap(ctx context.Context) error {
	if s == nil || s.Client == nil {
		return fmt.Errorf("scheduler client is not configured")
	}

	if s.APIReader == nil {
		return fmt.Errorf(
			"admission startup requires an uncached APIReader",
		)
	}

	configStore := &actions.Store{
		Client: s.Client,
	}

	cfg, err := configStore.Get(ctx)
	if err != nil {
		return fmt.Errorf("read action configuration: %w", err)
	}

	key := s.key()
	cm := &corev1.ConfigMap{}

	err = s.APIReader.Get(
		ctx,
		types.NamespacedName{
			Namespace: key.Namespace,
			Name:      key.Name,
		},
		cm,
	)

	switch {
	case err == nil:
		if _, err := decodeState(cm); err != nil {
			return fmt.Errorf("invalid admission store: %w", err)
		}
		return nil

	case !apierrors.IsNotFound(err):
		return fmt.Errorf("read admission store: %w", err)
	}

	if len(cfg.Actions) > 0 {
		return s.Initialize(ctx)
	}

	// No configured actions and no admission store.
	// Check for existing execution history before allowing startup.
	if err := s.checkExecutionHistory(ctx); err != nil {
		return err
	}

	return nil
}
