package actionreceiver

import (
	"strings"
	"testing"
)

func TestParseNotificationNamespaceIdentity(t *testing.T) {
	tests := []struct {
		name      string
		labels    string
		wantNS    string
		wantError bool
	}{
		{
			name:   "standard namespace",
			labels: `"namespace":"big-25"`,
			wantNS: "big-25",
		},
		{
			name:   "loki namespace",
			labels: `"kubernetes_namespace_name":"big-25"`,
			wantNS: "big-25",
		},
		{
			name:   "matching identities",
			labels: `"namespace":"big-25","kubernetes_namespace_name":"big-25"`,
			wantNS: "big-25",
		},
		{
			name:      "conflicting identities",
			labels:    `"namespace":"big-25","kubernetes_namespace_name":"other-ns"`,
			wantError: true,
		},
		{
			name:   "missing identities",
			labels: `"vm_name":"test-vm"`,
			wantNS: "",
		},
		{
			name:      "invalid namespace",
			labels:    `"kubernetes_namespace_name":"INVALID_NS"`,
			wantError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			payload := `{
"version":"4",
"status":"firing",
"alerts":[{
"status":"firing",
"labels":{
"alertname":"WindowsVMEvent129Detected",
` + tt.labels + `
},
"fingerprint":"test-fingerprint",
"startsAt":"2026-11-17T10:00:00Z"
}]
}`

			alerts, err := ParseNotification([]byte(payload))

			if tt.wantError {
				if err == nil {
					t.Fatal("expected namespace validation error")
				}
				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if len(alerts) != 1 {
				t.Fatalf("expected one alert, got %d", len(alerts))
			}

			if got := alerts[0].Labels["namespace"]; got != tt.wantNS {
				t.Fatalf("namespace = %q, want %q", got, tt.wantNS)
			}

			if tt.wantNS != "" &&
				strings.TrimSpace(alerts[0].Labels["namespace"]) == "" {
				t.Fatal("normalized namespace is empty")
			}
		})
	}
}
