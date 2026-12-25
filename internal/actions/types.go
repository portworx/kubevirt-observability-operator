package actions

import "time"

// Scope controls action serialization.
//
// Cluster actions are globally exclusive. While a cluster action is running,
// no other action may execute.
//
// Resource actions may execute independently, but must wait while a cluster
// action is running.
type Scope string

const (
	ScopeResource Scope = "resource"
	ScopeCluster  Scope = "cluster"
)

// Type identifies how an action is executed.
type Type string

const (
	TypeJob Type = "job"
	TypeCRD Type = "crd"
)

// Config defines the complete action-handler configuration.
type Config struct {
	Actions []Action `json:"actions" yaml:"actions"`
}

// Action maps one or more alert occurrences to an executable action.
type Action struct {
	Name    string `json:"name" yaml:"name"`
	Enabled bool   `json:"enabled" yaml:"enabled"`

	Match Match `json:"match" yaml:"match"`

	Type  Type  `json:"type" yaml:"type"`
	Scope Scope `json:"scope" yaml:"scope"`

	// Cooldown controls how soon another distinct occurrence may execute this
	// action. Occurrences are still persisted while cooling down.
	Cooldown time.Duration `json:"cooldown" yaml:"cooldown"`

	// Timeout bounds one action execution.
	//
	// The timeout is persisted through ActionRequest state. Job executors also
	// use activeDeadlineSeconds so Kubernetes can terminate a hung execution
	// even while the operator is unavailable.
	Timeout time.Duration `json:"timeout" yaml:"timeout"`

	Job *JobAction `json:"job,omitempty" yaml:"job,omitempty"`
	CRD *CRDAction `json:"crd,omitempty" yaml:"crd,omitempty"`
}

// Match determines which alerts trigger an action.
type Match struct {
	AlertNames []string          `json:"alertNames" yaml:"alertNames"`
	Labels     map[string]string `json:"labels,omitempty" yaml:"labels,omitempty"`
}

// JobAction executes user-provided action logic in an isolated Kubernetes Job.
//
// Command is argv passed directly to the container. Users who explicitly need
// shell behavior can configure:
//
// command: ["/bin/sh", "-c", "..."]
type JobAction struct {
	Image   string   `json:"image" yaml:"image"`
	Command []string `json:"command,omitempty" yaml:"command,omitempty"`
	Args    []string `json:"args,omitempty" yaml:"args,omitempty"`

	// ServiceAccountName optionally selects the identity used by the action
	// Job. The action manager does not grant additional permissions.
	ServiceAccountName string `json:"serviceAccountName,omitempty" yaml:"serviceAccountName,omitempty"`

	// Env contains non-secret environment values. Secret material should be
	// supplied through Kubernetes-native references added by future extensions,
	// not embedded in ActionRequest status.
	Env map[string]string `json:"env,omitempty" yaml:"env,omitempty"`
}

// CRDAction creates and observes a configured Kubernetes resource.
type CRDAction struct {
	APIVersion string                 `json:"apiVersion" yaml:"apiVersion"`
	Kind       string                 `json:"kind" yaml:"kind"`
	Namespace  string                 `json:"namespace,omitempty" yaml:"namespace,omitempty"`
	Template   map[string]interface{} `json:"template" yaml:"template"`

	Completion CRDCompletion `json:"completion" yaml:"completion"`
}

// CRDCompletion describes how the generic action manager determines whether
// an arbitrary custom resource has completed.
type CRDCompletion struct {
	Field         string   `json:"field" yaml:"field"`
	SuccessValues []string `json:"successValues" yaml:"successValues"`
	FailureValues []string `json:"failureValues,omitempty" yaml:"failureValues,omitempty"`
}

// Alert represents one alert occurrence received from Alertmanager.
type Alert struct {
	Name        string            `json:"name"`
	Status      string            `json:"status"`
	Labels      map[string]string `json:"labels"`
	Annotations map[string]string `json:"annotations"`

	StartsAt time.Time `json:"startsAt"`
	EndsAt   time.Time `json:"endsAt,omitempty"`

	// Fingerprint is Alertmanager's identity for the alert instance.
	Fingerprint string `json:"fingerprint"`
}

// OccurrenceKey identifies one actual alert occurrence.
//
// Repeated Alertmanager notifications for the same firing occurrence produce
// the same key. A later occurrence of the same alert produces a different key.
type OccurrenceKey struct {
	ActionName  string
	Fingerprint string
	StartsAt    time.Time
}
