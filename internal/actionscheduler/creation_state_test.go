package actionscheduler

import "testing"

func TestCreationStateTransitions(t *testing.T) {
	tests := []struct {
		name      string
		from      CreationPhase
		to        CreationPhase
		wantError bool
	}{
		{
			name: "reserve to creating",
			from: CreationReserved,
			to:   CreationCreating,
		},
		{
			name: "creating to running",
			from: CreationCreating,
			to:   CreationRunning,
		},
		{
			name: "creating to rejected",
			from: CreationCreating,
			to:   CreationRejected,
		},
		{
			name:      "rejected cannot retry",
			from:      CreationRejected,
			to:        CreationCreating,
			wantError: true,
		},
		{
			name:      "running cannot become rejected",
			from:      CreationRunning,
			to:        CreationRejected,
			wantError: true,
		},
		{
			name:      "reserved cannot skip to running",
			from:      CreationReserved,
			to:        CreationRunning,
			wantError: true,
		},
		{
			name: "idempotent creating",
			from: CreationCreating,
			to:   CreationCreating,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := CanTransitionCreation(tt.from, tt.to)

			if tt.wantError && err == nil {
				t.Fatal("expected transition rejection")
			}

			if !tt.wantError && err != nil {
				t.Fatalf("unexpected transition error: %v", err)
			}
		})
	}
}
