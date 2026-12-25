package actions

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const (
	DefaultConfigNamespace = "kubevirt-observability-system"
	DefaultConfigMapName   = "kubevirt-observability-actions"
	configDataKey          = "actions.json"
)

type Store struct {
	Client    client.Client
	Namespace string
	Name      string
}

func (s *Store) key() types.NamespacedName {
	namespace := s.Namespace
	if namespace == "" {
		namespace = DefaultConfigNamespace
	}

	name := s.Name
	if name == "" {
		name = DefaultConfigMapName
	}

	return types.NamespacedName{
		Namespace: namespace,
		Name:      name,
	}
}

func (s *Store) Get(ctx context.Context) (Config, error) {
	cm := &corev1.ConfigMap{}

	err := s.Client.Get(ctx, s.key(), cm)
	if apierrors.IsNotFound(err) {
		return Config{Actions: []Action{}}, nil
	}
	if err != nil {
		return Config{}, err
	}

	data, ok := cm.Data[configDataKey]
	if !ok || data == "" {
		return Config{}, fmt.Errorf(
			"action ConfigMap %s/%s is missing %s",
			cm.Namespace, cm.Name, configDataKey,
		)
	}

	return ParseConfig([]byte(data))
}

func (s *Store) Update(
	ctx context.Context,
	mutate func(*Config) error,
) error {
	return retry.RetryOnConflict(
		retry.DefaultBackoff,
		func() error {
			key := s.key()
			cm := &corev1.ConfigMap{}

			err := s.Client.Get(ctx, key, cm)
			missing := apierrors.IsNotFound(err)

			if err != nil && !missing {
				return err
			}

			cfg := Config{Actions: []Action{}}

			if !missing {
				data, ok := cm.Data[configDataKey]
				if !ok || data == "" {
					return fmt.Errorf(
						"action ConfigMap missing %s",
						configDataKey,
					)
				}

				cfg, err = ParseConfig([]byte(data))
				if err != nil {
					return err
				}
			}

			if err := mutate(&cfg); err != nil {
				return err
			}

			data, err := EncodeConfig(cfg)
			if err != nil {
				return err
			}

			if missing {
				cm = &corev1.ConfigMap{
					ObjectMeta: metav1.ObjectMeta{
						Name:      key.Name,
						Namespace: key.Namespace,
					},
					Data: map[string]string{
						configDataKey: string(data),
					},
				}

				err = s.Client.Create(ctx, cm)
				if apierrors.IsAlreadyExists(err) {
					return apierrors.NewConflict(
						corev1.Resource("configmaps"),
						key.Name,
						err,
					)
				}
				return err
			}

			if cm.Data == nil {
				cm.Data = map[string]string{}
			}
			cm.Data[configDataKey] = string(data)

			return s.Client.Update(ctx, cm)
		},
	)
}

func (s *Store) Apply(ctx context.Context, action Action) error {
	if err := ValidateAction(action); err != nil {
		return err
	}

	return s.Update(ctx, func(cfg *Config) error {
		for i := range cfg.Actions {
			if cfg.Actions[i].Name == action.Name {
				cfg.Actions[i] = action
				return nil
			}
		}

		cfg.Actions = append(cfg.Actions, action)
		return nil
	})
}

func (s *Store) Delete(ctx context.Context, name string) error {
	return s.Update(ctx, func(cfg *Config) error {
		for i := range cfg.Actions {
			if cfg.Actions[i].Name == name {
				cfg.Actions = append(
					cfg.Actions[:i],
					cfg.Actions[i+1:]...,
				)
				return nil
			}
		}

		return fmt.Errorf("action %q not found", name)
	})
}

func (s *Store) SetEnabled(
	ctx context.Context,
	name string,
	enabled bool,
) error {
	return s.Update(ctx, func(cfg *Config) error {
		for i := range cfg.Actions {
			if cfg.Actions[i].Name == name {
				cfg.Actions[i].Enabled = enabled
				return nil
			}
		}

		return fmt.Errorf("action %q not found", name)
	})
}
