package controllers

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
)

// newCreationAttemptToken generates an unpredictable token
// identifying one CRD creation attempt.
func newCreationAttemptToken() (string, error) {
	var raw [16]byte

	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf(
			"generate creation attempt token: %w",
			err,
		)
	}

	return hex.EncodeToString(raw[:]), nil
}
