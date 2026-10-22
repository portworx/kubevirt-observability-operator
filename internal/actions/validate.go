package actions

import (
	"fmt"
	"strings"
)

func ValidateConfig(cfg Config) error {
	seen := map[string]struct{}{}

	for i, action := range cfg.Actions {
		if err := ValidateAction(action); err != nil {
			return fmt.Errorf("actions[%d]: %w", i, err)
		}

		if _, exists := seen[action.Name]; exists {
			return fmt.Errorf("duplicate action name %q", action.Name)
		}

		seen[action.Name] = struct{}{}
	}

	return nil
}

func ValidateAction(action Action) error {
	if strings.TrimSpace(action.Name) == "" {
		return fmt.Errorf("name is required")
	}

	if len(action.Match.AlertNames) == 0 {
		return fmt.Errorf("at least one alert name is required")
	}

	for _, name := range action.Match.AlertNames {
		if strings.TrimSpace(name) == "" {
			return fmt.Errorf("alert name must not be empty")
		}
	}

	switch action.Scope {
	case ScopeResource, ScopeCluster:
	default:
		return fmt.Errorf("unsupported scope %q", action.Scope)
	}

	if action.Timeout <= 0 {
		return fmt.Errorf("timeout must be greater than zero")
	}

	if action.Cooldown < 0 {
		return fmt.Errorf("cooldown must not be negative")
	}

	switch action.Type {
	case TypeJob:
		if action.Job == nil {
			return fmt.Errorf("job configuration is required for job action")
		}

		if action.CRD != nil {
			return fmt.Errorf("CRD configuration must not be set for job action")
		}

		if strings.TrimSpace(action.Job.Image) == "" {
			return fmt.Errorf("job image is required")
		}

	case TypeCRD:
		if action.CRD == nil {
			return fmt.Errorf("CRD configuration is required for CRD action")
		}

		if action.Job != nil {
			return fmt.Errorf("job configuration must not be set for CRD action")
		}

		if strings.TrimSpace(action.CRD.APIVersion) == "" {
			return fmt.Errorf("CRD apiVersion is required")
		}

		if strings.TrimSpace(action.CRD.Kind) == "" {
			return fmt.Errorf("CRD kind is required")
		}

		if action.CRD.Template == nil {
			return fmt.Errorf("CRD template is required")
		}

		if strings.TrimSpace(action.CRD.Completion.Field) == "" {
			return fmt.Errorf("CRD completion field is required")
		}

		if len(action.CRD.Completion.SuccessValues) == 0 {
			return fmt.Errorf("CRD completion successValues must not be empty")
		}

	default:
		return fmt.Errorf("unsupported action type %q", action.Type)
	}

	return nil
}
