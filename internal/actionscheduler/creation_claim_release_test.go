package actionscheduler

import "testing"

func TestReleaseCleansCreationClaims(t *testing.T) {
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
		CreationClaims: map[string]string{
			CreationKey(first):  "attempt-a",
			CreationKey(second): "attempt-b",
		},
	}

	state.Release(first.Namespace, first.Name, first.UID)

	if len(state.Active) != 1 || state.Active[0] != second {
		t.Fatalf("unexpected admissions: %+v", state.Active)
	}

	if _, exists := state.Creation[CreationKey(first)]; exists {
		t.Fatal("released admission retained creation phase")
	}

	if _, exists := state.CreationClaims[CreationKey(first)]; exists {
		t.Fatal("released admission retained creation claim")
	}

	if state.CreationClaims[CreationKey(second)] != "attempt-b" {
		t.Fatal("unrelated creation claim was modified")
	}

	if err := ValidateCreationMetadata(state); err != nil {
		t.Fatal(err)
	}

	if err := ValidateCreationClaims(state); err != nil {
		t.Fatal(err)
	}
}

func TestReleaseWrongUIDPreservesCreationClaims(t *testing.T) {
	request := Admission{
		Namespace: "test",
		Name:      "action-a",
		UID:       "uid-original",
		Scope:     ScopeCluster,
	}

	state := State{
		Active: []Admission{request},
		Creation: map[string]CreationPhase{
			CreationKey(request): CreationCreating,
		},
		CreationClaims: map[string]string{
			CreationKey(request): "attempt-original",
		},
	}

	state.Release(request.Namespace, request.Name, "wrong-uid")

	if len(state.Active) != 1 {
		t.Fatal("admission removed with incorrect UID")
	}

	if state.CreationClaims[CreationKey(request)] != "attempt-original" {
		t.Fatal("claim changed with incorrect UID")
	}
}
