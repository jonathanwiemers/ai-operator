package v1alpha1

import (
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	// LabelJob marks the pod and the Secret of a job with the job's name.
	LabelJob = "ai.wiemers.me/job"
	// LabelJobClient marks a job and its pod with the client that started it.
	LabelJobClient = "ai.wiemers.me/job-client"
	// AnnotationJobCancel on a job asks the operator to cancel it.
	AnnotationJobCancel = "ai.wiemers.me/cancel"
)

// JobURL is an https URL a job may talk to: a plain host name with an
// optional port, no user info, and only URL characters. "$", "{" and "}" are
// refused because the claude CLI expands ${VAR} in the url and headers of an
// MCP configuration (https://code.claude.com/docs/en/mcp): such a URL could
// carry the agent container's credentials to the app.
// +kubebuilder:validation:MaxLength=2048
// +kubebuilder:validation:Pattern=`^https://[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?(:[0-9]{1,5})?([/?#][A-Za-z0-9._~:/?#\[\]@!&'()*+,;=%-]*)?$`
type JobURL string

// AgentJobSpec is one agent run for a registered app (a client): one prompt
// and one MCP server, without a repository.
// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="spec is immutable"
type AgentJobSpec struct {
	// ProjectRef names the AgentProject in the same namespace whose
	// credentials, agent image and engine the job uses.
	// +kubebuilder:validation:MinLength=1
	ProjectRef string `json:"projectRef"`

	// Client is the registered app that started the job. It is at most 30
	// characters, so it is a valid label value.
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([a-z0-9-]{0,28}[a-z0-9])?$`
	Client string `json:"client"`

	// Prompt is the instructions for the agent.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=32768
	Prompt string `json:"prompt"`

	// Model passed to the claude engine, or its alias, e.g. sonnet.
	// +kubebuilder:validation:Pattern=`^[A-Za-z0-9][A-Za-z0-9._:/@+\[\]-]{0,199}$`
	Model string `json:"model"`

	// TimeoutSeconds is how long the job may run, 10 seconds to 24 hours.
	// +kubebuilder:validation:Minimum=10
	// +kubebuilder:validation:Maximum=86400
	TimeoutSeconds int32 `json:"timeoutSeconds"`

	// MaxCostUSD is the most the job may spend, as a decimal string with up
	// to 4 decimals, e.g. "0.50".
	// +kubebuilder:validation:Pattern=`^[0-9]{1,6}(\.[0-9]{1,4})?$`
	MaxCostUSD string `json:"maxCostUSD"`

	// MCP is the app's MCP server. The agent has only its tools, and web
	// search with webSearch.
	MCP JobMCPServer `json:"mcp"`

	// WebSearch also gives the agent claude's WebSearch tool, and no other
	// built-in tool.
	// +optional
	WebSearch bool `json:"webSearch,omitempty"`

	// CallbackURL is called when the job ends. It is an https URL without
	// user info, whitespace, "$", "{" or "}", like mcp.url.
	// +optional
	CallbackURL JobURL `json:"callbackURL,omitempty"`

	// Title is what the app calls the job, for the project's owners in the
	// Desk. The agent does not see it.
	// +optional
	// +kubebuilder:validation:MaxLength=120
	// +kubebuilder:validation:Pattern=`^[^\x00-\x1f\x7f]*$`
	Title string `json:"title,omitempty"`

	// Link is the app's own page about the job, for the project's owners in
	// the Desk. The agent does not see it.
	// +optional
	Link JobURL `json:"link,omitempty"`
}

// JobMCPServer is the MCP server a job's agent works with.
type JobMCPServer struct {
	// Name of the server; the agent sees its tools as mcp__<name>__<tool>.
	// It holds no "_", so that prefix is never ambiguous.
	// +kubebuilder:validation:Pattern=`^[a-z][a-z0-9-]{0,31}$`
	Name string `json:"name"`

	// URL is the server's https URL, without user info or whitespace. "$",
	// "{" and "}" are refused because the claude CLI expands ${VAR} in it: a
	// URL could otherwise carry the agent container's credentials to the app.
	URL JobURL `json:"url"`

	// TokenSecretRef is the key of a Secret in the job's namespace that holds
	// the bearer token for the server.
	TokenSecretRef corev1.SecretKeySelector `json:"tokenSecretRef"`
}

// JobPhase is where a job stands.
// +kubebuilder:validation:Enum=Pending;Running;Succeeded;Failed;Cancelled
type JobPhase string

const (
	JobPhasePending   JobPhase = "Pending"
	JobPhaseRunning   JobPhase = "Running"
	JobPhaseSucceeded JobPhase = "Succeeded"
	JobPhaseFailed    JobPhase = "Failed"
	JobPhaseCancelled JobPhase = "Cancelled"
)

// JobOutcome is how the agent run ended, as the runner reports it.
// +kubebuilder:validation:Enum=Succeeded;Failed
type JobOutcome string

const (
	JobOutcomeSucceeded JobOutcome = "Succeeded"
	JobOutcomeFailed    JobOutcome = "Failed"
)

// AgentJobStatus is written by the operator (phase, engine, startedAt,
// finishedAt, callsRecorded, recorded, callback) and the runner (outcome, costUSD, engineUsage, usageLimits,
// calls). Both set message.
type AgentJobStatus struct {
	// Phase is where the job stands. Only the operator writes it.
	// +optional
	Phase JobPhase `json:"phase,omitempty"`

	// Message says why the job is in this phase, e.g. why it failed.
	// +optional
	Message string `json:"message,omitempty"`

	// Engine that runs the job.
	// +optional
	Engine Engine `json:"engine,omitempty"`

	// StartedAt is when the operator started the job's pod.
	// +optional
	StartedAt *metav1.Time `json:"startedAt,omitempty"`

	// FinishedAt is when the operator recorded the job's end.
	// +optional
	FinishedAt *metav1.Time `json:"finishedAt,omitempty"`

	// Outcome is the runner's report of how the agent run ended; the operator
	// then sets the final phase.
	// +optional
	Outcome JobOutcome `json:"outcome,omitempty"`

	// CostUSD is the model spend of the job, as a decimal string. It is
	// missing when the spend is unknown, never 0.
	// +optional
	CostUSD string `json:"costUSD,omitempty"`

	// EngineUsage is the newest usage reading per engine of this job; the
	// project collects it like a task's.
	// +optional
	EngineUsage []EngineUsage `json:"engineUsage,omitempty"`

	// UsageLimits the job hit.
	// +optional
	UsageLimits []UsageLimit `json:"usageLimits,omitempty"`

	// Calls are the job's engine calls, seq 1..n, as the runner reported
	// them; the operator writes them to the history when the job finishes.
	// +optional
	// +listType=atomic
	// +kubebuilder:validation:MaxItems=50
	Calls []AgentCall `json:"calls,omitempty"`

	// CallsRecorded says that the operator wrote calls to the history.
	// +optional
	CallsRecorded bool `json:"callsRecorded,omitempty"`

	// Recorded says that the operator wrote the ended job to the history.
	// +optional
	Recorded bool `json:"recorded,omitempty"`

	// Callback is how far the operator is with telling the app that the job
	// ended. It never changes the outcome.
	// +optional
	Callback *JobCallbackStatus `json:"callback,omitempty"`
}

// JobCallbackStatus is the progress of a finished job's callback.
type JobCallbackStatus struct {
	// Attempts made so far, at most 5. An attempt is counted before it is
	// made.
	// +optional
	Attempts int32 `json:"attempts,omitempty"`

	// LastAttemptAt is when the last attempt began.
	// +optional
	LastAttemptAt *metav1.Time `json:"lastAttemptAt,omitempty"`

	// DeliveredAt is when the app accepted the callback.
	// +optional
	DeliveredAt *metav1.Time `json:"deliveredAt,omitempty"`

	// Error says why the last attempt failed, or after "not sent: " why there
	// is none and never will be.
	// +optional
	Error string `json:"error,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:shortName=aj
// +kubebuilder:printcolumn:name="Client",type=string,JSONPath=`.spec.client`
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Cost",type=string,JSONPath=`.status.costUSD`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// AgentJob is one agent run a registered app started: one prompt and one MCP
// server in its own pod, without a repository.
type AgentJob struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// +required
	Spec   AgentJobSpec   `json:"spec,omitempty"`
	Status AgentJobStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// AgentJobList contains a list of AgentJob.
type AgentJobList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []AgentJob `json:"items"`
}

func init() {
	SchemeBuilder.Register(&AgentJob{}, &AgentJobList{})
}

// Finished reports whether the job has ended; its phase no longer changes.
func (j *AgentJob) Finished() bool {
	switch j.Status.Phase {
	case JobPhaseSucceeded, JobPhaseFailed, JobPhaseCancelled:
		return true
	}
	return false
}

// Timeout is how long the job may run.
func (j *AgentJob) Timeout() time.Duration {
	return time.Duration(j.Spec.TimeoutSeconds) * time.Second
}
