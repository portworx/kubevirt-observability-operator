package actions

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParsePortworxDiagAction(t *testing.T) {
	path := filepath.Join(
		"..", "..", "config", "actions",
		"collect-portworx-diags.yaml",
	)

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	cfg, err := ParseConfig(data)
	if err != nil {
		t.Fatal(err)
	}

	if len(cfg.Actions) != 1 {
		t.Fatalf("expected one action, got %d", len(cfg.Actions))
	}

	action := cfg.Actions[0]

	if action.Name != "collect-portworx-diags" {
		t.Fatalf("unexpected action name: %s", action.Name)
	}

	if action.Cooldown != 15*time.Minute {
		t.Fatalf("unexpected cooldown: %s", action.Cooldown)
	}

	if action.Timeout != 20*time.Minute {
		t.Fatalf("unexpected timeout: %s", action.Timeout)
	}

	if action.Type != TypeCRD {
		t.Fatalf("unexpected action type: %s", action.Type)
	}

	if action.CRD == nil ||
		action.CRD.Kind != "PortworxDiag" {
		t.Fatal("expected PortworxDiag execution")
	}
}

func TestConfigRoundTrip(t *testing.T) {
	cfg := Config{
		Actions: []Action{
			{
				Name:    "test-action",
				Enabled: true,
				Match: Match{
					AlertNames: []string{"TestAlert"},
				},
				Type:     TypeJob,
				Scope:    ScopeResource,
				Cooldown: 5 * time.Minute,
				Timeout:  10 * time.Minute,
				Job: &JobAction{
					Image: "example.com/action:latest",
				},
			},
		},
	}

	data, err := EncodeConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}

	decoded, err := ParseConfig(data)
	if err != nil {
		t.Fatal(err)
	}

	if decoded.Actions[0].Cooldown != 5*time.Minute {
		t.Fatal("cooldown changed after round trip")
	}

	if decoded.Actions[0].Timeout != 10*time.Minute {
		t.Fatal("timeout changed after round trip")
	}
}
