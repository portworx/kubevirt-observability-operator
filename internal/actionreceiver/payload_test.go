package actionreceiver

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestParseNotification(t *testing.T) {
	const startsAt = "2026-11-03T18:00:00Z"

	tests := []struct {
		name      string
		payload   string
		wantCount int
		wantName  string
		wantError string
	}{
		{
			name: "Windows Event 129",
			payload: `{
"version":"4",
"status":"firing",
"alerts":[{
"status":"firing",
"labels":{
"alertname":"WindowsVMEvent129Detected",
"namespace":"test",
"vm_name":"windows-vm-1"
},
"fingerprint":"windows-129-001",
"startsAt":"` + startsAt + `"
}]
}`,
			wantCount: 1,
			wantName:  "WindowsVMEvent129Detected",
		},
		{
			name: "Linux IO error",
			payload: `{
"version":"4",
"status":"firing",
"alerts":[{
"status":"firing",
"labels":{
"alertname":"VMIOErrorDetected"
},
"fingerprint":"linux-io-001",
"startsAt":"` + startsAt + `"
}]
}`,
			wantCount: 1,
			wantName:  "VMIOErrorDetected",
		},
		{
			name: "resolved alert",
			payload: `{
"version":"4",
"status":"resolved",
"alerts":[{
"status":"resolved",
"labels":{"alertname":"WindowsVMEvent129Detected"},
"fingerprint":"resolved-001",
"startsAt":"` + startsAt + `"
}]
}`,
			wantCount: 0,
		},
		{
			name: "mixed firing and resolved",
			payload: `{
"version":"4",
"status":"firing",
"alerts":[
{
"status":"resolved",
"labels":{"alertname":"VMIOErrorDetected"},
"fingerprint":"resolved-001",
"startsAt":"` + startsAt + `"
},
{
"status":"firing",
"labels":{"alertname":"WindowsVMEvent129Detected"},
"fingerprint":"firing-001",
"startsAt":"` + startsAt + `"
}
]
}`,
			wantCount: 1,
			wantName:  "WindowsVMEvent129Detected",
		},
		{
			name: "missing fingerprint",
			payload: `{
"version":"4",
"alerts":[{
"status":"firing",
"labels":{"alertname":"VMIOErrorDetected"},
"startsAt":"` + startsAt + `"
}]
}`,
			wantError: "missing fingerprint",
		},
		{
			name: "missing startsAt",
			payload: `{
"version":"4",
"alerts":[{
"status":"firing",
"labels":{"alertname":"VMIOErrorDetected"},
"fingerprint":"test-001"
}]
}`,
			wantError: "missing startsAt",
		},
		{
			name: "missing alertname",
			payload: `{
"version":"4",
"alerts":[{
"status":"firing",
"labels":{},
"fingerprint":"test-001",
"startsAt":"` + startsAt + `"
}]
}`,
			wantError: "missing alertname",
		},
		{
			name:      "malformed JSON",
			payload:   `{"version":"4","alerts":[`,
			wantError: "decode Alertmanager notification",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			alerts, err := ParseNotification([]byte(tt.payload))

			if tt.wantError != "" {
				if err == nil ||
					!strings.Contains(err.Error(), tt.wantError) {
					t.Fatalf(
						"expected error containing %q, got %v",
						tt.wantError, err,
					)
				}
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if len(alerts) != tt.wantCount {
				t.Fatalf(
					"expected %d alerts, got %d",
					tt.wantCount, len(alerts),
				)
			}

			if tt.wantName != "" && alerts[0].Name != tt.wantName {
				t.Fatalf(
					"expected alert %q, got %q",
					tt.wantName, alerts[0].Name,
				)
			}

			if len(alerts) > 0 {
				expected, _ := time.Parse(time.RFC3339, startsAt)
				if !alerts[0].StartsAt.Equal(expected) {
					t.Fatalf(
						"unexpected startsAt: %s",
						alerts[0].StartsAt,
					)
				}
			}
		})
	}
}

// Verify that the normalized alert remains JSON serializable.
func TestParsedAlertJSON(t *testing.T) {
	payload := `{
"version":"4",
"alerts":[{
"status":"firing",
"labels":{"alertname":"VMIOErrorDetected"},
"fingerprint":"test-001",
"startsAt":"2026-11-03T18:00:00Z"
}]
}`

	alerts, err := ParseNotification([]byte(payload))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := json.Marshal(alerts[0]); err != nil {
		t.Fatalf("marshal parsed alert: %v", err)
	}
}
