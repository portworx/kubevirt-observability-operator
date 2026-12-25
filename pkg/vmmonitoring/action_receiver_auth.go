package vmmonitoring

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

const (
	ActionReceiverAuthSecret = "kubevirt-observability-action-receiver-auth"
	ActionReceiverTokenKey   = "token"
)

// ensureActionReceiverAuth creates a persistent random bearer token.
// Existing credentials are preserved across reinstall and upgrade.
func ensureActionReceiverAuth(
	ctx context.Context,
	kube kubernetes.Interface,
	namespace string,
) error {
	if namespace == "" {
		return fmt.Errorf("action receiver namespace is required")
	}

	secrets := kube.CoreV1().Secrets(namespace)

	existing, err := secrets.Get(
		ctx,
		ActionReceiverAuthSecret,
		metav1.GetOptions{},
	)

	switch {
	case err == nil:
		if !validActionReceiverToken(existing.Data[ActionReceiverTokenKey]) {
			return fmt.Errorf(
				"existing action receiver auth Secret has no token",
			)
		}
		return nil

	case !apierrors.IsNotFound(err):
		return fmt.Errorf(
			"read action receiver auth Secret: %w",
			err,
		)
	}

	random := make([]byte, 32)
	if _, err := rand.Read(random); err != nil {
		return fmt.Errorf("generate action receiver token: %w", err)
	}

	token := make([]byte, hex.EncodedLen(len(random)))
	hex.Encode(token, random)

	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      ActionReceiverAuthSecret,
			Namespace: namespace,
		},
		Type: corev1.SecretTypeOpaque,
		Data: map[string][]byte{
			ActionReceiverTokenKey: token,
		},
	}

	if _, err := secrets.Create(
		ctx,
		secret,
		metav1.CreateOptions{},
	); err != nil {
		if apierrors.IsAlreadyExists(err) {
			// A concurrent installer may have created the Secret.
			// Validate it instead of overwriting its token.
			current, getErr := secrets.Get(
				ctx,
				ActionReceiverAuthSecret,
				metav1.GetOptions{},
			)
			if getErr != nil {
				return fmt.Errorf(
					"verify concurrent auth Secret creation: %w",
					getErr,
				)
			}
			if !validActionReceiverToken(current.Data[ActionReceiverTokenKey]) {
				return fmt.Errorf(
					"concurrent auth Secret has no token",
				)
			}
			return nil
		}
		return fmt.Errorf(
			"create action receiver auth Secret: %w",
			err,
		)
	}

	return nil
}

// validActionReceiverToken accepts 32 random bytes encoded as hex.
func validActionReceiverToken(token []byte) bool {
	if len(token) != 64 {
		return false
	}
	decoded, err := hex.DecodeString(string(token))
	return err == nil && len(decoded) == 32
}
