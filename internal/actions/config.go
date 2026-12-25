package actions

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"sigs.k8s.io/yaml"
)

type fileAction struct {
	Name     string `json:"name"`
	Enabled  bool   `json:"enabled"`
	Match    Match  `json:"match"`
	Type     Type   `json:"type"`
	Scope    Scope  `json:"scope"`
	Cooldown string `json:"cooldown"`
	Timeout  string `json:"timeout"`

	Job *JobAction `json:"job,omitempty"`
	CRD *CRDAction `json:"crd,omitempty"`
}

type fileConfig struct {
	Actions []fileAction `json:"actions"`
}

// ParseConfig parses and validates a YAML or JSON action configuration.
func ParseConfig(data []byte) (Config, error) {
	var raw fileConfig

	if err := yaml.UnmarshalStrict(data, &raw); err != nil {
		return Config{}, fmt.Errorf("parse action configuration: %w", err)
	}

	cfg := Config{
		Actions: make([]Action, 0, len(raw.Actions)),
	}

	for _, item := range raw.Actions {
		cooldown := time.Duration(0)

		if item.Cooldown != "" {
			value, err := time.ParseDuration(item.Cooldown)
			if err != nil {
				return Config{}, fmt.Errorf(
					"action %q invalid cooldown: %w",
					item.Name, err,
				)
			}
			cooldown = value
		}

		timeout, err := time.ParseDuration(item.Timeout)
		if err != nil {
			return Config{}, fmt.Errorf(
				"action %q invalid timeout: %w",
				item.Name, err,
			)
		}

		cfg.Actions = append(cfg.Actions, Action{
			Name:     item.Name,
			Enabled:  item.Enabled,
			Match:    item.Match,
			Type:     item.Type,
			Scope:    item.Scope,
			Cooldown: cooldown,
			Timeout:  timeout,
			Job:      item.Job,
			CRD:      item.CRD,
		})
	}

	if err := ValidateConfig(cfg); err != nil {
		return Config{}, err
	}

	return cfg, nil
}

func LoadConfig(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read action configuration: %w", err)
	}

	return ParseConfig(data)
}

// EncodeConfig serializes the validated configuration for persistence.
// Durations are written as strings so they can be parsed consistently.
func EncodeConfig(cfg Config) ([]byte, error) {
	if err := ValidateConfig(cfg); err != nil {
		return nil, err
	}

	raw := fileConfig{
		Actions: make([]fileAction, 0, len(cfg.Actions)),
	}

	for _, action := range cfg.Actions {
		raw.Actions = append(raw.Actions, fileAction{
			Name:     action.Name,
			Enabled:  action.Enabled,
			Match:    action.Match,
			Type:     action.Type,
			Scope:    action.Scope,
			Cooldown: action.Cooldown.String(),
			Timeout:  action.Timeout.String(),
			Job:      action.Job,
			CRD:      action.CRD,
		})
	}

	return json.Marshal(raw)
}
