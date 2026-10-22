package actionscheduler

import (
	"errors"
	"sort"
)

type Scope string

const (
	ScopeResource Scope = "resource"
	ScopeCluster  Scope = "cluster"
)

type Admission struct {
	Namespace string
	Name      string
	UID       string
	Scope     Scope
}

type State struct {
	Active []Admission
}

var ErrConflict = errors.New("action admission conflict")

func (s State) CanAdmit(scope Scope) bool {
	for _, active := range s.Active {
		if active.Scope == ScopeCluster || scope == ScopeCluster {
			return false
		}
	}

	return true
}

func (s *State) Admit(request Admission) error {
	// Check identity before checking scheduling conflicts.
	for _, active := range s.Active {
		if active.Namespace == request.Namespace &&
			active.Name == request.Name {

			// Reconciliation of the same request is idempotent.
			if active.UID == request.UID &&
				active.Scope == request.Scope {
				return nil
			}

			// Same namespace/name but different UID or scope.
			// Never admit a second execution.
			return ErrConflict
		}
	}

	// Cluster actions are exclusive. Resource actions may run
	// concurrently when no cluster action is active.
	if !s.CanAdmit(request.Scope) {
		return ErrConflict
	}

	s.Active = append(s.Active, request)

	sort.Slice(s.Active, func(i, j int) bool {
		if s.Active[i].Namespace != s.Active[j].Namespace {
			return s.Active[i].Namespace < s.Active[j].Namespace
		}
		return s.Active[i].Name < s.Active[j].Name
	})

	return nil
}

func (s *State) Release(namespace, name, uid string) {
	active := s.Active[:0]

	for _, entry := range s.Active {
		if entry.Namespace == namespace && entry.Name == name && entry.UID == uid {
			continue
		}

		active = append(active, entry)
	}

	s.Active = active
}
