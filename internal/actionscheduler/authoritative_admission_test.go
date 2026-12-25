package actionscheduler

import (
	"context"
	"errors"
	"testing"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type admissionReadErrorReader struct {
	client.Reader
	err error
}

func (r *admissionReadErrorReader) Get(
	ctx context.Context,
	key client.ObjectKey,
	obj client.Object,
	opts ...client.GetOption,
) error {
	if key.Namespace == DefaultNamespace &&
		key.Name == DefaultConfigMap {
		return r.err
	}
	return r.Reader.Get(ctx, key, obj, opts...)
}

func existingAdmissionConfigMap(t *testing.T) *corev1.ConfigMap {
	t.Helper()

	state := State{
		Active: []Admission{
			{
				Namespace: "test",
				Name:      "existing-action",
				UID:       "uid-existing",
				Scope:     ScopeCluster,
			},
		},
	}

	raw, err := encodeState(state)
	if err != nil {
		t.Fatal(err)
	}

	return &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: DefaultNamespace,
			Name:      DefaultConfigMap,
		},
		Data: map[string]string{
			stateKey: raw,
		},
	}
}

func TestStartupUsesAuthoritativeAdmissionState(t *testing.T) {
	tests := []struct {
		name      string
		bootstrap bool
	}{
		{
			name: "Initialize preserves admission hidden from cache",
		},
		{
			name:      "Bootstrap preserves admission hidden from cache",
			bootstrap: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			existing := existingAdmissionConfigMap(t)

			store := newSplitHistoryStore(t, existing)

			// The regular client must not see the existing ConfigMap.
			cached := &corev1.ConfigMap{}
			err := store.Client.Get(ctx, store.key(), cached)
			if !apierrors.IsNotFound(err) {
				t.Fatalf(
					"expected stale client NotFound, got %v",
					err,
				)
			}

			if tt.bootstrap {
				err = store.Bootstrap(ctx)
			} else {
				err = store.Initialize(ctx)
			}
			if err != nil {
				t.Fatalf("startup failed: %v", err)
			}

			// The authoritative admission state must remain unchanged.
			actual := &corev1.ConfigMap{}
			if err := store.APIReader.Get(
				ctx, store.key(), actual,
			); err != nil {
				t.Fatal(err)
			}

			state, err := decodeState(actual)
			if err != nil {
				t.Fatal(err)
			}

			if len(state.Active) != 1 ||
				state.Active[0].UID != "uid-existing" {
				t.Fatalf(
					"existing admission was not preserved: %+v",
					state.Active,
				)
			}

			// Startup must not create a replacement through
			// the stale client.
			err = store.Client.Get(
				ctx, store.key(), &corev1.ConfigMap{},
			)
			if !apierrors.IsNotFound(err) {
				t.Fatalf(
					"unexpected replacement admission ConfigMap: %v",
					err,
				)
			}
		})
	}
}

func TestStartupRejectsAdmissionReadFailures(t *testing.T) {
	tests := []struct {
		name      string
		bootstrap bool
		err       error
	}{
		{
			name: "Initialize forbidden",
			err: apierrors.NewForbidden(
				schema.GroupResource{
					Resource: "configmaps",
				},
				DefaultConfigMap,
				errors.New("simulated permission denied"),
			),
		},
		{
			name:      "Bootstrap transport failure",
			bootstrap: true,
			err:       errors.New("simulated connection reset"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			store := newSplitHistoryStore(t)

			store.APIReader = &admissionReadErrorReader{
				Reader: store.APIReader,
				err:    tt.err,
			}

			var err error
			if tt.bootstrap {
				err = store.Bootstrap(ctx)
			} else {
				err = store.Initialize(ctx)
			}

			if err == nil {
				t.Fatal("expected startup to reject admission read failure")
			}

			cm := &corev1.ConfigMap{}
			getErr := store.Client.Get(ctx, store.key(), cm)
			if !apierrors.IsNotFound(getErr) {
				t.Fatalf(
					"admission ConfigMap must not be created: %v",
					getErr,
				)
			}
		})
	}
}
