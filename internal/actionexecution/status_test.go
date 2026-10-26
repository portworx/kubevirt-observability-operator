package actionexecution

import (
	"testing"

	actionsv1alpha1 "github.com/portworx/kubevirt-observability-operator/api/v1alpha1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func TestEvaluateCRD(t *testing.T) {
	spec := &actionsv1alpha1.CRDExecutionSpec{
		Completion: actionsv1alpha1.CRDCompletionSpec{
			Field:         "status.phase",
			SuccessValues: []string{"Completed"},
			FailureValues: []string{"Failed"},
		},
	}

	tests := []struct {
		name     string
		phase    string
		observed int64
		want     State
	}{
		{"completed", "Completed", 1, Succeeded},
		{"failed", "Failed", 1, Failed},
		{"running", "Running", 1, Pending},
		{"stale", "Completed", 0, Pending},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			obj := &unstructured.Unstructured{
				Object: map[string]interface{}{
					"apiVersion": "portworx.io/v1",
					"kind":       "PortworxDiag",
					"metadata": map[string]interface{}{
						"name":       "test-diag",
						"namespace":  "portworx",
						"generation": int64(1),
					},
					"status": map[string]interface{}{
						"phase":              tt.phase,
						"observedGeneration": tt.observed,
					},
				},
			}

			got, err := EvaluateCRD(obj, spec)
			if err != nil {
				t.Fatal(err)
			}

			if got != tt.want {
				t.Fatalf("expected %s, got %s", tt.want, got)
			}
		})
	}
}
