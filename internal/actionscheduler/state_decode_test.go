package actionscheduler

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
)

func TestDecodeStateValidation(t *testing.T) {
	tests := []struct {
		name      string
		raw       string
		wantError bool
	}{
		{
			name: "empty active state",
			raw:  `{"Active":[]}`,
		},
		{
			name: "single resource admission",
			raw:  `{"Active":[{"Namespace":"ns","Name":"a","UID":"1","Scope":"resource"}]}`,
		},
		{
			name:      "missing active array",
			raw:       `{}`,
			wantError: true,
		},
		{
			name:      "null state",
			raw:       `null`,
			wantError: true,
		},
		{
			name:      "empty state",
			raw:       "",
			wantError: true,
		},
		{
			name:      "invalid scope",
			raw:       `{"Active":[{"Namespace":"ns","Name":"a","UID":"1","Scope":"invalid"}]}`,
			wantError: true,
		},
		{
			name:      "duplicate admission",
			raw:       `{"Active":[{"Namespace":"ns","Name":"a","UID":"1","Scope":"resource"},{"Namespace":"ns","Name":"a","UID":"1","Scope":"resource"}]}`,
			wantError: true,
		},
		{
			name:      "conflicting cluster and resource",
			raw:       `{"Active":[{"Namespace":"ns","Name":"a","UID":"1","Scope":"cluster"},{"Namespace":"ns","Name":"b","UID":"2","Scope":"resource"}]}`,
			wantError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cm := &corev1.ConfigMap{
				Data: map[string]string{
					stateKey: tt.raw,
				},
			}

			_, err := decodeState(cm)

			if tt.wantError && err == nil {
				t.Fatal("expected validation error")
			}

			if !tt.wantError && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}
