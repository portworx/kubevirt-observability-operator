package actionscheduler

import "testing"

func TestResourceActionsRunConcurrently(t *testing.T) {
	state := &State{}

	for _, name := range []string{"a", "b"} {
		if err := state.Admit(Admission{
			Name: name, UID: name, Scope: ScopeResource,
		}); err != nil {
			t.Fatal(err)
		}
	}

	if len(state.Active) != 2 {
		t.Fatalf("expected 2 active actions, got %d", len(state.Active))
	}
}

func TestClusterActionWaitsForResources(t *testing.T) {
	state := &State{}

	if err := state.Admit(Admission{
		Name: "resource", UID: "1", Scope: ScopeResource,
	}); err != nil {
		t.Fatal(err)
	}

	if err := state.Admit(Admission{
		Name: "cluster", UID: "2", Scope: ScopeCluster,
	}); err != ErrConflict {
		t.Fatalf("expected conflict, got %v", err)
	}
}

func TestResourcesWaitForClusterAction(t *testing.T) {
	state := &State{}

	if err := state.Admit(Admission{
		Name: "cluster", UID: "1", Scope: ScopeCluster,
	}); err != nil {
		t.Fatal(err)
	}

	if err := state.Admit(Admission{
		Name: "resource", UID: "2", Scope: ScopeResource,
	}); err != ErrConflict {
		t.Fatalf("expected conflict, got %v", err)
	}
}

func TestReleaseAllowsNextAction(t *testing.T) {
	state := &State{}

	_ = state.Admit(Admission{
		Name: "cluster", UID: "1", Scope: ScopeCluster,
	})

	state.Release("", "cluster", "1")

	if err := state.Admit(Admission{
		Name: "resource", UID: "2", Scope: ScopeResource,
	}); err != nil {
		t.Fatal(err)
	}
}

func TestAdmissionIsIdempotent(t *testing.T) {
	state := &State{}

	request := Admission{
		Name: "cluster", UID: "1", Scope: ScopeCluster,
	}

	if err := state.Admit(request); err != nil {
		t.Fatal(err)
	}

	if err := state.Admit(request); err != nil {
		t.Fatal(err)
	}

	if len(state.Active) != 1 {
		t.Fatalf("expected one admission, got %d", len(state.Active))
	}
}

func TestAdmissionIdentityIncludesNamespace(t *testing.T) {
	state := &State{}

	first := Admission{
		Namespace: "namespace-a",
		Name:      "same-name",
		UID:       "uid-a",
		Scope:     ScopeResource,
	}

	second := Admission{
		Namespace: "namespace-b",
		Name:      "same-name",
		UID:       "uid-b",
		Scope:     ScopeResource,
	}

	if err := state.Admit(first); err != nil {
		t.Fatal(err)
	}

	if err := state.Admit(second); err != nil {
		t.Fatal(err)
	}

	if len(state.Active) != 2 {
		t.Fatalf("expected two admissions, got %d", len(state.Active))
	}

	state.Release(first.Namespace, first.Name, first.UID)

	if len(state.Active) != 1 {
		t.Fatalf("expected one remaining admission, got %d", len(state.Active))
	}

	if state.Active[0] != second {
		t.Fatalf("expected namespace-b admission to remain")
	}
}

func TestAdmissionRejectsDifferentUIDForSameName(t *testing.T) {
	state := &State{}

	first := Admission{
		Namespace: "test",
		Name:      "action-a",
		UID:       "uid-1",
		Scope:     ScopeResource,
	}

	second := Admission{
		Namespace: "test",
		Name:      "action-a",
		UID:       "uid-2",
		Scope:     ScopeResource,
	}

	if err := state.Admit(first); err != nil {
		t.Fatal(err)
	}

	if err := state.Admit(second); err != ErrConflict {
		t.Fatalf("expected conflict for different UID, got %v", err)
	}

	if len(state.Active) != 1 {
		t.Fatalf("expected one admission, got %d", len(state.Active))
	}
}

func TestAdmissionRejectsScopeChange(t *testing.T) {
	state := &State{}

	first := Admission{
		Namespace: "test",
		Name:      "action-a",
		UID:       "uid-1",
		Scope:     ScopeResource,
	}

	second := Admission{
		Namespace: "test",
		Name:      "action-a",
		UID:       "uid-1",
		Scope:     ScopeCluster,
	}

	if err := state.Admit(first); err != nil {
		t.Fatal(err)
	}

	if err := state.Admit(second); err != ErrConflict {
		t.Fatalf("expected conflict for scope change, got %v", err)
	}
}
