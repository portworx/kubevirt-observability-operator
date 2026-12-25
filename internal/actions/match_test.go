package actions

import "testing"

func TestMatchesAlert(t *testing.T) {
	tests := []struct {
		name      string
		enabled   bool
		status    string
		alertName string
		labels    map[string]string
		selectors map[string]string
		wantMatch bool
	}{
		{
			name:      "Windows Event 129 matches",
			enabled:   true,
			status:    "firing",
			alertName: "WindowsVMEvent129Detected",
			wantMatch: true,
		},
		{
			name:      "Linux IO error matches",
			enabled:   true,
			status:    "firing",
			alertName: "VMIOErrorDetected",
			wantMatch: true,
		},
		{
			name:      "unrelated alert ignored",
			enabled:   true,
			status:    "firing",
			alertName: "VMHighCPU",
		},
		{
			name:      "disabled action ignored",
			status:    "firing",
			alertName: "WindowsVMEvent129Detected",
		},
		{
			name:      "resolved alert ignored",
			enabled:   true,
			status:    "resolved",
			alertName: "WindowsVMEvent129Detected",
		},
		{
			name:      "matching labels",
			enabled:   true,
			status:    "firing",
			alertName: "VMIOErrorDetected",
			labels: map[string]string{
				"namespace": "production",
				"severity":  "critical",
			},
			selectors: map[string]string{
				"namespace": "production",
			},
			wantMatch: true,
		},
		{
			name:      "mismatched labels",
			enabled:   true,
			status:    "firing",
			alertName: "VMIOErrorDetected",
			labels: map[string]string{
				"namespace": "development",
			},
			selectors: map[string]string{
				"namespace": "production",
			},
		},
		{
			name:      "missing label does not match empty selector",
			enabled:   true,
			status:    "firing",
			alertName: "VMIOErrorDetected",
			selectors: map[string]string{
				"environment": "",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			action := Action{
				Name:    "collect-portworx-diags",
				Enabled: tt.enabled,
				Match: Match{
					AlertNames: []string{
						"WindowsVMEvent129Detected",
						"VMIOErrorDetected",
					},
					Labels: tt.selectors,
				},
			}

			alert := Alert{
				Name:   tt.alertName,
				Status: tt.status,
				Labels: tt.labels,
			}

			got := MatchesAlert(action, alert)
			if got != tt.wantMatch {
				t.Fatalf(
					"MatchesAlert() = %t, want %t",
					got, tt.wantMatch,
				)
			}
		})
	}
}
