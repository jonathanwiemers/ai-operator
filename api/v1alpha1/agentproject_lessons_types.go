package v1alpha1

import (
	"slices"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Defaults of LessonsSpec, for objects that skipped API defaulting.
const (
	DefaultLessonsBudgetUSD = "5"
	DefaultLessonsEffort    = "high"
)

// LessonsSpec configures the project's weekly lessons run: it looks back over
// 90 days and proposes changes to prompts and house rules, which wait for an
// owner. It is one AgentTask of type Lessons per AgentProject.
type LessonsSpec struct {
	// Enabled is whether the project gets lessons runs.
	// +kubebuilder:default=true
	// +optional
	Enabled *bool `json:"enabled,omitempty"`

	// MaxUSD stops one lessons run at this spend, as a decimal string.
	// +kubebuilder:default="5"
	// +kubebuilder:validation:Pattern=`^[0-9]+(\.[0-9]+)?$`
	// +optional
	MaxUSD string `json:"maxUSD,omitempty"`

	// Agent is the role that writes the proposals. A claude role defaults to
	// the model opus and the effort high.
	// +optional
	Agent RoleSpec `json:"agent,omitzero"`
}

// On is Enabled, or true when unset.
func (l LessonsSpec) On() bool { return l.Enabled == nil || *l.Enabled }

// WithDefaults fills in the lessons defaults.
func (l LessonsSpec) WithDefaults() LessonsSpec {
	on := l.On()
	l.Enabled = &on
	if l.MaxUSD == "" {
		l.MaxUSD = DefaultLessonsBudgetUSD
	}
	l.Agent = l.Agent.WithDefaults().withDefaultEffort(DefaultLessonsEffort)
	return l
}

// LessonsProjectStatus is when the project's lessons run and how the last run
// ended.
type LessonsProjectStatus struct {
	// LastRun is when the last lessons run started.
	// +optional
	LastRun *metav1.Time `json:"lastRun,omitempty"`

	// NextRun is when the next lessons run is due.
	// +optional
	NextRun *metav1.Time `json:"nextRun,omitempty"`

	// LastOutcome says how the last run ended, dropped proposals and their
	// reasons included.
	// +kubebuilder:validation:MaxLength=1000
	// +optional
	LastOutcome string `json:"lastOutcome,omitempty"`
}

// LessonsOwners are the Desk logins who may act on the project's lessons: the
// loose issues queue's owner subjects, else the sorted owner subjects of the
// project's Spec tasks that are not being deleted. Tasks of other projects in
// tasks are ignored. Empty: nobody may.
func LessonsOwners(project *AgentProject, tasks []AgentTask) []string {
	if own := project.Spec.LooseIssues.OwnerSubjects; len(own) > 0 {
		return slices.Clone(own)
	}
	var owners []string
	for i := range tasks {
		t := &tasks[i]
		if t.Namespace == project.Namespace && t.Spec.ProjectRef == project.Name &&
			t.Spec.Type == TaskTypeSpec && t.DeletionTimestamp == nil {
			owners = append(owners, t.Spec.OwnerSubjects...)
		}
	}
	slices.Sort(owners)
	return slices.Compact(owners)
}
