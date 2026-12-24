package actions

// MatchesAlert reports whether an enabled action matches a firing alert.
//
// AlertNames are OR conditions. Configured label selectors are AND
// conditions. Resolved alerts never trigger actions.
func MatchesAlert(action Action, alert Alert) bool {
	if !action.Enabled || alert.Status != "firing" {
		return false
	}

	nameMatched := false
	for _, name := range action.Match.AlertNames {
		if name == alert.Name {
			nameMatched = true
			break
		}
	}

	if !nameMatched {
		return false
	}

	for key, expected := range action.Match.Labels {
		if alert.Labels[key] != expected {
			return false
		}

		// A missing label must not match an empty expected value.
		if _, exists := alert.Labels[key]; !exists {
			return false
		}
	}

	return true
}
