package actionscheduler

import (
	"encoding/json"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
)

func TestCreationMetadataCompatibility(t *testing.T) {
	request := Admission{
		Namespace: "test",
		Name:      "collect-diags",
		UID:       "uid-123",
		Scope:     ScopeCluster,
	}

	tests := []struct {
		name      string
		state     State
		wantError string
	}{
		{
			name: "legacy reservation without metadata",
			state: State{
				Active: []Admission{request},
			},
		},
		{
			name: "reserved creation",
			state: State{
				Active: []Admission{request},
				Creation: map[string]CreationPhase{
					CreationKey(request): CreationReserved,
				},
			},
		},
		{
			name: "creating execution",
			state: State{
				Active: []Admission{request},
				Creation: map[string]CreationPhase{
					CreationKey(request): CreationCreating,
				},
			},
		},
		{
			name: "rejected execution",
			state: State{
				Active: []Admission{request},
				Creation: map[string]CreationPhase{
					CreationKey(request): CreationRejected,
				},
			},
		},
		{
			name: "metadata without admission",
			state: State{
				Active: []Admission{},
				Creation: map[string]CreationPhase{
					CreationKey(request): CreationCreating,
				},
			},
			wantError: "no matching admission",
		},
		{
			name: "invalid creation phase",
			state: State{
				Active: []Admission{request},
				Creation: map[string]CreationPhase{
					CreationKey(request): CreationPhase("Unknown"),
				},
			},
			wantError: "invalid creation phase",
		},
		{
			name: "incorrect identity key",
			state: State{
				Active: []Admission{request},
				Creation: map[string]CreationPhase{
					"test/collect-diags/wrong-uid": CreationCreating,
				},
			},
			wantError: "no matching admission",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			raw, err := encodeState(tt.state)
			if err != nil {
				t.Fatal(err)
			}

			cm := &corev1.ConfigMap{
				Data: map[string]string{
					stateKey: raw,
				},
			}

			decoded, err := decodeState(cm)

			if tt.wantError != "" {
				if err == nil ||
					!strings.Contains(err.Error(), tt.wantError) {
					t.Fatalf(
						"expected error containing %q, got %v",
						tt.wantError, err,
					)
				}
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if len(decoded.Active) != len(tt.state.Active) {
				t.Fatal("admission count changed during decoding")
			}

			if len(decoded.Creation) != len(tt.state.Creation) {
				t.Fatal("creation metadata changed during decoding")
			}

			// Confirm the serialized representation remains valid JSON.
			var parsed map[string]interface{}
			if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestLegacyCreationMetadataOmitted(t *testing.T) {
	raw, err := encodeState(State{
		Active: []Admission{},
	})
	if err != nil {
		t.Fatal(err)
	}

	if strings.Contains(raw, `"Creation"`) {
		t.Fatalf("legacy state unexpectedly contains Creation: %s", raw)
	}
}
