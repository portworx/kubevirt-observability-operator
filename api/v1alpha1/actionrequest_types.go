package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

type ActionRequestPhase string

const (
	ActionRequestPending   ActionRequestPhase = "Pending"
	ActionRequestRunning   ActionRequestPhase = "Running"
	ActionRequestSucceeded ActionRequestPhase = "Succeeded"
	ActionRequestFailed    ActionRequestPhase = "Failed"
	ActionRequestTimedOut  ActionRequestPhase = "TimedOut"
	ActionRequestSkipped   ActionRequestPhase = "Skipped"
)

type ActionScope string

const (
	ActionScopeResource ActionScope = "resource"
	ActionScopeCluster  ActionScope = "cluster"
)

type ActionType string

const (
	ActionTypeJob ActionType = "job"
	ActionTypeCRD ActionType = "crd"
)

type AlertOccurrence struct {
	AlertName string `json:"alertName"`

	Fingerprint string `json:"fingerprint"`

	StartsAt metav1.Time `json:"startsAt"`

	Namespace string `json:"namespace,omitempty"`
	VMName    string `json:"vmName,omitempty"`
}

type ActionExecutionSpec struct {
	Type ActionType `json:"type"`

	Job *JobExecutionSpec `json:"job,omitempty"`
	CRD *CRDExecutionSpec `json:"crd,omitempty"`
}

type JobExecutionSpec struct {
	Image string `json:"image"`

	Command []string `json:"command,omitempty"`
	Args    []string `json:"args,omitempty"`

	ServiceAccountName string `json:"serviceAccountName,omitempty"`

	Env map[string]string `json:"env,omitempty"`
}

type CRDExecutionSpec struct {
	APIVersion string `json:"apiVersion"`
	Kind       string `json:"kind"`

	Namespace string `json:"namespace,omitempty"`

	Template runtime.RawExtension `json:"template"`

	Completion CRDCompletionSpec `json:"completion"`
}

type CRDCompletionSpec struct {
	Field string `json:"field"`

	SuccessValues []string `json:"successValues"`

	FailureValues []string `json:"failureValues,omitempty"`
}

type ActionRequestSpec struct {
	ActionName string `json:"actionName"`

	Scope ActionScope `json:"scope"`

	// TimeoutSeconds is persisted rather than recalculated from the current
	// action configuration, so queued/running requests retain their original
	// execution contract across operator restarts and configuration changes.
	TimeoutSeconds int64 `json:"timeoutSeconds"`

	Occurrence AlertOccurrence `json:"occurrence"`

	Execution ActionExecutionSpec `json:"execution"`
}

type ActionExecutionReference struct {
	APIVersion string `json:"apiVersion"`
	Kind       string `json:"kind"`

	Namespace string `json:"namespace,omitempty"`
	Name      string `json:"name"`
}

type ActionRequestStatus struct {
	Phase ActionRequestPhase `json:"phase,omitempty"`

	QueuedAt *metav1.Time `json:"queuedAt,omitempty"`

	// EligibleAfter persists cooldown scheduling across operator restarts.
	EligibleAfter *metav1.Time `json:"eligibleAfter,omitempty"`

	StartedAt   *metav1.Time `json:"startedAt,omitempty"`
	CompletedAt *metav1.Time `json:"completedAt,omitempty"`

	Execution *ActionExecutionReference `json:"execution,omitempty"`

	Reason  string `json:"reason,omitempty"`
	Message string `json:"message,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status

type ActionRequest struct {
	metav1.TypeMeta `json:",inline"`

	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec ActionRequestSpec `json:"spec"`

	Status ActionRequestStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

type ActionRequestList struct {
	metav1.TypeMeta `json:",inline"`

	metav1.ListMeta `json:"metadata,omitempty"`

	Items []ActionRequest `json:"items"`
}

func (in *ActionRequest) DeepCopyObject() runtime.Object {
	if in == nil {
		return nil
	}

	out := new(ActionRequest)
	in.DeepCopyInto(out)

	return out
}

func (in *ActionRequestList) DeepCopyObject() runtime.Object {
	if in == nil {
		return nil
	}

	out := new(ActionRequestList)
	in.DeepCopyInto(out)

	return out
}
