package actionscheduler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const (
	DefaultNamespace = "kubevirt-observability-system"
	DefaultConfigMap = "kubevirt-observability-action-admissions"
	stateKey         = "state.json"
)

// admissionBackoff retries optimistic concurrency conflicts when
// multiple ActionRequests update the shared admission ConfigMap.
//
// Exponential backoff with jitter reduces simultaneous retries.
var admissionBackoff = wait.Backoff{
	Steps:    30,
	Duration: 10 * time.Millisecond,
	Factor:   1.5,
	Jitter:   0.2,
	Cap:      500 * time.Millisecond,
}

// ErrStoreNotInitialized indicates missing durable admission state.
var ErrStoreNotInitialized = errors.New(
	"action admission store is not initialized",
)

type Store struct {
	Client    client.Client
	APIReader client.Reader
	Namespace string
	Name      string
}

func (s *Store) key() types.NamespacedName {
	namespace := s.Namespace
	if namespace == "" {
		namespace = DefaultNamespace
	}

	name := s.Name
	if name == "" {
		name = DefaultConfigMap
	}

	return types.NamespacedName{
		Namespace: namespace,
		Name:      name,
	}
}

func decodeState(cm *corev1.ConfigMap) (State, error) {
	raw, ok := cm.Data[stateKey]
	if !ok || raw == "" {
		return State{}, fmt.Errorf(
			"admission ConfigMap %s/%s has missing or empty %s",
			cm.Namespace,
			cm.Name,
			stateKey,
		)
	}

	var state State

	if err := json.Unmarshal([]byte(raw), &state); err != nil {
		return State{}, fmt.Errorf(
			"decode admission state: %w",
			err,
		)
	}

	if state.Active == nil {
		return State{}, fmt.Errorf(
			"admission state missing Active array",
		)
	}

	validated := State{Active: []Admission{}}

	for _, admission := range state.Active {
		if admission.Namespace == "" ||
			admission.Name == "" ||
			admission.UID == "" {
			return State{}, fmt.Errorf(
				"admission contains empty identity fields",
			)
		}

		if admission.Scope != ScopeResource &&
			admission.Scope != ScopeCluster {
			return State{}, fmt.Errorf(
				"invalid admission scope %q",
				admission.Scope,
			)
		}

		if err := validated.Admit(admission); err != nil {
			return State{}, fmt.Errorf(
				"invalid admission state for %s/%s: %w",
				admission.Namespace,
				admission.Name,
				err,
			)
		}
	}

	if len(validated.Active) != len(state.Active) {
		return State{}, fmt.Errorf(
			"admission state contains duplicate entries",
		)
	}

	validated.Creation = state.Creation

	if err := ValidateCreationMetadata(validated); err != nil {
		return State{}, fmt.Errorf(
			"invalid creation metadata: %w",
			err,
		)
	}

	validated.CreationClaims = state.CreationClaims

	if err := ValidateCreationClaims(validated); err != nil {
		return State{}, fmt.Errorf(
			"invalid creation claims: %w",
			err,
		)
	}

	return validated, nil
}

func encodeState(state State) (string, error) {
	if state.Active == nil {
		state.Active = []Admission{}
	}

	data, err := json.Marshal(state)
	if err != nil {
		return "", fmt.Errorf("encode admission state: %w", err)
	}

	return string(data), nil
}

func (s *Store) GetState(ctx context.Context) (State, error) {
	cm := &corev1.ConfigMap{}

	err := s.Client.Get(ctx, s.key(), cm)
	if apierrors.IsNotFound(err) {
		return State{}, fmt.Errorf(
			"%w: %s/%s",
			ErrStoreNotInitialized,
			s.key().Namespace,
			s.key().Name,
		)
	}

	if err != nil {
		return State{}, err
	}

	return decodeState(cm)
}

func (s *Store) Acquire(
	ctx context.Context,
	request Admission,
) error {
	return retry.RetryOnConflict(
		admissionBackoff,
		func() error {
			key := s.key()

			cm := &corev1.ConfigMap{}
			err := s.Client.Get(ctx, key, cm)

			if apierrors.IsNotFound(err) {
				return fmt.Errorf(
					"%w: %s/%s",
					ErrStoreNotInitialized,
					key.Namespace,
					key.Name,
				)
			}

			if err != nil {
				return err
			}

			state, err := decodeState(cm)
			if err != nil {
				return err
			}

			if err := state.Admit(request); err != nil {
				return err
			}

			raw, err := encodeState(state)
			if err != nil {
				return err
			}

			if cm.Data == nil {
				cm.Data = map[string]string{}
			}

			cm.Data[stateKey] = raw

			return s.Client.Update(ctx, cm)
		},
	)
}

func (s *Store) Release(
	ctx context.Context,
	request Admission,
) error {
	return retry.RetryOnConflict(
		admissionBackoff,
		func() error {
			cm := &corev1.ConfigMap{}

			err := s.Client.Get(ctx, s.key(), cm)

			if apierrors.IsNotFound(err) {
				return fmt.Errorf(
					"%w: %s/%s",
					ErrStoreNotInitialized,
					s.key().Namespace,
					s.key().Name,
				)
			}

			if err != nil {
				return err
			}

			state, err := decodeState(cm)
			if err != nil {
				return err
			}

			state.Release(
				request.Namespace,
				request.Name,
				request.UID,
			)

			raw, err := encodeState(state)
			if err != nil {
				return err
			}

			if cm.Data == nil {
				cm.Data = map[string]string{}
			}

			cm.Data[stateKey] = raw

			return s.Client.Update(ctx, cm)
		},
	)
}

func (s *Store) WaitForAdmission(
	ctx context.Context,
	request Admission,
	interval time.Duration,
) error {
	if interval <= 0 {
		return errors.New("admission polling interval must be positive")
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		err := s.Acquire(ctx, request)

		if err == nil {
			return nil
		}

		if !errors.Is(err, ErrConflict) {
			return err
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
