package actionscheduler

import "testing"

func TestReleaseCleansCreationMetadata(t *testing.T) {
	first := Admission{
		Namespace: "test",
		Name:      "action-a",
		UID:       "uid-a",
		Scope:     ScopeResource,
	}

	second := Admission{
		Namespace: "test",
		Name:      "action-b",
		UID:       "uid-b",
		Scope:     ScopeResource,
	}

	state := State{
		Active: []Admission{first, second},
		Creation: map[string]CreationPhase{
			CreationKey(first):  CreationRunning,
			CreationKey(second): CreationCreating,
		},
	}

	state.Release(first.Namespace, first.Name, first.UID)

	if len(state.Active) != 1 || state.Active[0] != second {
		t.Fatalf("unexpected admissions: %+v", state.Active)
	}

	if _, exists := state.Creation[CreationKey(first)]; exists {
		t.Fatal("released admission retained creation metadata")
	}

	if state.Creation[CreationKey(second)] != CreationCreating {
		t.Fatal("unrelated creation metadata was modified")
	}

	if err := ValidateCreationMetadata(state); err != nil {
		t.Fatalf("invalid state after release: %v", err)
	}
}

func TestReleaseWrongUIDPreservesCreationMetadata(t *testing.T) {
	request := Admission{
		Namespace: "test",
		Name:      "action-a",
		UID:       "uid-original",
		Scope:     ScopeCluster,
	}

	state := State{
		Active: []Admission{request},
		Creation: map[string]CreationPhase{
			CreationKey(request): CreationRunning,
		},
	}

	state.Release(request.Namespace, request.Name, "wrong-uid")

	if len(state.Active) != 1 {
		t.Fatal("admission removed with incorrect UID")
	}

	if state.Creation[CreationKey(request)] != CreationRunning {
		t.Fatal("creation metadata changed with incorrect UID")
	}
}
