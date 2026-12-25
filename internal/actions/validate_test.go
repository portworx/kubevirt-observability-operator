package actions

import (
	"testing"
	"time"
)

func TestValidateActionJob(t *testing.T) {
	action := Action{
		Name:    "collect-debug-data",
		Enabled: true,
		Match: Match{
			AlertNames: []string{
				"WindowsVMEvent129Detected",
				"WindowsVMBSODDetected",
			},
		},
		Type:     TypeJob,
		Scope:    ScopeCluster,
		Cooldown: 15 * time.Minute,
		Timeout:  30 * time.Minute,
		Job: &JobAction{
			Image: "example.com/diagnostics:latest",
			Command: []string{
				"/usr/local/bin/collect-debug-data",
			},
		},
	}

	if err := ValidateAction(action); err != nil {
		t.Fatalf("expected valid action: %v", err)
	}
}

func TestValidateActionCRD(t *testing.T) {
	action := Action{
		Name:    "collect-cluster-diag",
		Enabled: true,
		Match: Match{
			AlertNames: []string{
				"WindowsVMEvent129Detected",
			},
		},
		Type:     TypeCRD,
		Scope:    ScopeCluster,
		Cooldown: 30 * time.Minute,
		Timeout:  60 * time.Minute,
		CRD: &CRDAction{
			APIVersion: "example.io/v1",
			Kind:       "ClusterDiagnostic",
			Namespace:  "diagnostics",
			Template: map[string]interface{}{
				"spec": map[string]interface{}{},
			},
			Completion: CRDCompletion{
				Field:         "status.phase",
				SuccessValues: []string{"Completed"},
				FailureValues: []string{"Failed"},
			},
		},
	}

	if err := ValidateAction(action); err != nil {
		t.Fatalf("expected valid action: %v", err)
	}
}

func TestValidateConfigRejectsDuplicateNames(t *testing.T) {
	action := Action{
		Name:    "duplicate",
		Enabled: true,
		Match: Match{
			AlertNames: []string{"ExampleAlert"},
		},
		Type:    TypeJob,
		Scope:   ScopeResource,
		Timeout: time.Minute,
		Job: &JobAction{
			Image: "example.com/action:latest",
		},
	}

	cfg := Config{
		Actions: []Action{action, action},
	}

	if err := ValidateConfig(cfg); err == nil {
		t.Fatal("expected duplicate action name validation error")
	}
}

func TestValidateActionRejectsAmbiguousExecutor(t *testing.T) {
	action := Action{
		Name: "bad-action",
		Match: Match{
			AlertNames: []string{"ExampleAlert"},
		},
		Type:    TypeJob,
		Scope:   ScopeResource,
		Timeout: time.Minute,
		Job: &JobAction{
			Image: "example.com/action:latest",
		},
		CRD: &CRDAction{
			APIVersion: "example.io/v1",
			Kind:       "Example",
			Template:   map[string]interface{}{},
			Completion: CRDCompletion{
				Field:         "status.phase",
				SuccessValues: []string{"Completed"},
			},
		},
	}

	if err := ValidateAction(action); err == nil {
		t.Fatal("expected ambiguous executor validation error")
	}
}

func TestValidateActionRejectsCRDWithoutCompletion(t *testing.T) {
	action := Action{
		Name: "bad-crd",
		Match: Match{
			AlertNames: []string{"ExampleAlert"},
		},
		Type:    TypeCRD,
		Scope:   ScopeCluster,
		Timeout: time.Minute,
		CRD: &CRDAction{
			APIVersion: "example.io/v1",
			Kind:       "Example",
			Template:   map[string]interface{}{},
		},
	}

	if err := ValidateAction(action); err == nil {
		t.Fatal("expected missing CRD completion validation error")
	}
}
