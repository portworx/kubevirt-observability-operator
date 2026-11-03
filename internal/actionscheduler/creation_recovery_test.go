package actionscheduler

import "testing"

func TestDecideCreationRecovery(t *testing.T) {
	tests := []struct {
		name          string
		phase         CreationPhase
		exists        bool
		identityValid bool
		want          CreationRecoveryDecision
		wantError     bool
	}{
		{
			name:          "creating with valid execution",
			phase:         CreationCreating,
			exists:        true,
			identityValid: true,
			want:          RecoveryObserve,
		},
		{
			name:  "creating with missing execution",
			phase: CreationCreating,
			want:  RecoveryWait,
		},
		{
			name:          "creating with wrong identity",
			phase:         CreationCreating,
			exists:        true,
			identityValid: false,
			want:          RecoveryBlocked,
			wantError:     true,
		},
		{
			name:          "running with valid execution",
			phase:         CreationRunning,
			exists:        true,
			identityValid: true,
			want:          RecoveryObserve,
		},
		{
			name:      "running with missing execution",
			phase:     CreationRunning,
			want:      RecoveryBlocked,
			wantError: true,
		},
		{
			name:  "reserved with missing execution",
			phase: CreationReserved,
			want:  RecoveryWait,
		},
		{
			name:          "reserved with unexpected execution",
			phase:         CreationReserved,
			exists:        true,
			identityValid: true,
			want:          RecoveryBlocked,
			wantError:     true,
		},
		{
			name:  "rejected with missing execution",
			phase: CreationRejected,
			want:  RecoveryBlocked,
		},
		{
			name:          "rejected with unexpected execution",
			phase:         CreationRejected,
			exists:        true,
			identityValid: true,
			want:          RecoveryBlocked,
			wantError:     true,
		},
		{
			name:      "unknown creation phase",
			phase:     CreationPhase("Unknown"),
			want:      RecoveryBlocked,
			wantError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := DecideCreationRecovery(
				tt.phase,
				tt.exists,
				tt.identityValid,
			)

			if got != tt.want {
				t.Fatalf(
					"expected decision %q, got %q",
					tt.want, got,
				)
			}

			if tt.wantError && err == nil {
				t.Fatal("expected recovery error")
			}

			if !tt.wantError && err != nil {
				t.Fatalf("unexpected recovery error: %v", err)
			}
		})
	}
}
