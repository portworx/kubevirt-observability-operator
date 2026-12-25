package actionreceiver

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/portworx/kubevirt-observability-operator/internal/actions"
)

func testBuilderAlert() actions.Alert {
	return actions.Alert{
		Name:        "WindowsVMEvent129Detected",
		Status:      "firing",
		Fingerprint: "event129-001",
		StartsAt:    time.Date(2026, 11, 3, 18, 0, 0, 0, time.UTC),
		Labels: map[string]string{
			"namespace": "production",
			"vm_name":   "windows-vm-1",
		},
	}
}

func testBuilderCRDAction() actions.Action {
	return actions.Action{
		Name:    "collect-portworx-diags",
		Enabled: true,
		Match: actions.Match{
			AlertNames: []string{
				"WindowsVMEvent129Detected",
			},
		},
		Type:    actions.TypeCRD,
		Scope:   actions.ScopeCluster,
		Timeout: 20 * time.Minute,
		CRD: &actions.CRDAction{
			APIVersion: "portworx.io/v1",
			Kind:       "PortworxDiag",
			Namespace:  "portworx",
			Template: map[string]interface{}{
				"spec": map[string]interface{}{
					"portworx": map[string]interface{}{
						"podDiags": true,
					},
				},
			},
			Completion: actions.CRDCompletion{
				Field:         "status.phase",
				SuccessValues: []string{"Completed"},
				FailureValues: []string{"Failed"},
			},
		},
	}
}

func TestBuildActionRequestCRD(t *testing.T) {
	action := testBuilderCRDAction()
	alert := testBuilderAlert()

	first, err := BuildActionRequest(action, alert)
	if err != nil {
		t.Fatal(err)
	}

	second, err := BuildActionRequest(action, alert)
	if err != nil {
		t.Fatal(err)
	}

	expectedName := actions.ActionRequestName(
		action.Name,
		alert.Fingerprint,
		alert.StartsAt,
	)

	if first.Name != expectedName || second.Name != expectedName {
		t.Fatalf("non-deterministic ActionRequest name")
	}

	if first.Namespace != "production" {
		t.Fatalf("unexpected namespace: %s", first.Namespace)
	}

	if first.Spec.Occurrence.VMName != "windows-vm-1" {
		t.Fatalf("unexpected VM identity")
	}

	if first.Spec.TimeoutSeconds != 1200 {
		t.Fatalf(
			"unexpected timeout: %d",
			first.Spec.TimeoutSeconds,
		)
	}

	if first.Spec.Execution.CRD == nil {
		t.Fatal("missing CRD execution")
	}

	var template map[string]interface{}
	if err := json.Unmarshal(
		first.Spec.Execution.CRD.Template.Raw,
		&template,
	); err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(template, action.CRD.Template) {
		t.Fatalf("CRD template changed: %+v", template)
	}

	// Mutating the configured action must not modify the request.
	action.CRD.Template["spec"] = map[string]interface{}{
		"changed": true,
	}
	action.CRD.Completion.SuccessValues[0] = "Changed"

	if first.Spec.Execution.CRD.Completion.SuccessValues[0] !=
		"Completed" {
		t.Fatal("completion configuration was not copied")
	}

	if !reflect.DeepEqual(
		first.Spec.Execution.CRD.Template.Raw,
		second.Spec.Execution.CRD.Template.Raw,
	) {
		t.Fatal("CRD snapshot was modified")
	}
}

func TestBuildActionRequestJob(t *testing.T) {
	action := actions.Action{
		Name:    "collect-guest-logs",
		Enabled: true,
		Match: actions.Match{
			AlertNames: []string{
				"WindowsVMEvent129Detected",
			},
		},
		Type:    actions.TypeJob,
		Scope:   actions.ScopeResource,
		Timeout: 5 * time.Minute,
		Job: &actions.JobAction{
			Image:   "example/collector:v1",
			Command: []string{"/collector"},
			Args:    []string{"--logs"},
			Env: map[string]string{
				"MODE": "diagnostic",
			},
		},
	}

	request, err := BuildActionRequest(
		action,
		testBuilderAlert(),
	)
	if err != nil {
		t.Fatal(err)
	}

	job := request.Spec.Execution.Job
	if job == nil {
		t.Fatal("missing Job execution")
	}

	action.Job.Command[0] = "/changed"
	action.Job.Args[0] = "--changed"
	action.Job.Env["MODE"] = "changed"

	if job.Command[0] != "/collector" ||
		job.Args[0] != "--logs" ||
		job.Env["MODE"] != "diagnostic" {
		t.Fatal("Job execution was not independently copied")
	}
}

func TestBuildActionRequestInvalid(t *testing.T) {
	tests := []struct {
		name      string
		modify    func(*actions.Action, *actions.Alert)
		wantError string
	}{
		{
			name: "missing namespace",
			modify: func(_ *actions.Action, a *actions.Alert) {
				delete(a.Labels, "namespace")
			},
			wantError: "invalid alert namespace",
		},
		{
			name: "invalid namespace",
			modify: func(_ *actions.Action, a *actions.Alert) {
				a.Labels["namespace"] = "INVALID_NAMESPACE"
			},
			wantError: "invalid alert namespace",
		},
		{
			name: "missing fingerprint",
			modify: func(_ *actions.Action, a *actions.Alert) {
				a.Fingerprint = ""
			},
			wantError: "fingerprint is required",
		},
		{
			name: "missing startsAt",
			modify: func(_ *actions.Action, a *actions.Alert) {
				a.StartsAt = time.Time{}
			},
			wantError: "startsAt is required",
		},
		{
			name: "resolved alert",
			modify: func(_ *actions.Action, a *actions.Alert) {
				a.Status = "resolved"
			},
			wantError: "does not match",
		},
		{
			name: "disabled action",
			modify: func(a *actions.Action, _ *actions.Alert) {
				a.Enabled = false
			},
			wantError: "does not match",
		},
		{
			name: "invalid action",
			modify: func(a *actions.Action, _ *actions.Alert) {
				a.Timeout = 0
			},
			wantError: "invalid action",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			action := testBuilderCRDAction()
			alert := testBuilderAlert()

			tt.modify(&action, &alert)

			_, err := BuildActionRequest(action, alert)
			if err == nil ||
				!strings.Contains(err.Error(), tt.wantError) {
				t.Fatalf(
					"expected error containing %q, got %v",
					tt.wantError,
					err,
				)
			}
		})
	}
}
