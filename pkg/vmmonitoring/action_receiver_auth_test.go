package vmmonitoring

import (
	"context"
	"encoding/hex"
	"errors"
	"testing"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes/fake"
	ktesting "k8s.io/client-go/testing"
)

const testAuthNamespace = "kubevirt-observability-system"

func TestEnsureActionReceiverAuthFresh(t *testing.T) {
	ctx := context.Background()
	kube := fake.NewSimpleClientset()

	if err := ensureActionReceiverAuth(
		ctx, kube, testAuthNamespace,
	); err != nil {
		t.Fatal(err)
	}

	secret, err := kube.CoreV1().
		Secrets(testAuthNamespace).
		Get(ctx, ActionReceiverAuthSecret, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}

	token := secret.Data[ActionReceiverTokenKey]

	if len(token) != 64 {
		t.Fatalf("expected 64-character token, got %d", len(token))
	}

	if _, err := hex.DecodeString(string(token)); err != nil {
		t.Fatalf("token is not valid hexadecimal: %v", err)
	}
}

func TestEnsureActionReceiverAuthPreservesToken(t *testing.T) {
	ctx := context.Background()
	kube := fake.NewSimpleClientset()

	if err := ensureActionReceiverAuth(
		ctx, kube, testAuthNamespace,
	); err != nil {
		t.Fatal(err)
	}

	before, err := kube.CoreV1().
		Secrets(testAuthNamespace).
		Get(ctx, ActionReceiverAuthSecret, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}

	if err := ensureActionReceiverAuth(
		ctx, kube, testAuthNamespace,
	); err != nil {
		t.Fatal(err)
	}

	after, err := kube.CoreV1().
		Secrets(testAuthNamespace).
		Get(ctx, ActionReceiverAuthSecret, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}

	if string(before.Data[ActionReceiverTokenKey]) !=
		string(after.Data[ActionReceiverTokenKey]) {
		t.Fatal("reinstallation rotated the authentication token")
	}
}

func TestEnsureActionReceiverAuthMissingToken(t *testing.T) {
	ctx := context.Background()

	kube := fake.NewSimpleClientset(&corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      ActionReceiverAuthSecret,
			Namespace: testAuthNamespace,
		},
		Data: map[string][]byte{},
	})

	err := ensureActionReceiverAuth(
		ctx, kube, testAuthNamespace,
	)
	if err == nil {
		t.Fatal("expected missing token to be rejected")
	}
}

func TestEnsureActionReceiverAuthReadFailure(t *testing.T) {
	ctx := context.Background()
	kube := fake.NewSimpleClientset()

	kube.PrependReactor(
		"get",
		"secrets",
		func(action ktesting.Action) (bool, runtime.Object, error) {
			return true, nil, apierrors.NewForbidden(
				schema.GroupResource{Resource: "secrets"},
				ActionReceiverAuthSecret,
				errors.New("simulated permission denied"),
			)
		},
	)

	err := ensureActionReceiverAuth(
		ctx, kube, testAuthNamespace,
	)

	if !apierrors.IsForbidden(err) {
		t.Fatalf("expected Forbidden, got %v", err)
	}
}

func TestEnsureActionReceiverAuthConcurrentCreate(t *testing.T) {
	ctx := context.Background()
	kube := fake.NewSimpleClientset()

	const competingToken = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

	kube.PrependReactor(
		"create",
		"secrets",
		func(action ktesting.Action) (bool, runtime.Object, error) {
			secret := &corev1.Secret{
				ObjectMeta: metav1.ObjectMeta{
					Name:      ActionReceiverAuthSecret,
					Namespace: testAuthNamespace,
				},
				Data: map[string][]byte{
					ActionReceiverTokenKey: []byte(competingToken),
				},
			}

			if err := kube.Tracker().Create(
				corev1.SchemeGroupVersion.WithResource("secrets"),
				secret,
				testAuthNamespace,
			); err != nil {
				return true, nil, err
			}

			return true, nil, apierrors.NewAlreadyExists(
				schema.GroupResource{Resource: "secrets"},
				ActionReceiverAuthSecret,
			)
		},
	)

	if err := ensureActionReceiverAuth(
		ctx, kube, testAuthNamespace,
	); err != nil {
		t.Fatal(err)
	}

	secret, err := kube.CoreV1().
		Secrets(testAuthNamespace).
		Get(ctx, ActionReceiverAuthSecret, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}

	if string(secret.Data[ActionReceiverTokenKey]) != competingToken {
		t.Fatal("concurrent creation overwrote existing token")
	}
}
