package actionscheduler

import (
	"context"
	"errors"
	"testing"

	corev1 "k8s.io/api/core/v1"
)

func TestHasAdmission(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	request := Admission{
		Namespace: "test",
		Name:      "collect-portworx-diags",
		UID:       "uid-123",
		Scope:     ScopeCluster,
	}

	found, err := store.HasAdmission(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if found {
		t.Fatal("unexpected admission before acquisition")
	}

	if err := store.Acquire(ctx, request); err != nil {
		t.Fatal(err)
	}

	found, err = store.HasAdmission(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatal("expected existing admission")
	}

	wrong := request
	wrong.UID = "different-uid"

	found, err = store.HasAdmission(ctx, wrong)
	if err != nil {
		t.Fatal(err)
	}
	if found {
		t.Fatal("incorrect UID matched admission")
	}

	wrong = request
	wrong.Scope = ScopeResource

	found, err = store.HasAdmission(ctx, wrong)
	if err != nil {
		t.Fatal(err)
	}
	if found {
		t.Fatal("incorrect scope matched admission")
	}
}

func TestHasAdmissionMissingStore(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	cm := &corev1.ConfigMap{}
	if err := store.Client.Get(ctx, store.key(), cm); err != nil {
		t.Fatal(err)
	}

	if err := store.Client.Delete(ctx, cm); err != nil {
		t.Fatal(err)
	}

	request := Admission{
		Namespace: "test",
		Name:      "collect-portworx-diags",
		UID:       "uid-123",
		Scope:     ScopeCluster,
	}

	found, err := store.HasAdmission(ctx, request)

	if found {
		t.Fatal("missing store must not grant admission")
	}

	if !errors.Is(err, ErrStoreNotInitialized) {
		t.Fatalf(
			"expected ErrStoreNotInitialized, got %v",
			err,
		)
	}
}
