package controllers

import (
	"encoding/hex"
	"testing"
)

func TestNewCreationAttemptToken(t *testing.T) {
	const count = 1000

	seen := make(map[string]struct{}, count)

	for i := 0; i < count; i++ {
		token, err := newCreationAttemptToken()
		if err != nil {
			t.Fatal(err)
		}

		if len(token) != 32 {
			t.Fatalf("unexpected token length: %d", len(token))
		}

		if _, err := hex.DecodeString(token); err != nil {
			t.Fatalf("invalid token encoding: %v", err)
		}

		if _, exists := seen[token]; exists {
			t.Fatal("duplicate creation attempt token")
		}

		seen[token] = struct{}{}
	}
}
