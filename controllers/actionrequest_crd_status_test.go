package controllers

import (
	"testing"

	actionsv1alpha1 "github.com/portworx/kubevirt-observability-operator/api/v1alpha1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func TestEvaluateCRDExecution(t *testing.T) {
	spec := &actionsv1alpha1.CRDExecutionSpec{
		Completion: actionsv1alpha1.CRDCompletionSpec{
			Field:         "status.phase",
			SuccessValues: []string{"Completed"},
			FailureValues: []string{"Failed"},
		},
	}

	tests := []struct {
		name       string
		phase      string
		generation int64
		observed   int64
		want       crdExecutionState
	}{
		{"completed", "Completed", 1, 1, crdSucceeded},
		{"failed", "Failed", 1, 1, crdFailed},
		{"running", "Running", 1, 1, crdPending},
		{"stale completion", "Completed", 2, 1, crdPending},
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
						"generation": tt.generation,
					},
					"status": map[string]interface{}{
						"phase":              tt.phase,
						"observedGeneration": tt.observed,
					},
				},
			}

			state, err := evaluateCRDExecution(obj, spec)
			if err != nil {
				t.Fatal(err)
			}
			if state != tt.want {
				t.Fatalf("expected %s, got %s", tt.want, state)
			}
		})
	}
}

func TestPortworxDiagRequiresObservedGeneration(t *testing.T) {
	spec := &actionsv1alpha1.CRDExecutionSpec{
		Completion: actionsv1alpha1.CRDCompletionSpec{
			Field:         "status.phase",
			SuccessValues: []string{"Completed"},
		},
	}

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
				"phase": "Completed",
			},
		},
	}

	state, err := evaluateCRDExecution(obj, spec)
	if err != nil {
		t.Fatal(err)
	}

	if state != crdPending {
		t.Fatalf(
			"expected pending without observedGeneration, got %s",
			state,
		)
	}
}
