package actionscheduler

import (
	"strings"
	"testing"
)

func TestValidateCreationClaims(t *testing.T) {
	request := Admission{
		Namespace: "test",
		Name:      "collect-diags",
		UID:       "uid-123",
		Scope:     ScopeCluster,
	}

	key := CreationKey(request)

	tests := []struct {
		name      string
		phase     CreationPhase
		claims    map[string]string
		wantError string
	}{
		{
			name:  "legacy without claims",
			phase: CreationCreating,
		},
		{
			name:  "valid creating claim",
			phase: CreationCreating,
			claims: map[string]string{
				key: "attempt-123",
			},
		},
		{
			name:  "valid running claim",
			phase: CreationRunning,
			claims: map[string]string{
				key: "attempt-123",
			},
		},
		{
			name:  "valid rejected claim",
			phase: CreationRejected,
			claims: map[string]string{
				key: "attempt-123",
			},
		},
		{
			name:  "claim on reserved execution",
			phase: CreationReserved,
			claims: map[string]string{
				key: "attempt-123",
			},
			wantError: "invalid phase",
		},
		{
			name:  "empty token",
			phase: CreationCreating,
			claims: map[string]string{
				key: "",
			},
			wantError: "empty creation claim token",
		},
		{
			name:  "orphaned claim",
			phase: CreationCreating,
			claims: map[string]string{
				"test/other/uid": "attempt-123",
			},
			wantError: "no creation phase",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			state := State{
				Active: []Admission{request},
				Creation: map[string]CreationPhase{
					key: tt.phase,
				},
				CreationClaims: tt.claims,
			}

			err := ValidateCreationClaims(state)

			if tt.wantError != "" {
				if err == nil ||
					!strings.Contains(err.Error(), tt.wantError) {
					t.Fatalf(
						"expected %q, got %v",
						tt.wantError, err,
					)
				}
				return
			}

			if err != nil {
				t.Fatal(err)
			}
		})
	}
}
